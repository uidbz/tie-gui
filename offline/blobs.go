package offline

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/uidbz/tie/client"
	"github.com/uidbz/tie/io/getlib"
	"github.com/uidbz/tie/metadata"
)

// BlobStore is a content-addressed directory of tie blobs:
// <dir>/<xx>/<yy>/<zz>/<hash>, the same sharding the gallery thumbnail cache
// uses. Files are written atomically and verified against their HighwayHash
// before they appear, so a half-downloaded blob can never masquerade as a
// complete one.
type BlobStore struct {
	dir string
}

// OpenBlobs prepares (creating if needed) the blob directory.
func OpenBlobs(dir string) (*BlobStore, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("offline blob dir: %w", err)
	}
	return &BlobStore{dir: dir}, nil
}

// Dir is the store root.
func (b *BlobStore) Dir() string { return b.dir }

func (b *BlobStore) shard(hash string) string {
	if len(hash) < 6 {
		return b.dir
	}
	return filepath.Join(b.dir, hash[0:2], hash[2:4], hash[4:6])
}

// Path is where the blob for hash lives (whether or not it is present).
func (b *BlobStore) Path(hash string) string {
	return filepath.Join(b.shard(hash), hash)
}

// Exists reports whether the blob is stored.
func (b *BlobStore) Exists(hash string) bool {
	fi, err := os.Stat(b.Path(hash))
	return err == nil && fi.Mode().IsRegular()
}

// Open opens the stored blob. It returns os.ErrNotExist when absent.
func (b *BlobStore) Open(hash string) (*os.File, error) {
	return os.Open(b.Path(hash))
}

// ReadAll returns the stored blob's bytes, or os.ErrNotExist.
func (b *BlobStore) ReadAll(hash string) ([]byte, error) {
	return os.ReadFile(b.Path(hash))
}

// Size returns the stored blob's size in bytes, or os.ErrNotExist.
func (b *BlobStore) Size(hash string) (int64, error) {
	fi, err := os.Stat(b.Path(hash))
	if err != nil {
		return 0, err
	}
	return fi.Size(), nil
}

// Put stores r under hash, verifying the content hashes to it before the
// file appears. Streaming readers are fully hashed first (the payload is
// staged in a temp file), then renamed into place, so concurrent readers see
// either nothing or the complete blob.
func (b *BlobStore) Put(hash string, r io.Reader) error {
	if b.Exists(hash) {
		return nil
	}
	if err := os.MkdirAll(b.shard(hash), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(b.shard(hash), ".put-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op once the rename succeeded
	if _, err := io.Copy(tmp, r); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	data, err := os.ReadFile(tmp.Name())
	if err != nil {
		return err
	}
	got, err := metadata.HashReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if got != hash {
		return fmt.Errorf("blob mismatch: content hashes to %s, not %s", got, hash)
	}
	return os.Rename(tmp.Name(), b.Path(hash))
}

// PutBytes stores an in-memory blob under hash, verifying the hash.
func (b *BlobStore) PutBytes(hash string, data []byte) error {
	got, err := metadata.HashReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if got != hash {
		return fmt.Errorf("blob mismatch: content hashes to %s, not %s", got, hash)
	}
	return b.writeAtomic(hash, bytes.NewReader(data))
}

func (b *BlobStore) writeAtomic(hash string, r io.Reader) error {
	if err := os.MkdirAll(b.shard(hash), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(b.shard(hash), ".put-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, r); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), b.Path(hash))
}

// Delete removes a stored blob. Absent blobs are not an error.
func (b *BlobStore) Delete(hash string) error {
	err := os.Remove(b.Path(hash))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// Download fetches hash from the filehost into the store (skipping blobs that
// are already present). getlib verifies the content hash and stages the file
// atomically.
func (b *BlobStore) Download(ctx context.Context, http *http.Client, host client.FileHost, hash string) error {
	if b.Exists(hash) {
		return nil
	}
	if err := os.MkdirAll(b.shard(hash), 0o700); err != nil {
		return err
	}
	return getlib.DownloadFileContext(ctx, http, host.URL, hash, b.Path(hash), nil)
}

// PlaybackPath returns a path with the given extension (e.g. ".flac") that
// pwplay's OpenAudioFile can open: a symlink in the store's play/ directory
// pointing at the content-addressed blob. The extension exists only on the
// link — the blob itself stays extension-free.
func (b *BlobStore) PlaybackPath(hash, ext string) (string, error) {
	ext = strings.TrimPrefix(ext, ".")
	name := hash
	if ext != "" {
		name += "." + ext
	}
	return b.PlaybackLink(hash, name)
}

// PlaybackLink creates (or reuses) a play/ link named name pointing at hash.
// Callers encode per-play variants in the name — e.g. a cue segment as
// <hash>@cue-<start>-<end>.<ext> — as long as the media extension stays last:
// pwplay's OpenAudioFile sniffs local paths by extension.
func (b *BlobStore) PlaybackLink(hash, name string) (string, error) {
	if !b.Exists(hash) {
		return "", fmt.Errorf("%w: %s", os.ErrNotExist, hash)
	}
	play := filepath.Join(b.dir, "play")
	if err := os.MkdirAll(play, 0o700); err != nil {
		return "", err
	}
	link := filepath.Join(play, name)
	blob, err := filepath.Rel(play, b.Path(hash))
	if err != nil {
		blob = b.Path(hash)
	}
	if target, lerr := os.Readlink(link); lerr == nil {
		if target == blob {
			return link, nil
		}
		os.Remove(link)
	} else if !os.IsNotExist(lerr) {
		return "", lerr
	}
	if err := os.Symlink(blob, link); err != nil {
		return "", err
	}
	return link, nil
}

// TotalSize sums the bytes of all stored blobs.
func (b *BlobStore) TotalSize() (int64, error) {
	var total int64
	err := filepath.WalkDir(b.dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() && !strings.HasPrefix(d.Name(), ".") {
			if fi, ierr := d.Info(); ierr == nil {
				total += fi.Size()
			}
		}
		return nil
	})
	return total, err
}
