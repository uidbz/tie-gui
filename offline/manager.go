package offline

import (
	"sync"
)

// Manager owns one app run's offline stores, keyed by collection name. tie
// direct mode takes an exclusive lock on the .tie file, so stores are cached
// process-wide (directory + collection → open Store, refcounted): session
// rebuilds, several managers, or several apps in one test binary all share a
// single open Store instead of colliding on the lock. Close drops this
// manager's reference; the store is closed when the last reference goes.
type Manager struct {
	dir    string
	mu     sync.Mutex
	refs   map[string]int
	closed bool
}

// NewManager prepares the directory that holds the app's offline stores.
func NewManager(dir string) *Manager {
	return &Manager{dir: dir, refs: map[string]int{}}
}

// Dir is the store root directory.
func (m *Manager) Dir() string { return m.dir }

// Store returns the open store for collection, opening it on first use.
func (m *Manager) Store(collection string) (*Store, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, errClosed
	}
	s, err := acquireStore(m.dir, collection)
	if err != nil {
		return nil, err
	}
	m.refs[collection]++
	return s, nil
}

// Close releases every reference this manager holds.
func (m *Manager) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil
	}
	m.closed = true
	var firstErr error
	for collection, n := range m.refs {
		for i := 0; i < n; i++ {
			if err := releaseStore(m.dir, collection); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	m.refs = nil
	return firstErr
}
