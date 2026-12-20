package tieconfig

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/storage"
)

type mockURIReader struct {
	*bytes.Reader
	uri fyne.URI
}

func (m *mockURIReader) URI() fyne.URI { return m.uri }
func (*mockURIReader) Close() error    { return nil }

// Document-provider URIs (Android content://) are not filesystem paths: the
// picked bytes must be copied into the app's writable config tree so LoadFile
// and the settings connection editor's Apply can use a real local path.
func TestLocalConfigPathMaterializesContentURI(t *testing.T) {
	filesDir := t.TempDir()
	t.Setenv("FILESDIR", filesDir)
	body := []byte("DefaultCollection = \"audio\"\n")

	rc := &mockURIReader{
		Reader: bytes.NewReader(body),
		uri:    storage.NewURI("content://downloads/phone-config.toml"),
	}
	path, err := localConfigPath(rc)
	if err != nil {
		t.Fatalf("localConfigPath(content URI): %v", err)
	}
	wantDir := filepath.Join(filesDir, "tie", "imports")
	if filepath.Dir(path) != wantDir {
		t.Fatalf("materialized path = %q, want under %q", path, wantDir)
	}
	if filepath.Base(path) != "phone-config.toml" {
		t.Fatalf("materialized name = %q, want phone-config.toml", filepath.Base(path))
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading materialized config: %v", err)
	}
	if !bytes.Equal(got, body) {
		t.Fatalf("materialized content = %q, want %q", got, body)
	}
	if info, err := os.Stat(path); err == nil && info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("materialized config mode = %v, want owner-only", info.Mode().Perm())
	}
}

// Desktop file:// picks stay in place: the imported file's own path is used so
// the connection editor keeps editing that file.
func TestLocalConfigPathKeepsFileURI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "existing.toml")
	rc := &mockURIReader{Reader: bytes.NewReader(nil), uri: storage.NewFileURI(path)}
	got, err := localConfigPath(rc)
	if err != nil {
		t.Fatalf("localConfigPath(file URI): %v", err)
	}
	if got != path {
		t.Fatalf("localConfigPath(file URI) = %q, want %q", got, path)
	}
}
