package util

import "testing"

func TestArgon2HashAndCompare(t *testing.T) {
	hash, err := Argon2HashSecret("s3cr3t")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if hash == "" {
		t.Fatalf("expected non-empty hash")
	}

	ok, err := Argon2CompareSecret("s3cr3t", hash)
	if err != nil {
		t.Fatalf("unexpected error comparing: %v", err)
	}
	if !ok {
		t.Fatalf("expected secret to match its own hash")
	}
}

func TestArgon2CompareRejectsWrongSecret(t *testing.T) {
	hash, err := Argon2HashSecret("s3cr3t")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	ok, err := Argon2CompareSecret("wrong", hash)
	if err != nil {
		t.Fatalf("unexpected error comparing: %v", err)
	}
	if ok {
		t.Fatalf("expected mismatched secret to fail comparison")
	}
}

func TestArgon2CompareRejectsMalformedHash(t *testing.T) {
	if _, err := Argon2CompareSecret("s3cr3t", "not-a-hash"); err == nil {
		t.Fatalf("expected error for malformed hash")
	}
}

func TestArgon2HashProducesUniqueSalts(t *testing.T) {
	h1, err := Argon2HashSecret("s3cr3t")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	h2, err := Argon2HashSecret("s3cr3t")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if h1 == h2 {
		t.Fatalf("expected two hashes of the same secret to differ (unique salts)")
	}
}

func TestShortHashMACIsShortStableAndCaseInsensitive(t *testing.T) {
	h1 := ShortHashMAC("AA:BB:CC:DD:EE:FF")
	h2 := ShortHashMAC("aa:bb:cc:dd:ee:ff")
	if h1 != h2 {
		t.Errorf("hashing must be case-insensitive, got %q vs %q", h1, h2)
	}
	if len(h1) != 12 {
		t.Errorf("expected a 12-char hex hash, got %q (%d)", h1, len(h1))
	}
	if ShortHashMAC("00:00:00:00:00:00") == h1 {
		t.Errorf("different MACs must not collide trivially")
	}
}
