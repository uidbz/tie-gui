package ui

// Tests for standalone-file album planning (albumfiles.go).

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/uidbz/tie/client"
	"github.com/uidbz/tie/metadata"

	"github.com/uidbz/tie-gui/cmd/tie-fm/internal/fs"
	"github.com/uidbz/tie-gui/internal/tietest"
)

// A file-root plan from tie is a whole-tree group over the containing
// directory; normalization must make it import exactly the selected file.
func TestStandaloneAlbumGroupKeepsOnlySelectedFile(t *testing.T) {
	path := "/music/Miles Davis/1959 - Kind of Blue/01 - So What.flac"
	g := client.AlbumGroup{
		SourceDir: "/music/Miles Davis/1959 - Kind of Blue",
		Dest:      "/music/Miles Davis/1959 - Kind of Blue",
		Artist:    "Miles Davis",
		Album:     "Kind of Blue",
		Year:      1959,
		Tracks:    1,
		Size:      1234,
	}
	meta := metadata.Media{Artist: "Miles Davis", AlbumArtist: "Miles Davis", Album: "Kind of Blue", Year: 1959, Title: "So What"}

	got := standaloneAlbumGroup(g, path, meta, "/{albumartist}/{year} - {album}")
	if got.WholeTree() {
		t.Fatalf("group still imports its whole tree: Files=%v", got.Files)
	}
	if len(got.Files) != 1 || got.Files[0] != path {
		t.Fatalf("Files = %v, want just %q", got.Files, path)
	}
	if got.SubPaths[path] != "01 - So What.flac" {
		t.Fatalf("SubPaths[%q] = %q", path, got.SubPaths[path])
	}
	if got.Dest != "/Miles Davis/1959 - Kind of Blue" {
		t.Errorf("Dest = %q", got.Dest)
	}
	if got.Tracks != 1 || got.Size != 1234 || got.Album != "Kind of Blue" {
		t.Errorf("group fields changed: %+v", got)
	}
}

// A digital single often has no album tag. It becomes a release named after
// its title, with its own destination rendered from that identity.
func TestStandaloneAlbumGroupNamesAlbumlessTrack(t *testing.T) {
	path := "/music/loose/Artist - Song.flac"
	g := client.AlbumGroup{
		SourceDir: "/music/loose",
		Dest:      "/music/loose",
		Artist:    "Artist",
		Warnings:  []string{"no album tag", "template not applied: empty value for {album}"},
		Tracks:    1,
	}
	meta := metadata.Media{Artist: "Artist", Title: "Song", Year: 2024}

	got := standaloneAlbumGroup(g, path, meta, "/{albumartist}/{year} - {album}")
	if got.Album != "Song" {
		t.Errorf("Album = %q, want the track title", got.Album)
	}
	if got.Dest != "/Artist/2024 - Song" {
		t.Errorf("Dest = %q, want a rendered standalone release path", got.Dest)
	}
	joined := strings.Join(got.Warnings, "; ")
	if strings.Contains(joined, "template not applied") || !strings.Contains(joined, "release named after its track title") {
		t.Errorf("warnings = %q", joined)
	}
}

// Without a usable template the release still gets its own folder rather than
// sharing (and relabeling) the directory every loose track lives in.
func TestStandaloneAlbumGroupNoTemplateGetsOwnFolder(t *testing.T) {
	path := "/music/loose/Artist - Song.flac"
	g := client.AlbumGroup{SourceDir: "/music/loose", Dest: "/music/loose", Artist: "Artist", Tracks: 1}
	meta := metadata.Media{Artist: "Artist", Title: "Song"}

	got := standaloneAlbumGroup(g, path, meta, "")
	if got.Album != "Song" || got.Dest != "/music/loose/Song" {
		t.Errorf("Album/Dest = %q/%q, want Song//music/loose/Song", got.Album, got.Dest)
	}
}

