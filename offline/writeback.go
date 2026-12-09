package offline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/uidbz/tie/client"
)

// Write-back: edits made against the mirror while offline — tags and ratings
// on pinned subjects, and tag-registry/favorite curation — are replayed to
// the remote when the app goes back online.
//
// The baseline is a snapshot of the watched relations, taken whenever a pin
// sync completes and after every replay. The diff between the mirror's
// current values and the snapshot is exactly what the user changed offline.
// Conflict policy is last-writer-wins at the triple level: if the remote
// changed the same value while we were away, the offline edit lands on top.
// Subjects the remote no longer has are skipped (their offline edits die with
// them). Play history and playlist edits are NOT replayed (v1 scope).

// writebackRelations are the subject relations replayed by value-set diff.
var writebackRelations = []string{"tag", "rating"}

// writebackRegistryRelations are the ("tags", ...) registry relations.
var writebackRegistryRelations = []string{"all", "favorite"}

type writebackSnapshot struct {
	// Subjects maps pinned subject → relation → sorted values at baseline.
	Subjects map[string]map[string][]string `json:"subjects"`
	// Registry holds the ("tags","all"/"favorite") values at baseline.
	Registry map[string][]string `json:"registry,omitempty"`
}

func (s *Store) writebackPath() string {
	return strings.TrimSuffix(s.File, ".tie") + ".writeback.json"
}

// HasWriteback reports whether a baseline snapshot exists, i.e. whether
// there could be offline edits to replay.
func (s *Store) HasWriteback() bool {
	_, err := os.Stat(s.writebackPath())
	return err == nil
}

// TakeWritebackSnapshot records the current watched-relation values of every
// pinned subject plus the tag registry, as the baseline the next replay
// diffs against. Written atomically so a crash cannot leave a half snapshot
// that would silently swallow pending edits.
func (s *Store) TakeWritebackSnapshot() error {
	snap := writebackSnapshot{Subjects: map[string]map[string][]string{}}
	pins, err := s.Pins()
	if err != nil {
		return err
	}
	for _, p := range pins {
		row, err := s.Client.Get(p.UID)
		if errors.Is(err, client.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		vals := map[string][]string{}
		for _, rel := range writebackRelations {
			if v := row.Attributes[rel]; len(v) > 0 {
				vals[rel] = sortedCopy(v)
			}
		}
		snap.Subjects[p.UID] = vals
	}
	if row, err := s.Client.Get("tags"); err == nil {
		reg := map[string][]string{}
		for _, rel := range writebackRegistryRelations {
			if v := row.Attributes[rel]; len(v) > 0 {
				reg[rel] = sortedCopy(v)
			}
		}
		snap.Registry = reg
	}

	data, err := json.MarshalIndent(snap, "", " ")
	if err != nil {
		return err
	}
	tmp := s.writebackPath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.writebackPath())
}

// WritebackSummary counts a replay run.
type WritebackSummary struct {
	Applied int // triples written to the remote
	Skipped int // subjects the remote no longer has
	Errors  []string
}

func (w WritebackSummary) String() string {
	if len(w.Errors) > 0 {
		return fmt.Sprintf("%d change(s) synced, %d skipped, %d error(s): %s",
			w.Applied, w.Skipped, len(w.Errors), strings.Join(w.Errors, "; "))
	}
	return fmt.Sprintf("%d change(s) synced, %d skipped", w.Applied, w.Skipped)
}

