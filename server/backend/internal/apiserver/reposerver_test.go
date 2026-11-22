package apiserver

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestRepoHandlerServesFilesAndDirectoryListings(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "setup.sh"), []byte("#!/bin/sh\necho setup\n"), 0o644); err != nil {
		t.Fatalf("writing setup.sh: %v", err)
	}

	h := repoHandler(dir)

	// A real file is served with its contents.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/setup.sh", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("setup.sh: expected 200, got %d", rec.Code)
	}
	if got := rec.Body.String(); got != "#!/bin/sh\necho setup\n" {
		t.Errorf("setup.sh body = %q", got)
	}

	// A missing file is a 404, not a redirect or a listing of the parent.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/nope.apk", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing file: expected 404, got %d", rec.Code)
	}

	// The directory root renders a listing (no index.html) - an apk repo is
	// meant to be browsable, and packages.adb etc. are fetched by path.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("directory listing: expected 200, got %d", rec.Code)
	}
}

func TestRepoHandlerBlocksPathTraversal(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatalf("writing outside file: %v", err)
	}

	h := repoHandler(dir)

	// http.FileServer(http.Dir) rejects ../ escapes with a 404/400 rather
	// than serving a file outside the repo root.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/../secret.txt", nil))
	if rec.Code == http.StatusOK {
		t.Fatalf("path traversal must not serve a file outside the repo root")
	}
	if body := rec.Body.String(); body == "secret" {
		t.Errorf("path traversal leaked the outside file's contents")
	}
}
