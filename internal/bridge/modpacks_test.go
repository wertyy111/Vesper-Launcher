package bridge

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func writeTestZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestInspectModpackArchive(t *testing.T) {
	dir := t.TempDir()

	mrpackPath := filepath.Join(dir, "fabulously-optimized.mrpack")
	writeTestZip(t, mrpackPath, map[string]string{
		"modrinth.index.json": `{"name":"Fabulously Optimized","dependencies":{"minecraft":"1.21.1","fabric-loader":"0.16.5"}}`,
	})
	info := inspectModpackArchive(mrpackPath)
	if info.DisplayName != "1.21.1 - Fabric - Fabulously Optimized" {
		t.Fatalf("got DisplayName=%q", info.DisplayName)
	}
	if info.LaunchVersionID != "fabric-1.21.1" {
		t.Fatalf("got LaunchVersionID=%q", info.LaunchVersionID)
	}

	cfPath := filepath.Join(dir, "better-mc.zip")
	writeTestZip(t, cfPath, map[string]string{
		"manifest.json": `{"name":"Better MC","minecraft":{"version":"1.20.1","modLoaders":[{"id":"forge-47.2.0","primary":true}]}}`,
	})
	cfInfo := inspectModpackArchive(cfPath)
	if cfInfo.DisplayName != "1.20.1 - Forge - Better MC" {
		t.Fatalf("got DisplayName=%q", cfInfo.DisplayName)
	}
	if cfInfo.LaunchVersionID != "forge-1.20.1" {
		t.Fatalf("got LaunchVersionID=%q", cfInfo.LaunchVersionID)
	}
}
