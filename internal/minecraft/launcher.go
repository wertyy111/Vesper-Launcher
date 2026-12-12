package minecraft

import (
	"archive/zip"
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"vesper-launcher/internal/auth"
	"vesper-launcher/internal/java"
	"vesper-launcher/internal/platform"
	"vesper-launcher/internal/skins"
)

type LaunchOptions struct {
	VersionID        string
	GameDir          string
	Nickname         string
	AccountType      string
	MicrosoftSession *auth.MicrosoftSession
	SkinPNG          []byte
	SkinURL          string
	SkinIsSlim       bool
	SkinRegistry     *skins.Registry
	CloudAPIBaseURL  string
	MemoryMb         int
	JavaRuntimeMode  string
	CustomJava        string
	CustomJvm         string
	ServerHost        string
	ServerPort        int
	OnProgress        func(percent float64, message string)
	OnGameStart       func()
	OnGameFinish      func(exitCode int)
	OnLANPortDetected func(port int)
}

// LaunchGame orchestrates the full sequence of verifying files, building arguments, and spawning the Minecraft process.
func LaunchGame(opts LaunchOptions) (*exec.Cmd, error) {
	mcDir := platform.GetMinecraftDir()
	versionsDir := filepath.Join(mcDir, "versions", opts.VersionID)

	// 1. Ensure version and all dependencies (libraries, assets, client jar) are installed
	pkg, err := EnsureVersionInstalled(opts.VersionID, opts.OnProgress)
	if err != nil {
		return nil, fmt.Errorf("failed to prepare version %s: %w", opts.VersionID, err)
	}

	var parentPkg *VersionPackage
	if pkg.InheritsFrom != "" {
		parentPkg, _ = LoadVersionPackage(pkg.InheritsFrom, "")
	}

	// 2. Locate Java runtime based on JavaRuntimeMode (auto, system, custom)
	var javaPath string
	switch opts.JavaRuntimeMode {
	case "custom":
		javaPath = strings.TrimSpace(opts.CustomJava)
		if javaPath == "" {
			return nil, fmt.Errorf("в настройках выбран режим 'Свой', но путь к Java не указан. Укажите путь к исполняемому файлу java")
		}
		if _, err := os.Stat(javaPath); err != nil {
			return nil, fmt.Errorf("указанный файл Java не найден: %s", javaPath)
		}
	case "system":
		sysJava, err := exec.LookPath("java")
		if err != nil {
			return nil, fmt.Errorf("системная Java не найдена в PATH (переменных окружения)")
		}
		javaPath = sysJava
	case "auto", "":
		if opts.CustomJava != "" && opts.JavaRuntimeMode == "" {
			javaPath = opts.CustomJava
		} else {
			runtimes := java.DetectRuntimes()
			bestPath, reqMajor, err := java.SelectBestJava(opts.VersionID, runtimes)
			if err != nil {
				if opts.OnProgress != nil {
					opts.OnProgress(10, fmt.Sprintf("Подготовка Java %d для версии %s...", reqMajor, opts.VersionID))
				}
				dlJava, dlErr := java.EnsureJavaRuntime(reqMajor, opts.OnProgress)
				if dlErr != nil {
					return nil, fmt.Errorf("для версии %s требуется Java %d, но не удалось автоматически установить её: %w", opts.VersionID, reqMajor, dlErr)
				}
				bestPath = dlJava
			}
			javaPath = bestPath
		}
	}

	if opts.OnProgress != nil {
		opts.OnProgress(85, "Сборка ClassPath и окружения...")
	}

	// 3. Collect libraries and natives
	var libPaths []string
	librariesDir := filepath.Join(mcDir, "libraries")
	nativesDir := filepath.Join(versionsDir, "natives")

	seenLibs := make(map[string]bool)
	collectLibraries := func(libs []LibraryEntry) {
		for _, lib := range libs {
			if !CheckRules(lib.Rules) {
				continue
			}

			if lib.Downloads.Artifact != nil && lib.Downloads.Artifact.Path != "" {
				fullPath := filepath.Join(librariesDir, lib.Downloads.Artifact.Path)
				if _, err := os.Stat(fullPath); err == nil && !seenLibs[fullPath] {
					seenLibs[fullPath] = true
					libPaths = append(libPaths, fullPath)
				}
			} else if lib.Name != "" {
				if relPath, err := MavenCoordinatesToPath(lib.Name); err == nil {
					fullPath := filepath.Join(librariesDir, relPath)
					if _, errS := os.Stat(fullPath); errS == nil && !seenLibs[fullPath] {
						seenLibs[fullPath] = true
						libPaths = append(libPaths, fullPath)
					}
				}
			}
		}
	}

	if parentPkg != nil {
		collectLibraries(MergeLibraries(parentPkg.Libraries, pkg.Libraries))
	} else {
		collectLibraries(pkg.Libraries)
	}

	// 4. Client JAR
	clientJar := filepath.Join(versionsDir, opts.VersionID+".jar")
	if _, err := os.Stat(clientJar); os.IsNotExist(err) && parentPkg != nil {
		parentJar := filepath.Join(mcDir, "versions", parentPkg.ID, parentPkg.ID+".jar")
		if _, errP := os.Stat(parentJar); errP == nil {
			clientJar = parentJar
		}
	}

	// 4.5 Ensure any OptiFine diff/installer library on classpath is patched against clientJar.
	if err := ensurePatchedOptiFineLibraries(libPaths, clientJar, javaPath, opts.OnProgress); err != nil {
		return nil, fmt.Errorf("failed to prepare OptiFine library: %w", err)
	}

	// 5. Classpath
	classpath := BuildClasspath(libPaths, clientJar)

	if opts.OnProgress != nil {
		opts.OnProgress(90, "Формирование аргументов запуска...")
	}

	// 6. Auth profile & custom skin bridge
	var (
		playerName         string
		userUUID           string
		userToken          string
		userType           string
		userPropsJSON      string
		authlibPath        string
		vesperAPIBaseURL   string
	)

	if opts.AccountType == "microsoft" && opts.MicrosoftSession != nil && opts.MicrosoftSession.AccessToken != "" {
		playerName = opts.MicrosoftSession.Username
		userUUID = opts.MicrosoftSession.UUID
		userToken = opts.MicrosoftSession.AccessToken
		userType = "msa"
		userPropsJSON = "{}"
	} else {
		profile := auth.CreateOfflineProfile(opts.Nickname)
		playerName = profile.Username
		userUUID = profile.UUID
		userToken = profile.AccessToken
		userType = "mojang"
		if isLegacyVersion(opts.VersionID) {
			raw := strings.ReplaceAll(profile.UUID, "-", "")
			userUUID = raw
			userToken = raw
		}

		// Start local Vesper Yggdrasil server & attach authlib-injector for custom skins
		if srv, srvErr := auth.GetOrStartVesperAuthServer(opts.SkinRegistry, opts.CloudAPIBaseURL); srvErr == nil && srv != nil {
			skinPNG := opts.SkinPNG
			skinURL := opts.SkinURL
			isSlim := opts.SkinIsSlim

			// If no local PNG selected, check cloud skin registry for this user
			if len(skinPNG) == 0 && (skinURL == "" || strings.HasPrefix(skinURL, "/assets/")) && opts.SkinRegistry != nil {
				if cloudEntry := opts.SkinRegistry.GetByUsername(opts.CloudAPIBaseURL, playerName); cloudEntry != nil {
					if cloudEntry.TextureURL != "" {
						skinURL = cloudEntry.TextureURL
						isSlim = cloudEntry.IsSlim
					}
				}
			}
			if strings.HasPrefix(skinURL, "/assets/") || strings.HasPrefix(skinURL, "data:") {
				skinURL = ""
			}

			if prepared, regErr := srv.RegisterProfile(playerName, profile.UUID, userToken, skinURL, skinPNG, isSlim); regErr == nil && prepared != nil {
				userPropsJSON = prepared.UserPropertiesJSON
				vesperAPIBaseURL = prepared.APIBaseURL
			}

			if opts.OnProgress != nil {
				opts.OnProgress(92, "Подготовка модуля скинов...")
			}
			ctxAuthlib, cancelAuthlib := context.WithTimeout(context.Background(), 20*time.Second)
			if jarPath, injErr := auth.EnsureAuthlibInjector(ctxAuthlib); injErr == nil && jarPath != "" {
				authlibPath = jarPath
			}
			cancelAuthlib()
		}
	}

	// 7. Assets resolution
	assetsDir := filepath.Join(mcDir, "assets")
	assetIndex := pkg.Assets
	if assetIndex == "" && pkg.AssetIndex != nil {
		assetIndex = pkg.AssetIndex.ID
	}
	if assetIndex == "" && parentPkg != nil {
		assetIndex = parentPkg.Assets
		if assetIndex == "" && parentPkg.AssetIndex != nil {
			assetIndex = parentPkg.AssetIndex.ID
		}
	}
	if assetIndex == "" {
		assetIndex = "legacy"
	}

	mainClass := pkg.MainClass
	if mainClass == "" && parentPkg != nil {
		mainClass = parentPkg.MainClass
	}
	if mainClass == "" {
		mainClass = "net.minecraft.client.main.Main"
	}

	var gameArgsList []any
	var jvmArgsList []any
	if parentPkg != nil && parentPkg.Arguments != nil {
		gameArgsList = append(gameArgsList, parentPkg.Arguments.Game...)
		jvmArgsList = append(jvmArgsList, parentPkg.Arguments.Jvm...)
	}
	if pkg.Arguments != nil {
		gameArgsList = append(gameArgsList, pkg.Arguments.Game...)
		jvmArgsList = append(jvmArgsList, pkg.Arguments.Jvm...)
	}

	parentID := ""
	if parentPkg != nil {
		parentID = parentPkg.ID
	}

	gameDir := strings.TrimSpace(opts.GameDir)
	if gameDir == "" {
		gameDir = mcDir
	} else {
		_ = os.MkdirAll(gameDir, 0755)
	}

	ctx := LaunchContext{
		MinecraftDir:        gameDir,
		VersionID:           opts.VersionID,
		ParentVersionID:     parentID,
		NativesDir:          nativesDir,
		Classpath:           classpath,
		MainClass:           mainClass,
		Username:            playerName,
		UUID:                userUUID,
		AccessToken:         userToken,
		UserType:            userType,
		VersionType:         "release",
		UserPropertiesJSON:  userPropsJSON,
		AuthlibInjectorPath: authlibPath,
		VesperAPIBaseURL:    vesperAPIBaseURL,
		AssetsDir:           assetsDir,
		AssetIndex:          assetIndex,
		MemoryMb:            opts.MemoryMb,
		CustomJvm:           opts.CustomJvm,
		GameArgs:            gameArgsList,
		JvmArgs:             jvmArgsList,
	}

	jvmArgs := BuildJvmArguments(ctx)
	mcArgs := pkg.MinecraftArguments
	if mcArgs == "" && parentPkg != nil {
		mcArgs = parentPkg.MinecraftArguments
	}
	gameArgs := BuildGameArguments(ctx, mcArgs)

	var finalArgs []string
	finalArgs = append(finalArgs, jvmArgs...)
	finalArgs = append(finalArgs, ctx.MainClass)
	finalArgs = append(finalArgs, gameArgs...)
	if strings.TrimSpace(opts.ServerHost) != "" {
		finalArgs = append(finalArgs, "--server", strings.TrimSpace(opts.ServerHost))
		if opts.ServerPort > 0 {
			finalArgs = append(finalArgs, "--port", strconv.Itoa(opts.ServerPort))
		}
	}

	if opts.OnProgress != nil {
		opts.OnProgress(100, "Запуск процесса...")
	}

	cmd := exec.Command(javaPath, finalArgs...)
	cmd.Dir = mcDir

	// Setup logging
	stdoutPipe, _ := cmd.StdoutPipe()
	stderrPipe, _ := cmd.StderrPipe()

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("failed to start Minecraft process: %w", err)
	}

	if opts.OnGameStart != nil {
		opts.OnGameStart()
	}

	// Stream stdout & stderr
	go func() {
		logFile, _ := os.Create(filepath.Join(mcDir, "game-latest.log"))
		scanner := bufio.NewScanner(stdoutPipe)
		lanRe := regexp.MustCompile(`(?:Started serving on [^:]+:|Local game hosted on port )(\d{2,5})`)
		for scanner.Scan() {
			line := scanner.Text()
			if logFile != nil {
				_, _ = logFile.WriteString(line + "\n")
			}
			if opts.OnLANPortDetected != nil {
				if m := lanRe.FindStringSubmatch(line); len(m) == 2 {
					if port, err := strconv.Atoi(m[1]); err == nil && port > 0 && port <= 65535 {
						opts.OnLANPortDetected(port)
					}
				}
			}
		}
		if logFile != nil {
			_ = logFile.Close()
		}
	}()

	go func() {
		scanner := bufio.NewScanner(stderrPipe)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.Contains(line, "ERROR") || strings.Contains(line, "Exception") {
				fmt.Println("[MC Error]", line)
			}
		}
	}()

	// Wait for exit
	go func() {
		err := cmd.Wait()
		exitCode := 0
		if err != nil {
			if exitErr, ok := err.(*exec.ExitError); ok {
				exitCode = exitErr.ExitCode()
			} else {
				exitCode = 1
			}
		}
		if opts.OnGameFinish != nil {
			opts.OnGameFinish(exitCode)
		}
	}()

	return cmd, nil
}

