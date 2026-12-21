package firmwareimage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"controller/internal/config/openwrt_models"
)

func TestResolve(t *testing.T) {
	profilesJSON := `{"profiles":{
		"tplink_eap225-v3":{
			"images":[
				{"name":"openwrt-25.12.6-ath79-generic-tplink_eap225-v3-initramfs-kernel.bin","type":"kernel","sha256":"k"},
				{"name":"openwrt-25.12.6-ath79-generic-tplink_eap225-v3-squashfs-sysupgrade.bin","type":"sysupgrade","sha256":"deadbeef"}
			]
		}
	}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/releases/25.12.6/targets/ath79/generic/profiles.json" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(profilesJSON))
	}))
	defer srv.Close()

	model := openwrt_models.OpenWRTModel{FirmwarePlatform: "ath79/generic", FirmwareID: "tplink_eap225-v3"}
	got, err := Resolve(context.Background(), srv.Client(), srv.URL, "25.12.6", model)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantURL := srv.URL + "/releases/25.12.6/targets/ath79/generic/openwrt-25.12.6-ath79-generic-tplink_eap225-v3-squashfs-sysupgrade.bin"
	if got.URL != wantURL {
		t.Errorf("URL = %q, want %q", got.URL, wantURL)
	}
	if got.SHA256 != "deadbeef" {
		t.Errorf("sha256 = %q, want deadbeef", got.SHA256)
	}
}

func TestResolveUnknownModel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"profiles":{}}`))
	}))
	defer srv.Close()

	model := openwrt_models.OpenWRTModel{FirmwarePlatform: "ath79/generic", FirmwareID: "nope"}
	if _, err := Resolve(context.Background(), srv.Client(), srv.URL, "25.12.6", model); err == nil {
		t.Fatal("expected an error for an unknown model")
	}
}

func TestResolveBadPlatform(t *testing.T) {
	model := openwrt_models.OpenWRTModel{FirmwarePlatform: "invalid", FirmwareID: "x"}
	if _, err := Resolve(context.Background(), nil, "https://x", "1", model); err == nil {
		t.Fatal("expected an error for a bad platform")
	}
}

func TestSaveContentAddressed(t *testing.T) {
	dir := t.TempDir()
	content := "hello firmware"

	path, size, sum, err := Save(strings.NewReader(content), dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	h := sha256.Sum256([]byte(content))
	wantSum := hex.EncodeToString(h[:])
	if sum != wantSum {
		t.Errorf("sum = %q, want %q", sum, wantSum)
	}
	if size != int64(len(content)) {
		t.Errorf("size = %d, want %d", size, len(content))
	}
	if path != filepath.Join(dir, wantSum+".bin") {
		t.Errorf("path = %q, want content-addressed path", path)
	}
	if got, _ := os.ReadFile(path); string(got) != content {
		t.Errorf("stored content = %q, want %q", got, content)
	}
}

func TestDownloadVerifiesChecksum(t *testing.T) {
	content := []byte("firmware-bytes")
	h := sha256.Sum256(content)
	goodSum := hex.EncodeToString(h[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(content)
	}))
	defer srv.Close()

	dir := t.TempDir()
	if _, _, err := Download(context.Background(), srv.Client(), srv.URL, goodSum, dir); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// A wrong expected hash must refuse to keep the file. Use different content
	// (a genuine tamper) so it lands on its own content-addressed path, which
	// Download removes on mismatch.
	tampered := append([]byte(nil), content...)
	tampered = append(tampered, 'x')
	hsrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(tampered)
	}))
	defer hsrv.Close()
	if _, _, err := Download(context.Background(), hsrv.Client(), hsrv.URL, goodSum, dir); err == nil {
		t.Fatal("expected a checksum mismatch error")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("expected exactly one stored file (the good one), got %d", len(entries))
	}
}
