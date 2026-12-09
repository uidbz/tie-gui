package offline

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/uidbz/tie/client"
	"github.com/uidbz/tie/tiedb"
)

// Sync copies pinned subtrees from a remote tie collection into a local
// Store: triples are re-written into the local .tie, blobs (originals and
// cached thumbnails) are downloaded into the blob store. Every step is
// content-addressed and idempotent, so re-running a pin is the update path.
type Sync struct {
	Remote *client.TieClient
	Host   client.FileHost
	Store  *Store

	http *http.Client
}

// NewSync binds a remote client + filehost to an offline store.
func NewSync(remote *client.TieClient, host client.FileHost, store *Store) *Sync {
	return &Sync{Remote: remote, Host: host, Store: store, http: client.HTTPClientFor(host)}
}

// ProgressEvent reports one completed unit of a sync. Total is the number of
// blobs to fetch when known, -1 while the walk is still discovering work.
type ProgressEvent struct {
	Label string // filename or short id of the completed item
	Blob  bool   // a blob was downloaded (vs. a subject mirrored)
	Bytes int64  // size of the downloaded blob
	Done  int64  // completed blobs so far
	Total int64  // total blobs, -1 while unknown
}

// ProgressFunc is called from the sync goroutine, never the UI goroutine.
type ProgressFunc func(ProgressEvent)

// PinSubject pins a single subject (image, file, or archive blob): its
// triples, its blob, and its cached thumbnail blob.
func (s *Sync) PinSubject(ctx context.Context, uid, kind, label string, prog ProgressFunc) error {
	s.writebackIfPending(ctx)
	if err := s.Store.setPin(uid, kind, label); err != nil {
		return err
	}
	s.mirrorTagRegistry(ctx)
	err := s.mirrorSubject(ctx, uid, label, map[string]bool{}, &syncCounter{prog: prog})
	s.Store.setSyncState(uid, err)
	s.snapshotAfter(uid, err)
	return err
}

// PinDir pins a virtual-FS directory recursively: every descendant directory,
// file and archive, with their blobs.
func (s *Sync) PinDir(ctx context.Context, uid, kind, label string, prog ProgressFunc) error {
	s.writebackIfPending(ctx)
	if err := s.Store.setPin(uid, kind, label); err != nil {
		return err
	}
	s.mirrorTagRegistry(ctx)
	visited := map[string]bool{}
	err := s.walkDir(ctx, uid, label, visited, &syncCounter{prog: prog})
	s.Store.setSyncState(uid, err)
	s.snapshotAfter(uid, err)
	return err
}

// PinAlbum pins an audio album: a directory album recursively, an archive
// blob as a single subject.
func (s *Sync) PinAlbum(ctx context.Context, uid string, isDir bool, label string, prog ProgressFunc) error {
	if isDir {
		return s.PinDir(ctx, uid, KindAlbum, label, prog)
	}
	return s.PinSubject(ctx, uid, KindAlbum, label, prog)
}

// PinPlaylist pins a playlist: the playlist row, every entry track (row +
// blob) and each entry's parent album rows (so offline grouping and cover
// art resolve) — but not whole albums: an album a playlist draws from stays
// otherwise on the server. Cue-segment entries mirror the underlying image
// blob; the cue sheet itself is not pulled (offline cue segments then play
// like any other pin of that image).
func (s *Sync) PinPlaylist(ctx context.Context, uid, label string, prog ProgressFunc) error {
	s.writebackIfPending(ctx)
	if err := s.Store.setPin(uid, KindPlaylist, label); err != nil {
		return err
	}
	s.mirrorTagRegistry(ctx)
	err := s.mirrorSubject(ctx, uid, label, map[string]bool{}, &syncCounter{prog: prog})
	s.Store.setSyncState(uid, err)
	s.snapshotAfter(uid, err)
	return err
}

// syncCounter accumulates blob counts across a sync run.
type syncCounter struct {
	prog  ProgressFunc
	done  int64
	total int64 // -1 = unknown until the walk phase finishes
}

func (c *syncCounter) event(ev ProgressEvent) {
	if c.prog == nil {
		return
	}
	c.done++
	ev.Done = c.done
	ev.Total = c.total
	c.prog(ev)
}

