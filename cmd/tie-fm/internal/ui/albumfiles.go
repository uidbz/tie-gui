package ui

// albumfiles.go turns selected local files into album-import plan groups.
//
// client.PlanAlbumImport scans a directory tree, so a file root yields a
// whole-tree group over the file's containing directory: importing it would
// mirror every sibling, not the one track the user selected. The helpers here
// convert such a group into an explicit one-file import and give album-less
// tracks a standalone release identity (their title, or the file name), so
// digital singles can be imported as albums too.
//
// Files planned together are merged by album identity and destination: the
// tracks of one album (selected as files rather than as their folder) become
// one row, while unrelated standalone tracks stay separate releases. The scan
// collects every selected file's group and calls mergeStandaloneGroups once
// over the set.

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/uidbz/tie/client"
	"github.com/uidbz/tie/metadata"
)

// planAlbumFile plans one selected local file. The group the directory planner
// derives from the file root is normalized into an explicit one-file import.
// Archive files keep their planner group: an archive blob is already imported
// exactly once, wherever it sits.
func planAlbumFile(cfg client.Config, path string, opts client.AlbumPlanOptions) ([]client.AlbumGroup, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	groups, err := client.PlanAlbumImport(cfg, path, opts)
	if err != nil {
		return nil, err
	}
	tmpl := opts.Template
	if tmpl == "" {
		tmpl = cfg.ImportDest[opts.DirType]
	}
	var meta metadata.Media
	haveMeta := false
	for i := range groups {
		if groups[i].IsArchive {
			continue
		}
		// Only an album-less track needs its own tags: a tagged file's
		// planner group already has the identity and rendered destination.
		if strings.TrimSpace(groups[i].Album) == "" && !haveMeta {
			meta = client.ExtractMediaMetadata(path)
			haveMeta = true
		}
		groups[i] = standaloneAlbumGroup(groups[i], path, meta, tmpl)
	}
	return groups, nil
}

// standaloneAlbumGroup converts the planner's whole-tree group for one file
// into a file-list group importing just that file. A track without an album
// tag becomes a standalone release named after its title (or file name), and
// its destination is re-rendered from that identity; without a usable
// template the release gets its own folder below the source directory, rather
// than sharing (and relabeling) the folder all the loose tracks live in.
func standaloneAlbumGroup(g client.AlbumGroup, path string, meta metadata.Media, tmpl string) client.AlbumGroup {
	if g.IsArchive {
		return g
	}
	if g.Files == nil {
		g.Files = []string{path}
		g.SubPaths = map[string]string{path: filepath.Base(path)}
	}
	if strings.TrimSpace(g.Album) == "" {
		release := strings.TrimSpace(meta.Title)
		source := "track title"
		if release == "" {
			release = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
			source = "file name"
		}
		if release != "" {
			g.Album = release
			// The directory planner's warnings describe its source-path
			// fallback; the release now has an identity and a destination.
			g.Warnings = dropWarnings(g.Warnings,
				"no album tag", "template not applied:", "no destination:")
			g.Warnings = append(g.Warnings, "no album tag: release named after its "+source)
		}
	}
	// Render from this file's own metadata: the planner saw an empty album tag
	// (when one was synthesized) and may have fallen back to the containing
	// directory.
	m := meta
	if m.Album == "" {
		m.Album = g.Album
	}
	if dest, ok := renderFileDest(tmpl, m); ok {
		g.Dest = dest
		g.Warnings = dropWarnings(g.Warnings, "template not applied:")
	} else if g.Album != "" && (g.Dest == "" || g.Dest == g.SourceDir) {
		g.Dest = filepath.Join(g.SourceDir, sanitizePathSegment(g.Album))
	}
	return g
}

