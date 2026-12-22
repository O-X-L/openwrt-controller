// Package firmwareimage resolves the official OpenWrt sysupgrade image for a
// model (from the release's profiles.json) and stores images on the
// controller's data volume (content-addressed by sha256) - the server half of
// the firmware-image cache.
package firmwareimage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"controller/internal/config/openwrt_models"
)

// DefaultBaseURL is the official OpenWrt download server.
const DefaultBaseURL = "https://downloads.openwrt.org"

// maxIndexBytes bounds the profiles.json read (the real file is a few hundred
// KiB); safety cap against a misbehaving upstream.
const maxIndexBytes = 8 << 20

// ResolvedImage is the official sysupgrade image for a model: its download URL
// and trusted sha256 (read from the release's profiles.json).
type ResolvedImage struct {
	URL    string
	SHA256 string
}

// Resolve looks up the sysupgrade image URL + sha256 for model in the given
// OpenWrt version. baseURL is the download server (DefaultBaseURL in
// production; tests point it at a fake server).
func Resolve(ctx context.Context, client *http.Client, baseURL, version string, model openwrt_models.OpenWRTModel) (ResolvedImage, error) {
	target, subtarget, err := splitPlatform(model.FirmwarePlatform)
	if err != nil {
		return ResolvedImage{}, err
	}
	base := strings.TrimSuffix(baseURL, "/")
	profilesURL := fmt.Sprintf("%s/releases/%s/targets/%s/%s/profiles.json", base, version, target, subtarget)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, profilesURL, nil)
	if err != nil {
		return ResolvedImage{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return ResolvedImage{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ResolvedImage{}, fmt.Errorf("firmware image: profiles index for %s/%s returned %s", target, subtarget, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxIndexBytes))
	if err != nil {
		return ResolvedImage{}, err
	}

	var index struct {
		Profiles map[string]struct {
			Images []struct {
				Name   string `json:"name"`
				Type   string `json:"type"`
				SHA256 string `json:"sha256"`
			} `json:"images"`
		} `json:"profiles"`
	}
	if err := json.Unmarshal(body, &index); err != nil {
		return ResolvedImage{}, fmt.Errorf("firmware image: profiles index is not valid JSON: %w", err)
	}

	profile, ok := index.Profiles[model.FirmwareID]
	if !ok {
		return ResolvedImage{}, fmt.Errorf("firmware image: model %q is not available for release %s", model.FirmwareID, version)
	}
	for _, img := range profile.Images {
		if img.Type != "sysupgrade" || img.SHA256 == "" {
			continue
		}
		return ResolvedImage{
			URL:    fmt.Sprintf("%s/releases/%s/targets/%s/%s/%s", base, version, target, subtarget, img.Name),
			SHA256: img.SHA256,
		}, nil
	}
	return ResolvedImage{}, fmt.Errorf("firmware image: no sysupgrade image for model %q in release %s", model.FirmwareID, version)
}

// splitPlatform splits a FirmwarePlatform like "ath79/generic" into target and
// subtarget.
func splitPlatform(platform string) (target, subtarget string, err error) {
	parts := strings.Split(platform, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("firmware image: invalid firmware platform %q", platform)
	}
	return parts[0], parts[1], nil
}

// Save streams r to a content-addressed file under dir (<dir>/<sha256>.bin) and
// returns the final path, size and sha256. The hash is computed while writing,
// so the same content always lands on the same path (natural dedup); re-saving
// identical content atomically replaces the file with identical bytes.
func Save(r io.Reader, dir string) (path string, size int64, sum string, err error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", 0, "", err
	}
	tmp, err := os.CreateTemp(dir, ".fw-*.tmp")
	if err != nil {
		return "", 0, "", err
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }() // no-op once renamed

	h := sha256.New()
	size, err = io.Copy(io.MultiWriter(tmp, h), r)
	if err != nil {
		_ = tmp.Close()
		return "", 0, "", err
	}
	sum = hex.EncodeToString(h.Sum(nil))
	if err := tmp.Close(); err != nil {
		return "", 0, "", err
	}

	final := filepath.Join(dir, sum+".bin")
	if err := os.Rename(tmpPath, final); err != nil {
		return "", 0, "", err
	}
	return final, size, sum, nil
}

// FileSHA256 computes the sha256 of the file at path - the re-verification the
// upgrade dispatch performs against the DB row before pushing an image.
func FileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Download fetches url, stores it via Save, and verifies the resulting sha256
// equals expectedSHA (refusing to keep the file otherwise).
func Download(ctx context.Context, client *http.Client, url, expectedSHA, dir string) (path string, size int64, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", 0, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", 0, fmt.Errorf("firmware image: download returned %s", resp.Status)
	}

	path, size, sum, err := Save(resp.Body, dir)
	if err != nil {
		return "", 0, err
	}
	if sum != expectedSHA {
		_ = os.Remove(path)
		return "", 0, fmt.Errorf("firmware image: checksum mismatch (got %s, want %s)", sum, expectedSHA)
	}
	return path, size, nil
}