func TestStandaloneAlbumGroupLeavesArchiveAlone(t *testing.T) {
	path := "/music/album.zip"
	g := client.AlbumGroup{
		SourceDir: "/music", Files: []string{path}, IsArchive: true,
		ArchiveCover: "cover.jpg", Dest: "/music", Tracks: 1,
	}
	got := standaloneAlbumGroup(g, path, metadata.Media{}, "")
	if !got.IsArchive || got.Dest != "/music" || len(got.Files) != 1 || got.Files[0] != path {
		t.Errorf("archive group changed: %+v", got)
	}
}

// Tracks of one album selected as files merge into one plan row; unrelated
// standalone tracks stay separate rows.
func TestMergeStandaloneGroups(t *testing.T) {
	a := "/music/album/01.flac"
	b := "/music/album/02.flac"
	c := "/music/loose/Other.flac"
	groups := []client.AlbumGroup{
		{SourceDir: "/music/album", Dest: "/music/Artist/2020 - Album", Artist: "Artist", Album: "Album",
			Files: []string{a}, SubPaths: map[string]string{a: "01.flac"}, Tracks: 1, Size: 10,
			Warnings: []string{"no artist tag"}},
		{SourceDir: "/music/album", Dest: "/music/Artist/2020 - Album", Artist: "Artist", Album: "Album",
			Files: []string{b}, SubPaths: map[string]string{b: "02.flac"}, Tracks: 1, Size: 20,
			Warnings: []string{"no artist tag"}},
		{SourceDir: "/music/loose", Dest: "/music/loose/Other", Artist: "Artist", Album: "Other",
			Files: []string{c}, SubPaths: map[string]string{c: "Other.flac"}, Tracks: 1, Size: 30},
		{SourceDir: "/music", Dest: "/music", IsArchive: true, Files: []string{"/music/x.zip"}, Tracks: 1, Size: 40},
	}
	got := mergeStandaloneGroups(groups)
	if len(got) != 3 {
		t.Fatalf("merged groups = %d, want 3: %+v", len(got), got)
	}
	album := got[0]
	if len(album.Files) != 2 || album.Tracks != 2 || album.Size != 30 {
		t.Errorf("merged album = %+v", album)
	}
	if album.SubPaths[a] != "01.flac" || album.SubPaths[b] != "02.flac" {
		t.Errorf("merged SubPaths = %v", album.SubPaths)
	}
	if len(album.Warnings) != 1 {
		t.Errorf("warnings not deduplicated: %v", album.Warnings)
	}
	if got[1].Album != "Other" || got[2].IsArchive != true {
		t.Errorf("unrelated groups changed: %+v", got[1:])
	}
}

// Two files with the same destination name would overwrite/version each
// other; the plan flags it.
func TestMergeStandaloneGroupsWarnsOnSameName(t *testing.T) {
	a := "/music/a/01.flac"
	b := "/music/b/01.flac"
	groups := []client.AlbumGroup{
		{SourceDir: "/music/a", Dest: "/music/Artist/Album", Artist: "Artist", Album: "Album",
			Files: []string{a}, SubPaths: map[string]string{a: "01.flac"}, Tracks: 1, Size: 1},
		{SourceDir: "/music/b", Dest: "/music/Artist/Album", Artist: "Artist", Album: "Album",
			Files: []string{b}, SubPaths: map[string]string{b: "01.flac"}, Tracks: 1, Size: 1},
	}
	got := mergeStandaloneGroups(groups)
	if len(got) != 1 {
		t.Fatalf("groups = %d, want 1", len(got))
	}
	if !strings.Contains(strings.Join(got[0].Warnings, "; "), "same destination name") {
		t.Errorf("warnings = %v", got[0].Warnings)
	}
}

