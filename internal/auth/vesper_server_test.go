package auth

import (
	"bytes"
	"crypto"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"strings"
	"testing"

	"vesper-launcher/internal/skins"
)

func TestVesperAuthServerFlowAndSignature(t *testing.T) {
	reg := skins.NewRegistry()
	srv, err := NewVesperAuthServer(reg, "https://vesper-account-api.vesper-account-api.workers.dev")
	if err != nil {
		t.Fatalf("failed to start VesperAuthServer: %v", err)
	}
	defer srv.Close()

	// 1. Metadata endpoint
	resp, err := http.Get(srv.APIBaseURL())
	if err != nil {
		t.Fatalf("GET metadata failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 metadata, got %d", resp.StatusCode)
	}
	var meta struct {
		SkinDomains        []string `json:"skinDomains"`
		SignaturePublickey string   `json:"signaturePublickey"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&meta); err != nil {
		t.Fatalf("decode metadata failed: %v", err)
	}
	if !strings.Contains(meta.SignaturePublickey, "BEGIN PUBLIC KEY") {
		t.Fatalf("expected PEM public key, got %q", meta.SignaturePublickey)
	}

	// 2. Register profile with skin PNG
	fakePNG := []byte("\x89PNG\r\n\x1a\nfake-skin-bytes")
	prof := CreateOfflineProfile("VesperTester")
	prep, err := srv.RegisterProfile(prof.Username, prof.UUID, prof.AccessToken, "", fakePNG, true)
	if err != nil {
		t.Fatalf("RegisterProfile failed: %v", err)
	}
	if prep.UserPropertiesJSON == "" || prep.UserPropertiesJSON == "{}" {
		t.Fatalf("expected texture properties JSON, got %q", prep.UserPropertiesJSON)
	}

	// 3. Session profile lookup & RSA-SHA1 signature verification
	compactUUID := skins.CompactUUID(prof.UUID)
	profResp, err := http.Get(srv.APIBaseURL() + "/sessionserver/session/minecraft/profile/" + compactUUID)
	if err != nil {
		t.Fatalf("GET session profile failed: %v", err)
	}
	defer profResp.Body.Close()
	if profResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 session profile, got %d", profResp.StatusCode)
	}
	var sessProf struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		Properties []struct {
			Name      string `json:"name"`
			Value     string `json:"value"`
			Signature string `json:"signature"`
		} `json:"properties"`
	}
	if err := json.NewDecoder(profResp.Body).Decode(&sessProf); err != nil {
		t.Fatalf("decode session profile failed: %v", err)
	}
	if len(sessProf.Properties) != 1 || sessProf.Properties[0].Signature == "" {
		t.Fatalf("expected signed texture property, got %+v", sessProf.Properties)
	}

	block, _ := pem.Decode([]byte(meta.SignaturePublickey))
	pubAny, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		t.Fatalf("parse public key failed: %v", err)
	}
	rsaPub := pubAny.(*rsa.PublicKey)
	sigBytes, err := base64.StdEncoding.DecodeString(sessProf.Properties[0].Signature)
	if err != nil {
		t.Fatalf("decode signature failed: %v", err)
	}
	digest := sha1.Sum([]byte(sessProf.Properties[0].Value))
	if err := rsa.VerifyPKCS1v15(rsaPub, crypto.SHA1, digest[:], sigBytes); err != nil {
		t.Fatalf("RSA-SHA1 signature verification failed: %v", err)
	}

	// 4. Verify skin URL extracted from textureValue serves PNG bytes
	skinURL, slim, ok := skins.ExtractSkinDescriptor(sessProf.Properties[0].Value)
	if !ok || !slim {
		t.Fatalf("expected slim texture descriptor, got ok=%v slim=%v", ok, slim)
	}
	imgResp, err := http.Get(skinURL)
	if err != nil {
		t.Fatalf("GET hosted skin failed: %v", err)
	}
	defer imgResp.Body.Close()
	if imgResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 skin PNG, got %d", imgResp.StatusCode)
	}

	// 5. Join & hasJoined
	joinBody, _ := json.Marshal(map[string]string{
		"accessToken":     prof.AccessToken,
		"selectedProfile": compactUUID,
		"serverId":        "srv-hash-123",
	})
	joinResp, err := http.Post(srv.APIBaseURL()+"/sessionserver/session/minecraft/join", "application/json", bytes.NewReader(joinBody))
	if err != nil || joinResp.StatusCode != http.StatusNoContent {
		t.Fatalf("join failed: resp=%v err=%v", joinResp, err)
	}
	joinResp.Body.Close()

	hjResp, err := http.Get(srv.APIBaseURL() + "/sessionserver/session/minecraft/hasJoined?username=VesperTester&serverId=srv-hash-123")
	if err != nil || hjResp.StatusCode != http.StatusOK {
		t.Fatalf("hasJoined failed: resp=%v err=%v", hjResp, err)
	}
	hjResp.Body.Close()

	// 6. Privileges endpoint
	privResp, err := http.Get(srv.APIBaseURL() + "/minecraftservices/privileges")
	if err != nil || privResp.StatusCode != http.StatusOK {
		t.Fatalf("privileges failed: resp=%v err=%v", privResp, err)
	}
	privResp.Body.Close()
}
