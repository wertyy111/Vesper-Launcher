package minecraft

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func createTestZip(t *testing.T, path string, entries map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create zip %s: %v", path, err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create zip entry %s: %v", name, err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("write zip entry %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip %s: %v", path, err)
	}
}

func TestIsOptiFinePatchArchive(t *testing.T) {
	dir := t.TempDir()

	patchJar := filepath.Join(dir, "OptiFine-1.16.5_HD_U_G6.jar")
	createTestZip(t, patchJar, map[string]string{
		"optifine/Patcher.class":                           "stub",
		"patch/com/mojang/blaze3d/platform/GLX.class.xdelta": "delta",
	})
	if !isOptiFinePatchArchive(patchJar) {
		t.Fatalf("expected %s to be detected as an OptiFine patch archive", patchJar)
	}

	patchedJar := filepath.Join(dir, "OptiFine-1.16.5_HD_U_G8.jar")
	createTestZip(t, patchedJar, map[string]string{
		"com/mojang/blaze3d/platform/GLX.class": "compiled",
	})
	if isOptiFinePatchArchive(patchedJar) {
		t.Fatalf("expected %s NOT to be detected as an unpatched archive", patchedJar)
	}
}
