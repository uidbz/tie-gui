package offline

import (
	"errors"
	"sync"
)

// errClosed reports a Store request against a closed Manager.
var errClosed = errors.New("offline store: manager closed")

// Process-wide store registry: tie direct mode holds an exclusive lock on the
// .tie file, so two open Stores for one file in one process (session
// rebuilds, extra managers, several apps under test) would deadlock on it.
// openStore hands out the single Store per (dir, collection) with a reference
// count; releaseStore closes it when the last reference drops.

type storeKey struct{ dir, collection string }

type refStore struct {
	store *Store
	refs  int
}

var (
	registryMu sync.Mutex
	registry   = map[storeKey]*refStore{}
)

// openStore opens (or joins) the store for dir/collection and takes one
// reference.
func acquireStore(dir, collection string) (*Store, error) {
	registryMu.Lock()
	defer registryMu.Unlock()
	k := storeKey{dir, collection}
	if rs, ok := registry[k]; ok {
		rs.refs++
		return rs.store, nil
	}
	s, err := Open(dir, collection)
	if err != nil {
		return nil, err
	}
	registry[k] = &refStore{store: s, refs: 1}
	return s, nil
}

// storeOpen reports whether a store for (dir, collection) is currently open
// in this process (registered). GC uses it to never delete an open store's
// file.
func storeOpen(dir, collection string) bool {
	registryMu.Lock()
	defer registryMu.Unlock()
	_, ok := registry[storeKey{dir, collection}]
	return ok
}

// releaseStore drops one reference; the store is closed at the last one.
func releaseStore(dir, collection string) error {
	registryMu.Lock()
	defer registryMu.Unlock()
	k := storeKey{dir, collection}
	rs, ok := registry[k]
	if !ok {
		return nil
	}
	rs.refs--
	if rs.refs > 0 {
		return nil
	}
	delete(registry, k)
	return rs.store.Close()
}