// ApplyWriteback replays the offline edits of one store onto remote (which
// must be a LIVE client) and re-baselines. It is safe to call when nothing
// changed: the diff is empty and the snapshot is simply rewritten.
func (s *Store) ApplyWriteback(ctx context.Context, remote *client.TieClient) (WritebackSummary, error) {
	var sum WritebackSummary
	data, err := os.ReadFile(s.writebackPath())
	if errors.Is(err, os.ErrNotExist) {
		return sum, nil // no baseline: nothing was ever pinned/synced offline
	}
	if err != nil {
		return sum, err
	}
	var snap writebackSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return sum, fmt.Errorf("writeback snapshot: %w", err)
	}

	for uid, rels := range snap.Subjects {
		if err := ctx.Err(); err != nil {
			return sum, err
		}
		cur, err := s.Client.Get(uid)
		if errors.Is(err, client.ErrNotFound) {
			continue // unpinned or pruned locally: no edits to carry
		}
		if err != nil {
			sum.Errors = append(sum.Errors, fmt.Sprintf("read %s: %v", Truncate(uid), err))
			continue
		}
		if _, err := remote.GetContext(ctx, uid); errors.Is(err, client.ErrNotFound) {
			sum.Skipped++
			continue // deleted on the remote while we were away
		} else if err != nil {
			sum.Errors = append(sum.Errors, fmt.Sprintf("remote %s: %v", Truncate(uid), err))
			continue
		}
		for _, rel := range writebackRelations {
			oldSet := setOf(rels[rel])
			newSet := setOf(cur.Attributes[rel])
			for _, v := range sortedKeys(newSet) {
				if oldSet[v] {
					continue
				}
				if _, err := remote.Add(uid, rel, v); err != nil {
					sum.Errors = append(sum.Errors, fmt.Sprintf("add %s %s: %v", Truncate(uid), rel, err))
					continue
				}
				sum.Applied++
			}
			for _, v := range sortedKeys(oldSet) {
				if newSet[v] {
					continue
				}
				if _, err := remote.Delete(uid, rel, v); err != nil {
					sum.Errors = append(sum.Errors, fmt.Sprintf("delete %s %s: %v", Truncate(uid), rel, err))
					continue
				}
				sum.Applied++
			}
		}
	}

	// Tag registry: tags created offline and favorite curation.
	if cur, err := s.Client.Get("tags"); err == nil {
		for _, rel := range writebackRegistryRelations {
			oldSet := setOf(snap.Registry[rel])
			newSet := setOf(cur.Attributes[rel])
			for _, tag := range sortedKeys(newSet) {
				if oldSet[tag] {
					continue
				}
				var err error
				if rel == "favorite" {
					err = remote.RegisterFavorite(tag)
				} else {
					_, err = remote.Add("tags", rel, tag)
				}
				if err != nil {
					sum.Errors = append(sum.Errors, fmt.Sprintf("registry %s %s: %v", rel, tag, err))
					continue
				}
				sum.Applied++
			}
			for _, tag := range sortedKeys(oldSet) {
				if newSet[tag] {
					continue
				}
				var err error
				if rel == "favorite" {
					err = remote.UnregisterFavorite(tag)
				} else {
					_, err = remote.Delete("tags", rel, tag)
				}
				if err != nil {
					sum.Errors = append(sum.Errors, fmt.Sprintf("registry -%s %s: %v", rel, tag, err))
					continue
				}
				sum.Applied++
			}
		}
	}

	if err := s.TakeWritebackSnapshot(); err != nil {
		sum.Errors = append(sum.Errors, fmt.Sprintf("re-baseline: %v", err))
	}
	if len(sum.Errors) > 0 {
		return sum, fmt.Errorf("writeback incomplete: %s", strings.Join(sum.Errors, "; "))
	}
	return sum, nil
}

func setOf(values []string) map[string]bool {
	m := make(map[string]bool, len(values))
	for _, v := range values {
		m[v] = true
	}
	return m
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedCopy(values []string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}

// writebackIfPending replays a previous offline session's edits before a pin
// sync overwrites the mirror rows (which would destroy unsynced local
// changes). Best-effort: failures are logged, not fatal to the pin itself.
func (s *Sync) writebackIfPending(ctx context.Context) {
	if !s.Store.HasWriteback() {
		return
	}
	if _, err := s.Store.ApplyWriteback(ctx, s.Remote); err != nil {
		fmt.Println("offline writeback:", err)
	}
}

// snapshotAfter records the new baseline once a pin mirrored successfully.
func (s *Sync) snapshotAfter(uid string, err error) {
	if err != nil {
		return
	}
	if err := s.Store.TakeWritebackSnapshot(); err != nil {
		fmt.Println("offline writeback baseline:", err)
	}
}
