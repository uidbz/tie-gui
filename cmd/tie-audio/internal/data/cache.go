package data

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/uidbz/tie/client"
	"github.com/uidbz/tie/metadata"

	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/config"
	"github.com/uidbz/tie-gui/offline"
)

// defaultCacheCap is the on-device playback cache's size cap in bytes: once the
// cache grows past it, the least-recently-used blobs are evicted.
const defaultCacheCap = 3 << 30 // 3 GiB

// playbackCache is a persistent, size-capped on-device cache of stream blobs
// for online local playback. It reuses the offline BlobStore — content-
// addressed, atomically written, hash-verified — in a dedicated directory, and
// evicts least-recently-used blobs once the cache passes its cap.
//
// It backs the player's cache hooks: path() resolves a URL to a cached blob's
// playback link (a hit plays at once; a pre-fetch miss downloads it in full),
// and stream() tee's a live HTTP body into the cache so a track that is not
// cached yet still plays as soon as its first seconds arrive. An empty path or
// a cache failure makes the player fall back to its own temp-file download, so
// a cache problem degrades to the plain behaviour instead of failing playback.
type playbackCache struct {
	blobs     *offline.BlobStore
	host      client.FileHost
	http      *http.Client
	capBytes  int64
	mediaType func(hash string) string
}

// newPlaybackCache opens (creating if needed) the blob cache under dir.
// capBytes <= 0 uses defaultCacheCap. mediaType resolves a blob hash to its
// media type so the playback link carries the right extension; host and http
// fetch the blob on a cache miss.
func newPlaybackCache(dir string, capBytes int64, host client.FileHost, http *http.Client, mediaType func(hash string) string) (*playbackCache, error) {
	blobs, err := offline.OpenBlobs(dir)
	if err != nil {
		return nil, err
	}
	if capBytes <= 0 {
		capBytes = defaultCacheCap
	}
	return &playbackCache{blobs: blobs, host: host, http: http, capBytes: capBytes, mediaType: mediaType}, nil
}

// path resolves a stream URL to a local playback path, for the player's
// CachePath hook. prime says why: a pre-fetch (prime=true) downloads a miss
// into the cache in full and returns its path, so the track is ready before it
// is needed; an on-demand open (prime=false) returns "" on a miss and lets the
// player stream the URL through stream() instead of blocking on the download.
// It returns "" with no error when the URL carries no blob hash or the format
// is unknown, so the player downloads and decodes by content type instead.
func (c *playbackCache) path(rawURL string, prime bool) (string, error) {
	hash := cacheHashFromURL(rawURL)
	if hash == "" {
		return "", nil
	}
	ext := offline.MediaTypeExt(c.mediaType(hash))
	if ext == "" {
		return "", nil
	}
	if c.blobs.Exists(hash) {
		c.touch(hash)
		return c.blobs.PlaybackPath(hash, ext)
	}
	if !prime {
		// On-demand miss: the player streams the URL (and tee's it into the
		// cache via stream). Do not block on a full download here.
		return "", nil
	}
	if err := c.blobs.Download(context.Background(), c.http, c.host, hash); err != nil {
		return "", err
	}
	c.evict()
	return c.blobs.PlaybackPath(hash, ext)
}

// stream tee's an HTTP response body into the cache, for the player's
// CacheStream hook on an on-demand miss. The returned reader passes the body
// through to the decoder — so playback starts as bytes arrive — while writing
// the same bytes to a staging file. When the body reaches EOF the stage is
// hash-verified and renamed into the store; when the reader is closed early
// (the track was skipped) the partial stage is discarded. A URL whose hash or
// format is unknown is passed through uncached.
func (c *playbackCache) stream(rawURL string, body io.Reader, contentType string) (io.ReadCloser, error) {
	hash := cacheHashFromURL(rawURL)
	ext := offline.MediaTypeExt(c.mediaType(hash))
	if hash == "" || ext == "" {
		if rc, ok := body.(io.ReadCloser); ok {
			return rc, nil
		}
		return io.NopCloser(body), nil
	}
	shardDir := filepath.Dir(c.blobs.Path(hash))
	if err := os.MkdirAll(shardDir, 0o700); err != nil {
		return nil, err
	}
	staging, err := os.CreateTemp(shardDir, ".stream-*")
	if err != nil {
		return nil, err
	}
	return &cacheTee{
		r:        body,
		w:        staging,
		hash:     hash,
		blobPath: c.blobs.Path(hash),
	}, nil
}

