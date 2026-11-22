package playback

import (
	"errors"
	"testing"
)

// historyBackend is a backend that keeps a play log; the embedded interface is
// satisfied by Serialized only through its methods, so the fake need not
// implement the whole contract for these tests.
type historyBackend struct {
	PlaybackBackend
	h     History
	since []uint64
}

func (b *historyBackend) History(since uint64) (History, error) {
	b.since = append(b.since, since)
	return b.h, nil
}

// plainBackend is a backend without a play log (see ErrNoHistory).
type plainBackend struct {
	PlaybackBackend
}

// The history recorder asserts its backend to HistorySource. The session wraps
// every backend in Serialized, so the wrapper must forward that interface —
// otherwise pull() silently treats every backend as log-less and no plays ever
// reach tie (the Home page's history shelves never update).
func TestSerializedForwardsHistory(t *testing.T) {
	want := History{Source: "test/source", LastSeq: 7, Records: []PlayRecord{{Seq: 7, URL: "http://fh/hash", Listened: 120, Duration: 200}}}
	inner := &historyBackend{h: want}
	be := Serialized(inner)

	hs, ok := be.(HistorySource)
	if !ok {
		t.Fatal("Serialized backend does not implement HistorySource")
	}
	got, err := hs.History(3)
	if err != nil {
		t.Fatal(err)
	}
	if got.Source != want.Source || got.LastSeq != want.LastSeq || len(got.Records) != 1 || got.Records[0] != want.Records[0] {
		t.Fatalf("History = %+v, want %+v", got, want)
	}
	if len(inner.since) != 1 || inner.since[0] != 3 {
		t.Fatalf("wrapped History(since) calls = %v, want [3]", inner.since)
	}
}

// A wrapped backend that keeps no log must report ErrNoHistory rather than
// disappearing from the HistorySource type assertion, so the recorder can
// still log its one-time "plays are not recorded" warning.
func TestSerializedHistoryWithoutLog(t *testing.T) {
	be := Serialized(&plainBackend{})
	hs, ok := be.(HistorySource)
	if !ok {
		t.Fatal("Serialized backend does not implement HistorySource")
	}
	if _, err := hs.History(0); !errors.Is(err, ErrNoHistory) {
		t.Fatalf("History error = %v, want ErrNoHistory", err)
	}
}