func isLegacyVersion(versionID string) bool {
	v := strings.ToLower(versionID)
	legacyMarkers := []string{"1.16", "1.15", "1.14", "1.13", "1.12", "1.11", "1.10", "1.9", "1.8", "1.7", "1.6", "1.5"}
	for _, marker := range legacyMarkers {
		if strings.Contains(v, marker) {
			return true
		}
	}
	return false
}

func isOptiFinePatchArchive(jarPath string) bool {
	if strings.TrimSpace(jarPath) == "" {
		return false
	}
	r, err := zip.OpenReader(jarPath)
	if err != nil {
		return false
	}
	defer r.Close()

	var hasPatcherClass, hasPatchEntries bool
	for _, f := range r.File {
		if f.Name == "optifine/Patcher.class" {
			hasPatcherClass = true
		} else if strings.HasPrefix(strings.ToLower(f.Name), "patch/") {
			hasPatchEntries = true
		}
		if hasPatcherClass && hasPatchEntries {
			return true
		}
	}
	return false
}

func ensurePatchedOptiFineLibraries(libPaths []string, baseClientJar, javaPath string, onProgress func(percent float64, message string)) error {
	if baseClientJar == "" || javaPath == "" {
		return nil
	}
	if _, err := os.Stat(baseClientJar); err != nil {
		return nil
	}
	for _, libPath := range libPaths {
		if !strings.Contains(strings.ToLower(filepath.Base(libPath)), "optifine") {
			continue
		}
		if !isOptiFinePatchArchive(libPath) {
			continue
		}

		ext := filepath.Ext(libPath)
		stem := strings.TrimSuffix(libPath, ext)
		installerArchivePath := stem + "-installer" + ext
		if !isOptiFinePatchArchive(installerArchivePath) {
			src, err := os.Open(libPath)
			if err != nil {
				return fmt.Errorf("open OptiFine installer archive: %w", err)
			}
			tmpCopy := installerArchivePath + ".tmp"
			dst, err := os.Create(tmpCopy)
			if err != nil {
				_ = src.Close()
				return fmt.Errorf("create OptiFine installer backup: %w", err)
			}
			_, copyErr := io.Copy(dst, src)
			_ = src.Close()
			if closeErr := dst.Close(); closeErr != nil && copyErr == nil {
				copyErr = closeErr
			}
			if copyErr != nil {
				_ = os.Remove(tmpCopy)
				return fmt.Errorf("copy OptiFine installer backup: %w", copyErr)
			}
			if err := os.Rename(tmpCopy, installerArchivePath); err != nil {
				_ = os.Remove(tmpCopy)
				return fmt.Errorf("finalize OptiFine installer backup: %w", err)
			}
		}

		if onProgress != nil {
			onProgress(88, "Патчинг OptiFine...")
		}
		_ = os.Remove(libPath)

		cmd := exec.Command(javaPath, "-cp", installerArchivePath, "optifine.Patcher", baseClientJar, installerArchivePath, libPath)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("optifine.Patcher failed (%v): %s", err, strings.TrimSpace(string(out)))
		}
		if info, err := os.Stat(libPath); err != nil || info.Size() == 0 {
			return fmt.Errorf("optifine.Patcher did not produce %s", libPath)
		}
	}
	return nil
}