// cacheTee is an io.ReadCloser that copies everything it reads to a staging
// file, finalising the cached blob when the source reaches EOF and discarding
// the partial stage when it is closed first.
type cacheTee struct {
	r         io.Reader
	w         *os.File
	hash      string
	blobPath  string
	finalised bool
}

func (t *cacheTee) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if n > 0 {
		// Write the bytes we read even if this call also returned io.EOF —
		// a reader may deliver the final chunk and EOF together, and the
		// stage must hold the whole body before it is verified.
		if _, werr := t.w.Write(p[:n]); werr != nil && err == nil {
			err = werr
		}
	}
	if err == io.EOF && !t.finalised {
		t.finalise()
	}
	return n, err
}

// finalise verifies the staged bytes hash to the expected blob and moves them
// into the store. A mismatch or I/O error leaves nothing cached (the player
// still has the bytes it read; the next play re-fetches).
func (t *cacheTee) finalise() {
	t.finalised = true
	t.w.Close()
	name := t.w.Name()
	f, err := os.Open(name)
	if err != nil {
		os.Remove(name)
		return
	}
	got, herr := metadata.HashReader(f)
	f.Close()
	if herr != nil || got != t.hash {
		os.Remove(name)
		return
	}
	if err := os.Rename(name, t.blobPath); err != nil {
		os.Remove(name)
	}
}

// Close discards an unfinished stage and closes the source. It is safe to call
// after finalise (the common case: the decoder reads to EOF, then closes).
func (t *cacheTee) Close() error {
	if !t.finalised {
		t.w.Close()
		os.Remove(t.w.Name())
	}
	if rc, ok := t.r.(io.Closer); ok {
		return rc.Close()
	}
	return nil
}

// touch marks a blob recently used so LRU eviction keeps it: its mtime becomes
// now, and eviction drops the oldest mtimes first.
func (c *playbackCache) touch(hash string) {
	now := time.Now()
	_ = os.Chtimes(c.blobs.Path(hash), now, now)
}

// evict drops the least-recently-used blobs until the cache is back under its
// cap. Blobs are the only regular files in the store — the play/ links are
// symlinks and the staging temps are dotfiles, both skipped by the walk.
func (c *playbackCache) evict() {
	total, err := c.blobs.TotalSize()
	if err != nil || total <= c.capBytes {
		return
	}
	type blob struct {
		hash  string
		mtime time.Time
		size  int64
	}
	var blobs []blob
	filepath.WalkDir(c.blobs.Dir(), func(p string, d os.DirEntry, err error) error {
		if err != nil || d == nil || !d.Type().IsRegular() || strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		if fi, ierr := d.Info(); ierr == nil {
			blobs = append(blobs, blob{hash: d.Name(), mtime: fi.ModTime(), size: fi.Size()})
		}
		return nil
	})
	sort.Slice(blobs, func(i, j int) bool { return blobs[i].mtime.Before(blobs[j].mtime) })
	for _, b := range blobs {
		if total <= c.capBytes {
			break
		}
		if c.blobs.Delete(b.hash) == nil {
			total -= b.size
		}
	}
}

// cacheHashFromURL extracts the blob hash from a stream URL: the last path
// segment, which for a filehost URL is the content hash. Query strings and cue
// fragments are ignored — a cue is a segment of the same blob, and the filehost
// treats a query as a cache-buster.
func cacheHashFromURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	name := path.Base(u.Path)
	if metadata.IsHexHash(name) {
		return name
	}
	return ""
}

// newSessionPlaybackCache builds the on-device playback cache hooks for a
// session: the blob cache under the app state dir, fetching from the session's
// filehost and resolving formats through the session's media-type lookup. It
// returns nil hooks when no filehost is configured or the cache directory
// cannot be opened, in which case the local backend downloads every play and
// streams none as before.
func newSessionPlaybackCache(s *Session) (func(url string, prime bool) (string, error), func(url string, body io.Reader, contentType string) (io.ReadCloser, error)) {
	host := s.Host()
	if host.URL == "" {
		return nil, nil
	}
	cache, err := newPlaybackCache(
		filepath.Join(config.StateDir(), "blobs"),
		0,
		host,
		client.HTTPClientFor(host),
		s.dbMediaType,
	)
	if err != nil {
		return nil, nil
	}
	return cache.path, cache.stream
}