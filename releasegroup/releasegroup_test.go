package releasegroup

import "testing"

func TestKeyPrefersMusicBrainz(t *testing.T) {
	if got, want := Key("ABC-123", "Artist", "Album"), "mb:abc-123"; got != want {
		t.Errorf("Key = %q, want %q", got, want)
	}
	if got, want := Key("", "The  Artist!", "Album (Remastered)"), "tag:the artist\x00album remastered"; got != want {
		t.Errorf("Key = %q, want %q", got, want)
	}
	if got := Key("", "Artist", ""); got != "" {
		t.Errorf("Key with no album = %q, want empty", got)
	}
}

func TestUIDIsStableAndDistinct(t *testing.T) {
	a := UID("mb:x")
	b := UID("mb:x")
	c := UID("mb:y")
	if a != b {
		t.Error("UID is not deterministic")
	}
	if a == c {
		t.Error("different keys produced the same UID")
	}
	if len(a) != 64 {
		t.Errorf("UID length = %d, want 64 hex chars", len(a))
	}
	for _, r := range a {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			t.Fatalf("UID %q is not lowercase hex", a)
		}
	}
}

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"The Beatles":           "the beatles",
		"  Abbey   Road (2019)": "abbey road 2019",
		"Björk":                 "björk",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}
