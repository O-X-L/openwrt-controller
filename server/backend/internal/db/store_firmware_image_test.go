package db

import (
	"errors"
	"testing"
	"time"

	"controller/internal/types"
)

func newTestFirmwareImageStore(t *testing.T) *DefaultFirmwareImageStore {
	t.Helper()
	return &DefaultFirmwareImageStore{DB: newTestDB(t)}
}

func TestFirmwareImageCreateAndGet(t *testing.T) {
	store := newTestFirmwareImageStore(t)

	img, err := store.CreateFirmwareImage(types.FirmwareImage{
		Model: "tplink_eap225-v3", Version: "25.12.6", Source: types.FirmwareSourceFirmwareSelector,
		SHA256: "abc123", SizeBytes: 123, FilePath: "/data/firmware/abc123.bin",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if img.ID == 0 {
		t.Fatal("expected a generated id")
	}

	got, err := store.GetFirmwareImageByID(img.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.SHA256 != "abc123" || got.Model != "tplink_eap225-v3" {
		t.Errorf("unexpected image: %+v", got)
	}
}

func TestFirmwareImageListByModelKeepsDuplicates(t *testing.T) {
	store := newTestFirmwareImageStore(t)

	for i, sha := range []string{"a", "b"} {
		if _, err := store.CreateFirmwareImage(types.FirmwareImage{
			Model: "m1", Version: "25.12.6", SHA256: sha, FilePath: sha,
		}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		_ = i
	}
	if _, err := store.CreateFirmwareImage(types.FirmwareImage{
		Model: "m2", Version: "25.12.6", SHA256: "c", FilePath: "c",
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	imgs, err := store.ListFirmwareImagesByModel("m1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(imgs) != 2 {
		t.Fatalf("expected 2 images for m1, got %d", len(imgs))
	}
}

func TestGetFirmwareImageByModelVersionSource(t *testing.T) {
	store := newTestFirmwareImageStore(t)

	if _, err := store.GetFirmwareImageByModelVersionSource("m1", "25.12.7", types.FirmwareSourceFirmwareSelector); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound before any image, got %v", err)
	}

	// An official image and a custom upload for the SAME model+version - the
	// source filter must disambiguate them.
	if _, err := store.CreateFirmwareImage(types.FirmwareImage{Model: "m1", Version: "25.12.7", Source: types.FirmwareSourceFirmwareSelector, SHA256: "official", FilePath: "a"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := store.CreateFirmwareImage(types.FirmwareImage{Model: "m1", Version: "25.12.7", Source: types.FirmwareSourceUploaded, SHA256: "custom", FilePath: "b"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, err := store.GetFirmwareImageByModelVersionSource("m1", "25.12.7", types.FirmwareSourceFirmwareSelector)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.SHA256 != "official" {
		t.Errorf("expected the official image, got %+v", got)
	}

	gotUploaded, err := store.GetFirmwareImageByModelVersionSource("m1", "25.12.7", types.FirmwareSourceUploaded)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotUploaded.SHA256 != "custom" {
		t.Errorf("expected the uploaded image, got %+v", gotUploaded)
	}

	if _, err := store.GetFirmwareImageByModelVersionSource("m1", "25.12.5", types.FirmwareSourceFirmwareSelector); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for a missing version, got %v", err)
	}
	if _, err := store.GetFirmwareImageByModelVersionSource("m2", "25.12.7", types.FirmwareSourceFirmwareSelector); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for a missing model, got %v", err)
	}
}

func TestFirmwareImageDelete(t *testing.T) {
	store := newTestFirmwareImageStore(t)

	img, err := store.CreateFirmwareImage(types.FirmwareImage{Model: "m1", Version: "1", SHA256: "s", FilePath: "p"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := store.DeleteFirmwareImage(img.ID); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := store.GetFirmwareImageByID(img.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestFirmwareDownloadTokenSingleUse(t *testing.T) {
	store := newTestFirmwareImageStore(t)
	img, err := store.CreateFirmwareImage(types.FirmwareImage{Model: "m1", Version: "1", SHA256: "s", FilePath: "p"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expires := time.Now().Add(time.Minute)
	tok, err := store.CreateFirmwareDownloadToken("tok-0123456789abcdef0123456789abcdef", img.ID, 1, expires)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got, err := store.GetFirmwareDownloadToken("tok-0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.FirmwareImageID != img.ID || got.DeviceID != 1 {
		t.Errorf("unexpected token: %+v", got)
	}
	if got.ID != tok.ID {
		t.Errorf("expected same id, got %d vs %d", got.ID, tok.ID)
	}

	if err := store.DeleteFirmwareDownloadToken("tok-0123456789abcdef0123456789abcdef"); err != nil {
		t.Fatalf("first delete should succeed: %v", err)
	}
	if _, err := store.GetFirmwareDownloadToken("tok-0123456789abcdef0123456789abcdef"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the token must be gone after deletion, got %v", err)
	}
	if err := store.DeleteFirmwareDownloadToken("tok-0123456789abcdef0123456789abcdef"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete should fail with ErrNotFound, got %v", err)
	}
}

func TestFirmwareDownloadTokenRejectsWeakToken(t *testing.T) {
	store := newTestFirmwareImageStore(t)
	img, err := store.CreateFirmwareImage(types.FirmwareImage{Model: "m1", Version: "1", SHA256: "s", FilePath: "p"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := store.CreateFirmwareDownloadToken("tok", img.ID, 1, time.Now().Add(time.Minute)); err == nil {
		t.Fatal("expected a short token to be rejected")
	}
	// 32 chars is the floor; a full util.GenerateToken(32) (43 chars) passes.
	if _, err := store.CreateFirmwareDownloadToken("0123456789abcdef0123456789abcdef", img.ID, 1, time.Now().Add(time.Minute)); err != nil {
		t.Fatalf("expected a 32-char token to be accepted, got %v", err)
	}
}

func TestFirmwareDownloadTokenExpirySweep(t *testing.T) {
	store := newTestFirmwareImageStore(t)
	img, err := store.CreateFirmwareImage(types.FirmwareImage{Model: "m1", Version: "1", SHA256: "s", FilePath: "p"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// one expired, one still valid
	if _, err := store.CreateFirmwareDownloadToken("expired-0123456789abcdef0123456789", img.ID, 1, time.Now().Add(-time.Minute)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := store.CreateFirmwareDownloadToken("valid-0123456789abcdef0123456789ab", img.ID, 1, time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	n, err := store.DeleteExpiredFirmwareDownloadTokens(time.Now())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1 expired token purged, got %d", n)
	}
	if _, err := store.GetFirmwareDownloadToken("expired-0123456789abcdef0123456789"); !errors.Is(err, ErrNotFound) {
		t.Errorf("expired token must be gone, got %v", err)
	}
	if _, err := store.GetFirmwareDownloadToken("valid-0123456789abcdef0123456789ab"); err != nil {
		t.Errorf("valid token must remain, got %v", err)
	}
}
