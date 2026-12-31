package gallery

import (
	"sync"
)

// tileCache is an in-memory LRU cache for thumbnail tiles. It enforces a size
// budget by evicting the oldest entries when the cache fills up. Entries are
// tracked in insertion order; the front of the list is oldest.
type tileCache struct {
	maxSize int // maximum number of tiles to cache

	mu      sync.Mutex
	entries map[string]*Tile
	order   []string // paths in insertion order; front = oldest (evict first)
}

// newTileCache creates a tileCache that holds up to maxSize tiles in memory.
func newTileCache(maxSize int) *tileCache {
	return &tileCache{
		maxSize: maxSize,
		entries: make(map[string]*Tile),
	}
}

// get retrieves a tile by path, returning (tile, true) if present or (nil, false)
// if absent. Access updates the LRU position so tiles on the visible page are
// not evicted in favour of older pages.
func (c *tileCache) get(path string) (*Tile, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	t, ok := c.entries[path]
	if ok {
		c.touchLocked(path)
	}
	return t, ok
}

// touchLocked moves path to the most-recently-used end of order.
func (c *tileCache) touchLocked(path string) {
	for i, p := range c.order {
		if p == path {
			c.order = append(c.order[:i], c.order[i+1:]...)
			c.order = append(c.order, path)
			return
		}
	}
	c.order = append(c.order, path)
}

// put stores a tile in the cache and evicts old entries if the cache exceeds maxSize.
func (c *tileCache) put(path string, tile *Tile) {
	c.mu.Lock()
	defer c.mu.Unlock()

	// If already present, just refresh its LRU position.
	if _, ok := c.entries[path]; ok {
		c.touchLocked(path)
		return
	}

	c.entries[path] = tile
	c.order = append(c.order, path)
	c.evictLocked(path)
}

// evictLocked drops the oldest tiles until the cache size is within maxSize.
// keep is the path just admitted; it is rotated to the back rather than evicted
// immediately (a tile that would overflow the budget is still cached).
// Must be called with c.mu held.
func (c *tileCache) evictLocked(keep string) {
	for len(c.entries) > c.maxSize && len(c.order) > 0 {
		oldest := c.order[0]
		if oldest == keep {
			// Never evict the tile we just admitted.
			if len(c.order) == 1 {
				break
			}
			c.order = append(c.order[1:], oldest)
			continue
		}
		c.order = c.order[1:]
		if evicted := c.entries[oldest]; evicted != nil {
			evicted.releaseThumbnail()
		}
		delete(c.entries, oldest)
	}
}

// clear removes all cached tiles.
func (c *tileCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, t := range c.entries {
		if t != nil {
			t.releaseThumbnail()
		}
	}
	c.entries = make(map[string]*Tile)
	c.order = nil
}
