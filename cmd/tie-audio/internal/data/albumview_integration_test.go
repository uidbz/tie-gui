package data

import (
	"fmt"
	"testing"
	"time"

	"github.com/uidbz/tie/client"

	"github.com/uidbz/tie-gui/releasegroup"
)

// Two releases of the same album (same MusicBrainz release-group id) must open
// as one album with a picker, and the selected release must supply the tracks.
func TestLoadAlbumReleasesIntegration(t *testing.T) {
	requireTestEnv(t)
	s := &Session{Tie: client.NewTieClient(testEnvConfig())}
	tc := s.Tie
	stamp := time.Now().UnixNano()
	tag := fmt.Sprintf("releases-%d", stamp)
	mb := fmt.Sprintf("release-group-%d", stamp)

	root := fmt.Sprintf("tie:/tie-audio-test/releases-%d", stamp)
	album1, err := tc.MkTieDirAll(root + "/Original")
	if err != nil {
		t.Fatal(err)
	}
	album2, err := tc.MkTieDirAll(root + "/Remaster")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []client.DirUID{album1, album2} {
		if err := tc.SetDirType(d, "audio-dir"); err != nil {
			t.Fatal(err)
		}
		if _, err := tc.Add(string(d), "tag", tag); err != nil {
			t.Fatal(err)
		}
		if _, err := tc.Add(string(d), releasegroup.RelMBReleaseGroupID, mb); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tc.Add(string(album1), releasegroup.RelReleaseFormat, "CD"); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.Add(string(album2), releasegroup.RelReleaseFormat, "Digital Media"); err != nil {
		t.Fatal(err)
	}
	fakeTrack(t, tc, album1, 1, tag)
	fakeTrack(t, tc, album1, 2, tag)
	fakeTrack(t, tc, album2, 3, tag)

	view, err := s.LoadAlbum(Album{UID: string(album1), Kind: AlbumDir}, "")
	if err != nil {
		t.Fatal(err)
	}
	if view.GroupUID == "" {
		t.Fatal("no release group was created")
	}
	if len(view.Releases) != 2 {
		t.Fatalf("releases = %+v, want both", view.Releases)
	}
	if view.Album.UID != string(album1) || len(view.Tracks) != 2 {
		t.Errorf("selected = %s with %d tracks, want album1/2", view.Album.UID, len(view.Tracks))
	}

	// Selecting the other release loads its tracks and ref keeps the group.
	view, err = s.LoadAlbum(Album{UID: string(album2), Kind: AlbumDir}, string(album2))
	if err != nil {
		t.Fatal(err)
	}
	if view.Album.UID != string(album2) || len(view.Tracks) != 1 {
		t.Errorf("selected = %s with %d tracks, want album2/1", view.Album.UID, len(view.Tracks))
	}
	if len(view.Releases) != 2 {
		t.Errorf("releases after switch = %+v, want both", view.Releases)
	}

	// The technical summary was recorded on the album row.
	row, err := tc.Get(string(album1))
	if err != nil {
		t.Fatal(err)
	}
	if got := client.RowFirst(row, releasegroup.RelAudioFormat); got != "FLAC" {
		t.Errorf("audio-format = %q, want FLAC", got)
	}
}