// mergeStandaloneGroups folds one-file groups with the same album identity and
// destination into a single file-list group (an album's tracks selected as
// files). Groups without an album identity stay separate: they are independent
// standalone releases, even when they share a folder.
func mergeStandaloneGroups(groups []client.AlbumGroup) []client.AlbumGroup {
	out := make([]client.AlbumGroup, 0, len(groups))
	index := map[string]int{}
	for _, g := range groups {
		if g.IsArchive || strings.TrimSpace(g.Album) == "" || strings.TrimSpace(g.Dest) == "" {
			out = append(out, g)
			continue
		}
		key := strings.ToLower(strings.TrimSpace(g.Artist)) + "\x00" +
			strings.ToLower(strings.TrimSpace(g.Album)) + "\x00" + g.Dest
		if i, ok := index[key]; ok {
			base := &out[i]
			base.Files = append(base.Files, g.Files...)
			base.Sidecars = append(base.Sidecars, g.Sidecars...)
			if base.SubPaths == nil && len(g.SubPaths) > 0 {
				base.SubPaths = make(map[string]string, len(g.SubPaths))
			}
			for p, sub := range g.SubPaths {
				base.SubPaths[p] = sub
			}
			base.Tracks += g.Tracks
			base.Size += g.Size
			base.Warnings = appendWarnings(base.Warnings, g.Warnings...)
			continue
		}
		index[key] = len(out)
		out = append(out, g)
	}
	warnDestCollisions(out)
	warnSubPathCollisions(out)
	return out
}

// warnDestCollisions flags standalone releases that render to the same album
// root (a template that omits the album, or colliding tags). The directory
// planner warns within one scan; file plans are merged here, so this covers
// the cross-file case.
func warnDestCollisions(groups []client.AlbumGroup) {
	count := map[string]int{}
	for _, g := range groups {
		if g.Dest != "" && !g.IsArchive {
			count[g.Dest]++
		}
	}
	for i := range groups {
		if groups[i].IsArchive {
			continue
		}
		if n := count[groups[i].Dest]; n > 1 {
			others := "albums"
			if n == 2 {
				others = "album"
			}
			groups[i].Warnings = appendWarnings(groups[i].Warnings,
				fmt.Sprintf("destination shared with %d other %s", n-1, others))
		}
	}
}

// warnSubPathCollisions flags files of one group that would land on the same
// destination path (same base name from different source directories).
func warnSubPathCollisions(groups []client.AlbumGroup) {
	for i := range groups {
		g := &groups[i]
		if g.IsArchive || len(g.SubPaths) == 0 {
			continue
		}
		seen := map[string]bool{}
		for _, f := range g.Files {
			sub, ok := g.SubPaths[f]
			if !ok {
				continue
			}
			if seen[sub] {
				g.Warnings = appendWarnings(g.Warnings,
					fmt.Sprintf("%s is imported more than once (same destination name)", sub))
				continue
			}
			seen[sub] = true
		}
	}
}

// renderFileDest expands an album destination template against one file's
// metadata. It follows tie's rules: each value stays in one path segment, an
// unknown or empty variable makes the template unusable (false), and
// {albumartist} falls back to {artist}.
func renderFileDest(tmpl string, m metadata.Media) (string, bool) {
	albumArtist := m.AlbumArtist
	if albumArtist == "" {
		albumArtist = m.Artist
	}
	values := map[string]string{
		"artist":      sanitizePathSegment(m.Artist),
		"albumartist": sanitizePathSegment(albumArtist),
		"album":       sanitizePathSegment(m.Album),
		"title":       sanitizePathSegment(m.Title),
		"year":        "",
		"track":       "",
	}
	if m.Year != 0 {
		values["year"] = strconv.Itoa(m.Year)
	}
	if m.Track != 0 {
		values["track"] = strconv.Itoa(m.Track)
	}
	if strings.TrimSpace(tmpl) == "" {
		return "", false
	}
	var b strings.Builder
	for i := 0; i < len(tmpl); {
		if tmpl[i] != '{' {
			b.WriteByte(tmpl[i])
			i++
			continue
		}
		end := strings.IndexByte(tmpl[i:], '}')
		if end < 0 {
			return "", false
		}
		name := tmpl[i+1 : i+end]
		v, ok := values[name]
		if !ok || v == "" {
			return "", false
		}
		b.WriteString(v)
		i += end + 1
	}
	return b.String(), true
}

// dropWarnings removes warnings with any of the given prefixes.
func dropWarnings(warnings []string, prefixes ...string) []string {
	if len(warnings) == 0 {
		return warnings
	}
	out := warnings[:0]
	for _, w := range warnings {
		drop := false
		for _, p := range prefixes {
			if strings.HasPrefix(w, p) {
				drop = true
				break
			}
		}
		if !drop {
			out = append(out, w)
		}
	}
	return out
}

// appendWarnings appends warnings that are not already present.
func appendWarnings(warnings []string, more ...string) []string {
	for _, w := range more {
		if !slices.Contains(warnings, w) {
			warnings = append(warnings, w)
		}
	}
	return warnings
}
