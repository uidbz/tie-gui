# fyne-io/terminal fork

In-tree fork of <https://github.com/fyne-io/terminal>, vendored as a plain
directory (not a submodule) and wired in with a `replace` directive in the
root `go.mod`:

```
replace github.com/fyne-io/terminal => ./third_party/terminal
```

Base version: `v0.0.0-20261023210238-45431670057e` (upstream master as of
2026-10-23), copied from the module cache.

## Why forked

The embedded terminal in tie-fm renders ANSI colors from a hard-coded VGA
palette (basic blue is `RGB(0,0,170)`, near-invisible on the tie dark
background) and the library has no palette API - no `SetPalette`, no OSC 4
support. The tie theme needs the terminal's 16 ANSI colors to match the tie
palette so prompts, `ls`, `grep` and friends stay readable and on-brand.

## Changes

- `palette.go` (new): exported `SetPalette(basic, bright []color.Color)` that
  swaps the package-level `basicColors`/`brightColors` slices used by
  `handleColorMode` and `handleColorModeMap` (which also covers 256-colour IDs
  0-15). All other files are upstream unchanged.

tie-fm applies the palette in `cmd/tie-fm/internal/ui/terminalpanel.go`
(`startShell`) from `tiestyle.TerminalColors()`.

## Updating from upstream

```
UPSTREAM=$(go env GOMODCACHE)/github.com/fyne-io/terminal@<new-version>
rsync -a --exclude .git --exclude FORK.md --exclude palette.go "$UPSTREAM/" third_party/terminal/
go test ./third_party/... ./cmd/tie-fm/...
```

Keep the diff against upstream minimal so merges stay cheap.
