package offline

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// GarbageCollect reclaims space in an offline root that per-pin pruning
// cannot reach:
//
//   * blob files no store in the directory references anymore (blobs are
//     shared across the directory's collections, and a store whose pins were
//     all removed — or whose collection vanished from the tie config — would
//     otherwise keep its blobs forever);
//   * <collection>.tie stores (and their writeback snapshots) for
//     collections that no longer exist in the tie config.
//
// The run opens every still-valid store to collect its blob references, so
// it must not race another process: if any store cannot be opened (locked),
// the whole GC aborts rather than risk deleting blobs the unseen store
// needs. Stores currently open *in this process* are joined via the
// refcounting registry; their orphan files are skipped, never deleted under
// an open handle.

// GarbageCollect runs the cleanup for the store root dir, keeping the named
// collections. It returns the number of blob files removed.
func GarbageCollect(dir string, collections []string) (int, error) {
	if dir == "" {
		return 0, fmt.Errorf("offline gc: no directory")
	}
	if _, err := os.Stat(dir); err != nil {
		return 0, nil // nothing was ever downloaded here
	}
	valid := setOf(collections)

	refs := map[string]bool{}
	var opened []string
	defer func() {
		for _, name := range opened {
			releaseStore(dir, name)
		}
	}()
	for _, name := range collections {
		if _, err := os.Stat(filepath.Join(dir, name+".tie")); err != nil {
			continue // never downloaded: no store, no blobs to keep
		}
		st, err := acquireStore(dir, name)
		if err != nil {
			return 0, fmt.Errorf("offline gc: store %s busy or broken: %w", name, err)
		}
		opened = append(opened, name)
		r, err := collectRefs(st.Client)
		if err != nil {
			return 0, fmt.Errorf("offline gc: scan %s: %w", name, err)
		}
		for h := range r {
			refs[h] = true
		}
	}

	removed := 0
	blobs := filepath.Join(dir, "blobs")
	bs, err := OpenBlobs(blobs)
	if err != nil {
		return 0, err
	}
	if err := removeUnreferencedBlobsCounting(bs, refs, &removed); err != nil {
		return 0, err
	}

	// Orphan stores: .tie files whose collection is not in the config.
	entries, err := os.ReadDir(dir)
	if err != nil {
		return removed, err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".tie") {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".tie")
		if valid[name] || storeOpen(dir, name) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		if err := os.Remove(path); err != nil {
			continue
		}
		os.Remove(strings.TrimSuffix(path, ".tie") + ".writeback.json")
		fmt.Printf("offline gc: removed store for stale collection %q\n", name)
	}
	return removed, nil
}

// removeUnreferencedBlobsCounting is removeUnreferencedBlobs with a counter.
func removeUnreferencedBlobsCounting(blobs *BlobStore, refed map[string]bool, removed *int) error {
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
			hash = hash[:i]
		}
		if blobs.Exists(hash) && path == blobs.Path(hash) && !refed[hash] {
			if err := os.Remove(path); err == nil {
				*removed++
			}
		}
		return nil
	})
}
