package offline

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/uidbz/tie/api"
	"github.com/uidbz/tie/client"
)

// reverseRelations is the reverse-index set for the local collection: the
// relations tie-triplestore indexes by default (so every mirrored query works
// identically offline) plus the pin relation, which pin listing queries
// reverse (HasRelation).
var reverseRelations = []string{
	"tag", "path", "parent", "tie-type", "version-of", "member-of",
	RelPin,
}

// Store is one app's offline mirror of one tie collection: a real .tie
// database opened in tie's direct mode, plus the content-addressed blob store
// that holds the downloaded originals and thumbnails.
type Store struct {
	Dir        string // offline root for this collection
	File       string // the .tie database path
	Collection string // mirrors the remote collection name
	Client     *client.TieClient
	Blobs      *BlobStore

	ownsClient bool // Close must close the client
}

// Open prepares <dir>/<collection>.tie (creating it on first write) and opens
// it read-write in direct mode. The directory is created if absent. Only one
// process may hold the store open: direct mode takes the collection's
// exclusive lock.
func Open(dir, collection string) (*Store, error) {
	if collection == "" {
		return nil, errors.New("offline store: empty collection name")
	}
	// The name becomes the .tie file name; keep it inside dir.
	if collection != filepath.Base(collection) {
		return nil, fmt.Errorf("offline store: invalid collection name %q", collection)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("offline store dir: %w", err)
	}
	file := filepath.Join(dir, collection+".tie")
	if _, statErr := os.Stat(file); errors.Is(statErr, os.ErrNotExist) {
		// A fresh collection starts as an empty regular file; direct mode
		// refuses to invent the primary collection file itself.
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			return nil, fmt.Errorf("create offline store %s: %w", file, err)
		}
	}

	cfg := client.Config{
		Namespace:         "",
		Collection:        collection,
		DefaultCollection: collection,
		TripleStoreFile:   file,
		ReverseRelations:  append([]string{}, reverseRelations...),
		FileHosts:         map[string]client.FileHost{},
	}
	tc := client.NewTieClient(cfg)
	// Direct-mode open failures land in the client's deferred runErr; probe
	// once so Open fails here rather than at the app's first query. ErrNotFound
	// is the healthy answer.
	if _, err := tc.Get("offline-probe"); err != nil && !errors.Is(err, client.ErrNotFound) {
		return nil, fmt.Errorf("open offline store %s: %w", file, err)
	}
	blobs, err := OpenBlobs(filepath.Join(dir, "blobs"))
	if err != nil {
		return nil, err
	}
	return &Store{
		Dir:        dir,
		File:       file,
		Collection: collection,
		Client:     tc,
		Blobs:      blobs,
		ownsClient: true,
	}, nil
}

// Close flushes and closes the direct-mode database.
func (s *Store) Close() error {
	if !s.ownsClient {
		return nil
	}
	s.ownsClient = false
	return s.Client.Close()
}

// IsPinned reports whether uid carries an offline pin in the local store.
func (s *Store) IsPinned(uid string) bool {
	_, ok, err := s.PinFor(uid)
	return err == nil && ok
}

// PinFor reads the pin record for uid from the local store.
func (s *Store) PinFor(uid string) (Pin, bool, error) {
	row, err := s.Client.Get(uid)
	if err != nil {
		if errors.Is(err, client.ErrNotFound) {
			return Pin{}, false, nil
		}
		return Pin{}, false, err
	}
	pin, ok := pinFromRow(row)
	return pin, ok, nil
}

// Pins lists every pin, sorted by label.
func (s *Store) Pins() ([]Pin, error) {
	rows, _, err := s.Client.Query(client.QuerySpec{
		HasRelation: RelPin,
		Expand:      true,
		Limit:       -1,
	})
	if errors.Is(err, client.ErrNotFound) {
		return nil, nil // no pins at all
	}
	if err != nil {
		return nil, err
	}
	pins := make([]Pin, 0, len(rows))
	for _, row := range rows {
		if pin, ok := pinFromRow(row); ok {
			pins = append(pins, pin)
		}
	}
	sort.Slice(pins, func(i, j int) bool {
		if pins[i].Label != pins[j].Label {
			return pins[i].Label < pins[j].Label
		}
		return pins[i].UID < pins[j].UID
	})
	return pins, nil
}