// walkDir mirrors one directory and recurses. The directory's own row is
// mirrored first so the path tree resolves offline.
func (s *Sync) walkDir(ctx context.Context, uid, label string, visited map[string]bool, cnt *syncCounter) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if visited[string(uid)] {
		return nil // cycle guard
	}
	// Mirror the directory's own row first (this marks it visited, so the
	// guard above also covers recursion), then read its listing.
	if err := s.mirrorSubject(ctx, string(uid), label, visited, cnt); err != nil {
		return err
	}
	dir, err := client.ReadTieDirContext(ctx, s.Remote, client.DirUID(uid))
	if err != nil {
		return fmt.Errorf("listing %s: %w", Truncate(uid), err)
	}
	for _, sub := range dir.SubDirs {
		subLabel := lastPath(sub.Paths)
		if subLabel == "" {
			subLabel = string(sub.Uid)
		}
		if err := s.walkDir(ctx, string(sub.Uid), subLabel, visited, cnt); err != nil {
			return err
		}
	}
	for _, f := range dir.Files {
		if err := s.mirrorSubject(ctx, f.Uid, f.Filename, visited, cnt); err != nil {
			return err
		}
	}
	for _, a := range dir.Archives {
		if err := s.mirrorSubject(ctx, a.Hash, a.Filename, visited, cnt); err != nil {
			return err
		}
	}
	return nil
}

