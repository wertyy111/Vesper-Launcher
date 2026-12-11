package skins

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
)

func makeTestSkinPNG(t *testing.T, width, height int, slim bool) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.NRGBA{R: 120, G: 80, B: 200, A: 255})
		}
	}
	if slim && height == width {
		scale := width / 64
		for y := 20 * scale; y < 32*scale; y++ {
			for x := 54 * scale; x < 56*scale; x++ {
				img.Set(x, y, color.NRGBA{R: 0, G: 0, B: 0, A: 0})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("failed to encode test png: %v", err)
	}
	return buf.Bytes()
}

func TestValidateAndInspectSkinPNG(t *testing.T) {
	classicPNG := makeTestSkinPNG(t, 64, 64, false)
	isSlim, w, h, err := ValidateAndInspectSkinPNG(classicPNG)
	if err != nil {
		t.Fatalf("classic skin failed validation: %v", err)
	}
	if w != 64 || h != 64 || isSlim {
		t.Fatalf("unexpected classic skin metadata: w=%d h=%d slim=%v", w, h, isSlim)
	}

	slimPNG := makeTestSkinPNG(t, 64, 64, true)
	isSlim, _, _, err = ValidateAndInspectSkinPNG(slimPNG)
	if err != nil {
		t.Fatalf("slim skin failed validation: %v", err)
	}
	if !isSlim {
		t.Fatalf("expected slim detection=true for 64x64 transparent cutout")
	}

	legacyPNG := makeTestSkinPNG(t, 64, 32, false)
	if _, _, _, err := ValidateAndInspectSkinPNG(legacyPNG); err != nil {
		t.Fatalf("64x32 legacy skin should be valid: %v", err)
	}

	badPNG := makeTestSkinPNG(t, 50, 50, false)
	if _, _, _, err := ValidateAndInspectSkinPNG(badPNG); err == nil {
		t.Fatalf("expected error for 50x50 non-skin PNG")
	}
}

func TestBuildAndExtractTextureValue(t *testing.T) {
	val := BuildTextureValue("Steve", "11111111222233334444555555555555", "https://example.com/skin.png", true)
	u, slim, ok := ExtractSkinDescriptor(val)
	if !ok {
		t.Fatalf("expected ExtractSkinDescriptor ok=true")
	}
	if u != "https://example.com/skin.png" || !slim {
		t.Fatalf("unexpected extracted descriptor: url=%q slim=%v", u, slim)
	}
}

func TestRegistryCloudPublishAndLookup(t *testing.T) {
	skinBytes := makeTestSkinPNG(t, 64, 64, true)
	var publishedCalled bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/profile/skin":
			if r.Header.Get("Authorization") != "Bearer tok_123" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			publishedCalled = true
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"skin": map[string]any{
					"username":     "VesperUser",
					"uuid":         BuildOfflineUUID("VesperUser"),
					"offlineUuid":  BuildOfflineUUID("VesperUser"),
					"textureValue": BuildTextureValue("VesperUser", CompactUUID(BuildOfflineUUID("VesperUser")), "https://example.com/s.png", true),
					"textureUrl":   "https://example.com/s.png",
					"updatedAtUtc": "2026-12-11T13:00:00Z",
				},
			})
		case "/api/v1/profile/skin/by-username":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"entry": map[string]any{
					"username":     "FriendUser",
					"uuid":         BuildOfflineUUID("FriendUser"),
					"offlineUuid":  BuildOfflineUUID("FriendUser"),
					"textureValue": BuildTextureValue("FriendUser", CompactUUID(BuildOfflineUUID("FriendUser")), "https://example.com/f.png", false),
					"textureUrl":   "https://example.com/f.png",
					"updatedAtUtc": "2026-12-11T13:00:00Z",
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	reg := NewRegistry()
	reg.filePath = t.TempDir() + "/skin-registry.json"

	entry, err := reg.PublishToCloud(srv.URL, "tok_123", "VesperUser", skinBytes, true)
	if err != nil {
		t.Fatalf("PublishToCloud failed: %v", err)
	}
	if !publishedCalled || entry.TextureURL != "https://example.com/s.png" {
		t.Fatalf("unexpected publish entry: %+v", entry)
	}

	friend := reg.GetByUsername(srv.URL, "FriendUser")
	if friend == nil || friend.TextureURL != "https://example.com/f.png" {
		t.Fatalf("expected remote friend entry, got %+v", friend)
	}
}