// Pin is one entry of the offline manifest.
type Pin struct {
	UID       string
	Kind      string // KindSubject | KindDir | KindAlbum
	Label     string
	SyncedAt  int64
	SyncError string
}

// Synced reports whether the pin completed at least once.
func (p Pin) Synced() bool { return p.SyncError == "" && p.SyncedAt > 0 }

func pinFromRow(row client.Row) (Pin, bool) {
	kinds := row.Attributes[RelPin]
	if len(kinds) == 0 {
		return Pin{}, false
	}
	pin := Pin{UID: row.Key, Kind: kinds[0]}
	if v := firstVal(row, RelLabel); v != "" {
		pin.Label = v
	} else {
		pin.Label = row.Key
	}
	if v := firstVal(row, RelSyncedAt); v != "" {
		pin.SyncedAt, _ = strconv.ParseInt(v, 10, 64)
	}
	pin.SyncError = firstVal(row, RelSyncError)
	return pin, true
}

func firstVal(row client.Row, rel string) string {
	if vals := row.Attributes[rel]; len(vals) > 0 {
		return vals[0]
	}
	return ""
}

// setRelationOps queues ops that make uid hold exactly `values` under rel,
// diffing against the caller's already-fetched local row (client.Row{} when
// the subject is absent locally).
func setRelationOps(batch *api.Batch, local client.Row, uid, rel string, values ...string) {
	existing := local.Attributes[rel]
	for _, v := range existing {
		if !containsStr(values, v) {
			batch.Delete(uid, rel, v)
		}
	}
	for _, v := range values {
		if !containsStr(existing, v) {
			batch.Add(uid, rel, v)
		}
	}
}

// clearRelationOps queues deletion of every local value under rel.
func clearRelationOps(batch *api.Batch, local client.Row, uid, rel string) {
	for _, v := range local.Attributes[rel] {
		batch.Delete(uid, rel, v)
	}
}

func containsStr(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// setPin writes (or replaces) the pin record. The sync timestamp and error
// are reset: a pin is pending until a sync completes it.
func (s *Store) setPin(uid, kind, label string) error {
	local, err := s.Client.Get(uid)
	if err != nil && !errors.Is(err, client.ErrNotFound) {
		return err
	}
	batch := s.Client.NewBatch()
	setRelationOps(batch, local, uid, RelPin, kind)
	if label != "" {
		setRelationOps(batch, local, uid, RelLabel, label)
	}
	clearRelationOps(batch, local, uid, RelSyncedAt)
	clearRelationOps(batch, local, uid, RelSyncError)
	_, err = s.Client.Batch(batch)
	return err
}

// setSyncState records the outcome of a sync attempt for uid.
func (s *Store) setSyncState(uid string, syncErr error) {
	local, err := s.Client.Get(uid)
	if err != nil && !errors.Is(err, client.ErrNotFound) {
		return
	}
	batch := s.Client.NewBatch()
	clearRelationOps(batch, local, uid, RelSyncedAt)
	clearRelationOps(batch, local, uid, RelSyncError)
	if syncErr == nil {
		batch.Add(uid, RelSyncedAt, strconv.FormatInt(time.Now().Unix(), 10))
	} else {
		msg := syncErr.Error()
		if len(msg) > 400 {
			msg = msg[:400]
		}
		batch.Add(uid, RelSyncError, msg)
	}
	if _, err := s.Client.Batch(batch); err != nil {
		fmt.Println("offline: failed to record sync state for", Truncate(uid), ":", err)
	}
}

// clearPin removes the pin record (but not the mirrored data; see Sync.Unpin).
func (s *Store) clearPin(uid string) error {
	local, err := s.Client.Get(uid)
	if err != nil && !errors.Is(err, client.ErrNotFound) {
		return err
	}
	batch := s.Client.NewBatch()
	for _, rel := range []string{RelPin, RelLabel, RelSyncedAt, RelSyncError} {
		clearRelationOps(batch, local, uid, rel)
	}
	_, err = s.Client.Batch(batch)
	return err
}

// isOfflineRelation reports whether rel belongs to the offline manifest and
// must never be copied from the remote (or counted as mirrored data).
func isOfflineRelation(rel string) bool {
	return strings.HasPrefix(rel, "offline-")
}

func Truncate(s string) string {
	if len(s) > 16 {
		return s[:16] + "…"
	}
	return s
}