// mirrorSubject copies one subject's triples into the local store and
// downloads its blob (when it has one) and its cached thumbnail blobs.
// A playlist row additionally pulls its entry tracks (and their parent
// album rows, rows only): visited guards the recursion.
func (s *Sync) mirrorSubject(ctx context.Context, key, label string, visited map[string]bool, cnt *syncCounter) error {
	if visited[key] {
		return nil
	}
	visited[key] = true
	row, err := s.Remote.GetContext(ctx, key)
	if err != nil {
		return fmt.Errorf("mirror %s: %w", Truncate(key), err)
	}
	if err := s.copyRow(key, row); err != nil {
		return fmt.Errorf("mirror %s: %w", Truncate(key), err)
	}

	if !isDirRow(row) && hasBlob(row) {
		if err := s.ensureBlob(ctx, key, label, cnt); err != nil {
			return err
		}
	}
	for _, thumb := range row.Attributes["thumbnail"] {
		if err := s.ensureBlob(ctx, thumb, label+" (thumbnail)", cnt); err != nil {
			return err
		}
	}
	if client.IsPlaylistRow(row) {
		for _, entry := range client.PlaylistTracks(row) {
			h := TrackKeyFromEntry(entry)
			if h == "" || visited[h] {
				continue
			}
			if err := s.mirrorSubject(ctx, h, label, visited, cnt); err != nil {
				return err
			}
			// The entry's album rows ride along (grouping + cover art
			// offline) without pulling the album's other members.
			track, err := s.Remote.GetContext(ctx, h)
			if err != nil {
				continue // best-effort: the track itself already mirrored
			}
			for _, parent := range track.Attributes["parent"] {
				if parent == "" || visited[parent] {
					continue
				}
				if err := s.mirrorSubject(ctx, parent, lastPath(track.Attributes["path"]), visited, cnt); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// mirrorTagRegistry copies the remote ("tags","all"/"favorite") registry into
// the store so the apps' tag sidebars keep their full tag list, favorites
// and search while working offline. Best-effort: a failure just leaves the
// registry as a previous sync left it.
func (s *Sync) mirrorTagRegistry(ctx context.Context) {
	row, err := s.Remote.GetContext(ctx, "tags")
	if err != nil {
		return
	}
	s.copyRow("tags", row)
}

// copyRow rewrites the local row to hold exactly the remote row's triples,
// leaving the local offline-* manifest relations untouched.
func (s *Sync) copyRow(key string, remote client.Row) error {
	local, err := s.Store.Client.Get(key)
	if err != nil && !errors.Is(err, client.ErrNotFound) {
		return err
	}
	batch := s.Store.Client.NewBatch()
	for rel, values := range remote.Attributes {
		if isOfflineRelation(rel) {
			continue
		}
		setRelationOps(batch, local, key, rel, values...)
	}
	_, err = s.Store.Client.Batch(batch)
	return err
}

// ensureBlob downloads one blob unless it is already stored.
func (s *Sync) ensureBlob(ctx context.Context, hash, label string, cnt *syncCounter) error {
	if s.Store.Blobs.Exists(hash) {
		return nil
	}
	if err := s.Store.Blobs.Download(ctx, s.http, s.Host, hash); err != nil {
		return fmt.Errorf("download %s: %w", Truncate(hash), err)
	}
	size, _ := s.Store.Blobs.Size(hash)
	cnt.event(ProgressEvent{Label: label, Blob: true, Bytes: size})
	return nil
}

// Estimate counts what pinning a directory would pull: file/archive count and
// total bytes. Directories themselves cost negligible space and are not
// counted.
type Estimate struct {
	Files int
	Bytes int64
}

// EstimateDir walks the remote subtree and totals its blobs.
func (s *Sync) EstimateDir(ctx context.Context, uid string) (Estimate, error) {
	var est Estimate
	visited := map[string]bool{}
	var walk func(string) error
	walk = func(id string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if visited[id] {
			return nil
		}
		visited[id] = true
		dir, err := client.ReadTieDirContext(ctx, s.Remote, client.DirUID(id))
		if err != nil {
			return err
		}
		for _, sub := range dir.SubDirs {
			if err := walk(string(sub.Uid)); err != nil {
				return err
			}
		}
		for _, f := range dir.Files {
			est.Files++
			est.Bytes += int64(f.Size)
		}
		for _, a := range dir.Archives {
			est.Files++
			est.Bytes += int64(a.Size)
		}
		return nil
	}
	if err := walk(uid); err != nil {
		return Estimate{}, err
	}
	return est, nil
}

// EstimatePlaylist totals a playlist's entry blobs (deduped): the download
// a PinPlaylist would pull.
func (s *Sync) EstimatePlaylist(ctx context.Context, uid string) (Estimate, error) {
	var est Estimate
	row, err := s.Remote.GetContext(ctx, uid)
	if err != nil {
		return est, err
	}
	seen := map[string]bool{}
	for _, entry := range client.PlaylistTracks(row) {
		h := TrackKeyFromEntry(entry)
		if h == "" || seen[h] {
			continue
		}
		seen[h] = true
		tr, err := s.Remote.GetContext(ctx, h)
		if err != nil {
			continue // vanished entry: pin will report it anyway
		}
		est.Files++
		if sz := client.RowFirst(tr, "filesize"); sz != "" {
			n, _ := strconv.ParseInt(sz, 10, 64)
			est.Bytes += n
		}
	}
	return est, nil
}

// Unpin removes a pin and prunes everything no remaining pin needs: mirrored
// subjects outside the remaining pins' closures, and blobs no remaining local
// triple references.
func (s *Sync) Unpin(ctx context.Context, uid string) error {
	pin, ok, err := s.Store.PinFor(uid)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	if err := s.Store.clearPin(uid); err != nil {
		return err
	}

	// Subjects still needed by the remaining pins.
	keep, err := s.closureOfAllPins(ctx)
	if err != nil {
		return err
	}

	// Collect the removed pin's subtree (from the local store).
	dead := map[string]bool{}
	if pin.Kind == KindDir || pin.Kind == KindAlbum || pin.Kind == KindPlaylist {
		if err := s.localClosure(ctx, uid, dead); err != nil {
			// Not a directory (e.g. an archive album): a single-subject pin.
			dead[uid] = true
		}
	} else {
		dead[uid] = true
	}

	batch := s.Store.Client.NewBatch()
	for key := range dead {
		if keep[key] {
			continue
		}
		row, err := s.Store.Client.Get(key)
		if err != nil {
			continue // already gone
		}
		for rel, values := range row.Attributes {
			if isOfflineRelation(rel) {
				continue
			}
			for _, v := range values {
				batch.Delete(key, rel, v)
			}
		}
	}
	if len(batch.Ops) > 0 {
		if _, err := s.Store.Client.Batch(batch); err != nil {
			return err
		}
	}

	return s.pruneBlobs(ctx)
}

// closureOfAllPins returns every subject the current pin set still needs.
func (s *Sync) closureOfAllPins(ctx context.Context) (map[string]bool, error) {
	pins, err := s.Store.Pins()
	if err != nil {
		return nil, err
	}
	keep := map[string]bool{}
	for _, p := range pins {
		keep[p.UID] = true
		if p.Kind == KindDir || p.Kind == KindAlbum || p.Kind == KindPlaylist {
			if err := s.localClosure(ctx, p.UID, keep); err != nil {
				continue // archive albums: the pin itself is the closure
			}
		}
	}
	return keep, nil
}

// localClosure walks the LOCAL tree under uid, adding every key found. A
// playlist subject contributes its entry tracks and their parent rows
// instead of a directory subtree (matching what PinPlaylist mirrors).
func (s *Sync) localClosure(ctx context.Context, uid string, into map[string]bool) error {
	visited := map[string]bool{}
	var walk func(string) error
	walk = func(id string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if visited[id] {
			return nil
		}
		visited[id] = true
		if row, err := s.Store.Client.Get(id); err == nil && client.IsPlaylistRow(row) {
			for _, entry := range client.PlaylistTracks(row) {
				h := TrackKeyFromEntry(entry)
				if h == "" || into[h] {
					continue
				}
				into[h] = true
				if track, err := s.Store.Client.Get(h); err == nil {
					for _, parent := range track.Attributes["parent"] {
						into[parent] = true
					}
				}
			}
		}
		dir, err := client.ReadTieDirContext(ctx, s.Store.Client, client.DirUID(id))
		if errors.Is(err, client.ErrNotFound) {
			return nil // subject exists but is not a (readable) directory
		}
		if err != nil {
			return err
		}
		for _, sub := range dir.SubDirs {
			into[string(sub.Uid)] = true
			if err := walk(string(sub.Uid)); err != nil {
				return err
			}
		}
		for _, f := range dir.Files {
			into[f.Uid] = true
		}
		for _, a := range dir.Archives {
			into[a.Hash] = true
		}
		return nil
	}
	into[uid] = true
	return walk(uid)
}

// collectRefs streams one collection's triples and records every blob hash
// they reference: file/archive subjects (rows with filesize or media-type),
// thumbnail and offline-member values, and playlist entry tracks (cue
// fragments stripped). Shared by the unpin prune and the directory-wide GC.
func collectRefs(tc *client.TieClient) (map[string]bool, error) {
	refed := map[string]bool{}
	err := tc.DumpStream(func(t tiedb.StringTriple) error {
		switch t.Value1 {
		case "thumbnail", RelMember, "version-of":
			refed[t.Value2] = true
		case "filesize", "media-type":
			refed[t.Key] = true
		case client.RelPlaylistTrack:
			if h := TrackKeyFromEntry(t.Value2); h != "" {
				refed[h] = true
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return refed, nil
}

// pruneBlobs deletes stored blobs that no local triple references anymore.
// The local collection is small by construction, so one Dump pass over it is
// cheap and exact.
func (s *Sync) pruneBlobs(_ context.Context) error {
	refed, err := collectRefs(s.Store.Client)
	if err != nil {
		return fmt.Errorf("offline prune scan: %w", err)
	}
	return removeUnreferencedBlobs(s.Store.Blobs, refed)
}

// removeUnreferencedBlobs deletes blob-store files whose hash is not in
// refed. play/ links and partial downloads are left alone (they key off
// blobs that still exist or are cleaned by the unpin prune).
func removeUnreferencedBlobs(blobs *BlobStore, refed map[string]bool) error {
	return filepath.WalkDir(blobs.Dir(), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		name := filepath.Base(path)
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "tie-dl-") {
			return nil
		}
		hash := name
		if i := strings.Index(hash, "."); i > 0 {
			hash = hash[:i] // play/ links carry an extension
		}
		if blobs.Exists(hash) && path == blobs.Path(hash) && !refed[hash] {
			os.Remove(path)
		}
		return nil
	})
}

// TrackKeyFromEntry strips the cue-segment fragment from a playlist entry
// key ("hash#cue=1000-3000" → "hash"): the blob behind every entry is the
// bare content hash.
func TrackKeyFromEntry(entry string) string {
	if i := strings.Index(entry, "#"); i >= 0 {
		return entry[:i]
	}
	return entry
}

func isDirRow(row client.Row) bool {
	for _, t := range row.Attributes["tie-type"] {
		if t == "directory" {
			return true
		}
	}
	return false
}

func hasBlob(row client.Row) bool {
	_, ok := row.Attributes["filesize"]
	if ok {
		return true
	}
	_, ok = row.Attributes["media-type"]
	return ok
}

func lastPath(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	return filepath.Base(paths[0])
}
