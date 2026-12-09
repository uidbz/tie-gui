package ui

import (
	"os"
	"testing"
)

// TestMain redirects the offline store root into a scratch directory: every
// App built by these tests would otherwise open (and lock) store files in the
// developer's real tie-audio state directory, colliding with each other over
// the direct-mode file lock.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "tie-audio-offline-test")
	if err == nil {
		offlineDir = func() string { return dir }
		defer os.RemoveAll(dir)
	}
	os.Exit(m.Run())
}
