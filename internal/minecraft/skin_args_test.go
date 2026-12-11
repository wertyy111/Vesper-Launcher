package minecraft

import (
	"strings"
	"testing"
)

func TestAuthlibInjectorJvmAndGameArgs(t *testing.T) {
	props := `[{"name":"textures","value":"abc","signature":"sig"}]`
	ctx := LaunchContext{
		MinecraftDir:        "/test/.minecraft",
		VersionID:           "1.16.5",
		NativesDir:          "/test/natives",
		Classpath:           "/test/cp.jar",
		Username:            "VesperPlayer",
		UUID:                "11111111222233334444555555555555",
		AccessToken:         "11111111222233334444555555555555",
		UserType:            "mojang",
		VersionType:         "release",
		UserPropertiesJSON:  props,
		AuthlibInjectorPath: "/tmp/authlib-injector.jar",
		VesperAPIBaseURL:    "http://127.0.0.1:45123/vesper",
		MemoryMb:            2048,
	}

	jvmArgs := strings.Join(BuildJvmArguments(ctx), " ")
	if !strings.Contains(jvmArgs, "-javaagent:/tmp/authlib-injector.jar=http://127.0.0.1:45123/vesper") {
		t.Fatalf("expected authlib-injector javaagent in JVM args: %s", jvmArgs)
	}
	if strings.Contains(jvmArgs, "nope.invalid") {
		t.Fatalf("nope.invalid should not override hosts when authlib-injector is active: %s", jvmArgs)
	}

	gameArgs := strings.Join(BuildGameArguments(ctx, ""), " ")
	if !strings.Contains(gameArgs, "--userProperties "+props) {
		t.Fatalf("expected --userProperties in game args: %s", gameArgs)
	}
	if !strings.Contains(gameArgs, "--profileProperties "+props) {
		t.Fatalf("expected --profileProperties in game args: %s", gameArgs)
	}
}

func TestMicrosoftAccountSkipsOfflineOverrides(t *testing.T) {
	ctx := LaunchContext{
		MinecraftDir: "/test/.minecraft",
		VersionID:    "1.16.5",
		NativesDir:   "/test/natives",
		Classpath:    "/test/cp.jar",
		Username:     "OfficialUser",
		UUID:         "11111111222233334444555555555555",
		AccessToken:  "msa-token",
		UserType:     "msa",
		VersionType:  "release",
		MemoryMb:     2048,
	}

	jvmArgs := strings.Join(BuildJvmArguments(ctx), " ")
	if strings.Contains(jvmArgs, "nope.invalid") {
		t.Fatalf("Microsoft account should not use nope.invalid hosts: %s", jvmArgs)
	}
	if strings.Contains(jvmArgs, "-javaagent:") {
		t.Fatalf("Microsoft account should not attach offline authlib-injector: %s", jvmArgs)
	}
}