// Distinct standalone releases whose template collapses them onto one album
// root are flagged, since each would relabel the shared directory.
func TestMergeStandaloneGroupsWarnsOnSharedDest(t *testing.T) {
	groups := []client.AlbumGroup{
		{SourceDir: "/music/a", Dest: "/music/Singles", Artist: "A", Album: "One",
			Files: []string{"/music/a/one.flac"}, SubPaths: map[string]string{"/music/a/one.flac": "one.flac"}, Tracks: 1, Size: 1},
		{SourceDir: "/music/b", Dest: "/music/Singles", Artist: "B", Album: "Two",
			Files: []string{"/music/b/two.flac"}, SubPaths: map[string]string{"/music/b/two.flac": "two.flac"}, Tracks: 1, Size: 1},
	}
	got := mergeStandaloneGroups(groups)
	if len(got) != 2 {
		t.Fatalf("groups = %d, want 2", len(got))
	}
	for i := range got {
		if !strings.Contains(strings.Join(got[i].Warnings, "; "), "destination shared with 1 other album") {
			t.Errorf("group %d warnings = %v", i, got[i].Warnings)
		}
	}
}

// Two groups from one directory (a split album, or standalone tracks sharing
// a folder) must not share a MusicBrainz match key.
func TestAlbumGroupKeyDistinguishesSameDirGroups(t *testing.T) {
	a := client.AlbumGroup{SourceDir: "/music", Files: []string{"/music/a/01.flac"}}
	b := client.AlbumGroup{SourceDir: "/music", Files: []string{"/music/b/01.flac"}}
	if albumGroupKey(a) == albumGroupKey(b) {
		t.Fatalf("same-dir groups share key %q", albumGroupKey(a))
	}
	// Whole-tree directory groups have no file list; their source dir is the
	// identity.
	c := client.AlbumGroup{SourceDir: "/music/a"}
	if albumGroupKey(a) == albumGroupKey(c) {
		t.Fatalf("file group and dir group share key %q", albumGroupKey(a))
	}
}

func TestRenderFileDest(t *testing.T) {
	m := metadata.Media{Artist: "Track Artist", AlbumArtist: "Album Artist", Album: "Album", Title: "Song", Year: 2024, Track: 3}
	cases := []struct {
		tmpl string
		want string
		ok   bool
	}{
		{"/{albumartist}/{year} - {album}", "/Album Artist/2024 - Album", true},
		{"/{artist}/{title}", "/Track Artist/Song", true},
		{"/{album}/{track}", "/Album/3", true},
		{"", "", false},
		{"/{albumartist}/{unknown}", "", false},
	}
	for _, c := range cases {
		got, ok := renderFileDest(c.tmpl, m)
		if got != c.want || ok != c.ok {
			t.Errorf("renderFileDest(%q) = %q, %v; want %q, %v", c.tmpl, got, ok, c.want, c.ok)
		}
	}
	// {albumartist} falls back to the track artist.
	got, ok := renderFileDest("/{albumartist}", metadata.Media{Artist: "A"})
	if !ok || got != "/A" {
		t.Errorf("albumartist fallback = %q, %v", got, ok)
	}
}

// Selecting an album's tracks as files (not its folder) still produces one
// album row: the per-file groups merge by identity and destination.
func TestMergeSelectedAlbumFiles(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "tie-audio", "internal", "data", "testdata", "archive-src")
	files := []string{
		filepath.Join(dir, "01 - Track 1.flac"),
		filepath.Join(dir, "02 - Track 2.flac"),
	}
	for _, f := range files {
		if _, err := os.Stat(f); err != nil {
			t.Skipf("fixture not found: %v", err)
		}
	}
	var groups []client.AlbumGroup
	for _, f := range files {
		gs, err := planAlbumFile(client.Config{}, f, client.AlbumPlanOptions{
			DirType:  "audio-dir",
			Template: "/{albumartist}/{year} - {album}",
		})
		if err != nil {
			t.Fatal(err)
		}
		groups = append(groups, gs...)
	}
	merged := mergeStandaloneGroups(groups)
	if len(merged) != 1 {
		t.Fatalf("merged groups = %d, want 1: %+v", len(merged), merged)
	}
	g := merged[0]
	if len(g.Files) != 2 || g.Tracks != 2 || g.Album != "Test Archive Album" || g.Dest != "/Test Artist/2024 - Test Archive Album" {
		t.Fatalf("merged album = %+v", g)
	}
}

