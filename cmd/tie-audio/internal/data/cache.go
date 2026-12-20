package data

import (
	"context"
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
// It backs the player's CachePath hook: a hit returns the blob's playback link
// and marks it recently used, so a cached track plays at once with no network;
// a miss downloads the blob into the cache first, so every blob is fetched
// exactly once. An empty path (unknown format, no hash) or a fetch error makes
// the player fall back to its own temp-file download, so a cache problem
// degrades to the plain behaviour instead of failing playback.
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
// CachePath hook. It returns "" with no error when the URL carries no blob hash
// or the format is unknown, so the player downloads and decodes by content
// type instead.
func (c *playbackCache) path(rawURL string) (string, error) {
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
	if err := c.blobs.Download(context.Background(), c.http, c.host, hash); err != nil {
		return "", err
	}
	c.evict()
	return c.blobs.PlaybackPath(hash, ext)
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

// newSessionPlaybackCache builds the on-device playback cache hook for a
// session: the blob cache under the app state dir, fetching from the session's
// filehost and resolving formats through the session's media-type lookup. It
// returns nil when no filehost is configured or the cache directory cannot be
// opened, in which case the local backend downloads every play as before.
func newSessionPlaybackCache(s *Session) func(url string) (string, error) {
	host := s.Host()
	if host.URL == "" {
		return nil
	}
	cache, err := newPlaybackCache(
		filepath.Join(config.StateDir(), "blobs"),
		0,
		host,
		client.HTTPClientFor(host),
		s.dbMediaType,
	)
	if err != nil {
		return nil
	}
	return cache.path
}