// End-to-end against the live test-env: importing one selected track must
// create its release root with only that file (not mirror the containing
// folder, which is what a raw file-root plan would do).
func TestImportStandaloneTrackLive(t *testing.T) {
	tc := client.NewTieClient(tietest.Config())
	if _, err := tc.ServerVersion(); err != nil {
		t.Skipf("tie test-env not reachable: %v", err)
	}
	host, err := tc.ResolveHost("")
	if err != nil {
		t.Fatalf("ResolveHost: %v", err)
	}
	fixture := filepath.Join("..", "..", "..", "tie-audio", "internal", "data", "testdata", "archive-src", "01 - Track 1.flac")
	if _, err := os.Stat(fixture); err != nil {
		t.Skipf("fixture not found: %v", err)
	}
	root := fmt.Sprintf("/tie-fm-single-%d", time.Now().UnixNano())
	tfs := fs.NewTieFS(tc)
	t.Cleanup(func() {
		_ = tfs.Remove(fs.Entry{
			Name: filepath.Base(root), Path: "tie:" + root, IsDir: true,
			Hash: dirHash(t, tc, root),
		})
	})

	groups, err := planAlbumFile(client.Config{}, fixture, client.AlbumPlanOptions{
		DirType:  "audio-dir",
		Template: root + "/{albumartist}/{album}",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0].WholeTree() {
		t.Fatalf("plan = %+v, want one explicit-file group", groups)
	}
	result := tc.ImportAlbums(groups, client.AlbumImportOptions{
		Host: host, DirType: "audio-dir", Tags: []string{"tie-fm-standalone-test"},
	})
	if len(result) != 1 || result[0].Err != nil {
		t.Fatalf("import: %+v", result)
	}

	dest := "tie:" + root + "/Test Artist/Test Archive Album"
	entries, err := tfs.List(dest)
	if err != nil {
		t.Fatalf("list %s: %v", dest, err)
	}
	if len(entries) != 1 || entries[0].Name != filepath.Base(fixture) || entries[0].IsDir {
		t.Fatalf("imported release = %+v, want just %q", entries, filepath.Base(fixture))
	}
}

// dirHash resolves a tie directory's UID for cleanup.
func dirHash(t *testing.T, tc *client.TieClient, path string) string {
	t.Helper()
	uid, err := tc.DirUIDFromPath(path)
	if err != nil {
		return ""
	}
	return string(uid)
}

// End-to-end through the real planner with a tagged FLAC fixture: a single
// track imports as an explicit one-file album. Skipped when the tie-audio
// fixture is not present (the test binary can run on its own).
func TestPlanAlbumFileWithTaggedTrack(t *testing.T) {
	fixture := filepath.Join("..", "..", "..", "tie-audio", "internal", "data", "testdata", "archive-src", "01 - Track 1.flac")
	if _, err := os.Stat(fixture); err != nil {
		t.Skipf("fixture not found: %v", err)
	}
	groups, err := planAlbumFile(client.Config{}, fixture, client.AlbumPlanOptions{
		DirType:  "audio-dir",
		Template: "/{albumartist}/{year} - {album}",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 {
		t.Fatalf("groups = %d, want 1", len(groups))
	}
	g := groups[0]
	abs, err := filepath.Abs(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if g.WholeTree() || len(g.Files) != 1 || g.Files[0] != abs {
		t.Fatalf("group is not a one-file import: %+v", g)
	}
	if g.Dest != "/Test Artist/2024 - Test Archive Album" {
		t.Errorf("Dest = %q", g.Dest)
	}
}
