# tie-gui — LLM Reference

Monorepo of GUI clients for [tie](https://github.com/uidbz/tie) (triple store +
content-addressed storage; data organized by tags). Most apps share a vendored
Fyne fork — hence the monorepo.

## Repository layout

| Path | What |
|------|------|
| `cmd/imgview/` | Local-filesystem image viewer entry point |
| `cmd/tie-view/` | tie-network image viewer entry point (also opens local directories/images/archives like imgview) |
| `cmd/tie-fm/` | Twin-panel file manager (local files ↔ tie), folded in from the standalone tie-fm repo; imports the shared `tagselection` widget (its old vendored copy was deleted). Dot-files (leading `.`) are hidden by default; the checkable Menu item "Show hidden files" toggles `Config.ShowHidden` and reloads both panes (`visibleEntries`, applies to every provider); the table's filter/page footer is hidden unless the listing spans more than one 2000-entry page, and `Ctrl+I` (`Cmd+I` on macOS) reveals it and focuses the in-page filter; Delete is offered for local and `tie:` rows, covers the whole multi-selection (the clicked row must be part of it), and tie unlinks triples recursively while leaving blobs to the filehost's retention, see `docs/TIE-FM-DELETE.md`; archives get a context-menu "Extract archive to here" (see "tie-fm archive extraction"); copy/move destination conflicts prompt with a Dolphin-style dialog (see "tie-fm copy/move conflicts"); the context menu also offers "New file…" (backends implementing `fs.FileMaker`, local) and "Open in terminal" (local entries; external terminal from `Config.Terminal`, `$TERMINAL`, or the first known emulator in PATH, set in Menu → "Terminal command…"), `Ctrl+A` selects the active pane's page, and F4 toggles the embedded bottom terminal (see "tie-fm terminal panel & select-all") |
| `cmd/tie-fm/internal/` | tie-fm internals: `config`, `fs` (local/tie/mtp providers), `ui` (incl. `preview.go`: per-pane thumbnail grid embedding `gallery`), `widget/tablewidget` |
| `cmd/tie-audio/` | Tag-driven audio player entry point (`internal/` has its own config/data/history/playback/ui; Home page + play history, see the sections at the end) |
| `cmd/tie-browser/` | Point-and-click browser/designer for fynerisor scenes stored in tie (see "tie-browser" at the end) |
| `tieapps/` | Built-in scene apps (scene.json + page.risor + optional trusted Go host) that tie-browser opens as `app:<name>`; `tieapps.Register` from each app's `init` (see "tie apps" at the end) |
| `tieapps/admin/` | The admin app: status/stats of every tie server in the config (triplestore, filehost, runner, tie-smb), from their read-only admin endpoints |
| `gallery/` | Shared library: layout engine, tile widget, image view, config |
| `gallery/gallery.go` | Gallery controller (renamed from imageviewer.go in Phase 1) |
| `gallery/imageview.go` | Single-image display widget |
| `gallery/imageinfo.go` | Per-item data model (extracted from tilelayout.go in Phase 1) |
| `gallery/pagination.go` | Elided bottom-bar page links (2-6 by width) + grid `sizeWatcher` |
| `gallery/infooverlay.go` | Single-image metadata/EXIF overlay (I key, ☰ menu) |
| `gallery/helper.go` | File-type detection utilities (extracted from imageview.go in Phase 1) |
| `gallery/apphelper.go` | Shared app bootstrap helpers (Phase 4) |
| `gallery/platform.go` | Mobile vs desktop platform abstraction (Phase 5) + `CompactLayout` width threshold |
| `gallery/drawer.go` | Slide-over sidebar drawer (`SidebarDrawer`), the phone alternative to the sidebar `HSplit`; `Gallery.DrawerObject()` exposes the overlay so an app-level view can stack the same drawer over its own content |
| `gallery/filterchips.go` | Filter summary chip row above the grid (`SetFilterChips`, `TagFilterChips`); `FilterChipRow` renders a chip list for app-level views that replace the grid |
| `gallery/extension.go` | Extension interface documentation (Phase 6) |
| `tagselection/` | Tag-picker widget used by tie-view sidebar, image tagger, and tie-fm tag panel |
| `tagselection/trie/` | 256-ary prefix trie backing tag search |
| `mpvplayer/` | libmpv video player window |
| `tieconfig/` | Shared tie client config: Android-safe path resolution (`Dir`/`ResolvePath`/`Load`), the `[Collections.*]` connection editor (`Editor`), and per-app collection resolution (`AppCollection`) |
| `offline/` | Shared offline mode: a real `.tie` collection opened in tie **direct mode** holding the closure of pinned subjects, a content-addressed blob store, the sync engine, and a refcounted store registry (see "Offline mode") |
| `tiethumb/` | Shared filehost-backed `gallery.Thumbnailer` (tie relation `(hash, "thumbnail", thumbHash)` + `dimensions`), used by tie-view and tie-fm's preview grid; the tie client and filehost resolve per call so collection/config switches need no rewiring |
| `third_party/fyne/` | Vendored Fyne fork — **git submodule** tracking the `tie` branch of `github.com/uidbz/fyne` (replace directive in go.mod) |
| `third_party/terminal/` | Vendored `fyne-io/terminal` fork — plain directory (not a submodule) + replace directive; adds the `SetPalette` API so tie-fm's embedded terminal uses the tie ANSI palette (see its `FORK.md`) |

The tie module is a pinned dependency (`github.com/uidbz/tie`) fetched from the
Go module proxy; no local checkout is needed (v0.7.4 carries the media
model — collection contract, playlists, play history — that tie-audio
needs). (It was resolved via a `replace` directive to a sibling `../tie`
checkout until v0.4.2, and again while the media model was unreleased
before v0.6.0, and was imported as `git.sr.ht/~uid/tie` before the
sourcehut→GitHub migration.) The audio engine is no longer a separate module
either: pwplay was absorbed into tie as `tieaudio` — `tieaudio/player` is the
engine, `tieaudio/client` the stdlib-only HTTP client for the tie-audio-server
REST API that tie-audio's remote backend drives, `tieaudio/pipewire` the
PipeWire backend — so it arrives with the same pinned `github.com/uidbz/tie`
dependency and there is no separate pwplay pin. tie-audio's **local**
playback backend uses `tieaudio/player` (the engine tie-audio-server runs),
and the only `replace` left in `go.mod` is the in-repo Fyne fork, so a
`--recurse-submodules` clone builds on its own.

Note: the `gallery` library serves `imgview`, `tie-view` and tie-fm's preview
grid; `tie-audio` has its own UI code and shares only the `tagselection`
widget (as does tie-fm) and the tie client dependency.

The Fyne fork submodule must be checked out before building:
`git clone --recurse-submodules …` or `git submodule update --init`. The
fork adds: `canvas.GLVideo` (libmpv video embedding), Android system-bar
toggle via `SetFullScreen`, platform-dependent texture-cache lifetimes
(see below), a Wayland resize repaint fix (the first buffer swapped after
a compositor-imposed resize — e.g. a sway tile — is still allocated at the
old size by Mesa, so the draw loop schedules one extra repaint via
`repaintAfterResize`; without it a startup single image stays at the
requested geometry until the next external repaint, e.g. pointer focus), and a `canvas.Image.Resize` that only repaints (no texture
invalidation) for `ImageScaleFastest`/`ImageScalePixels` — the texture holds
the source pixels unchanged in those modes, so per-frame resizes (pinch zoom
in `ImageView.TouchMoved`) draw the cached texture instead of re-uploading
the bitmap. Pair this with `*image.RGBA` bitmaps (`toRGBA`): any other pixel
type costs a full-bitmap `draw.Draw` on the UI thread at upload.

The fork also serialises text shaping: `painter.walkString` holds
`runBufferMut` for the whole walk, because the package-level
`HarfbuzzShaper` and the font map's cmap caches are not goroutine-safe.
Upstream shaped a space probe and resolved faces *before* taking the lock,
so a measurement from a background goroutine (e.g. widgets built in
`NewApp` while the mobile driver already renders) could corrupt a concurrent
render — tie-audio crashed at startup on Android with a harfbuzz "index out
of range" panic (`internal/painter/font_concurrent_test.go`, run with
`-race`).

The `Makefile`'s install targets build with `-tags "wayland egl gles gles2"`
when `$WAYLAND_DISPLAY` is set and `$DISPLAY` is not (a "pure Wayland"
session without XWayland — Fyne targets X11 by default, so the Wayland
driver and GLES/EGL need explicit tags there). Passing a bare
`XDG_SESSION_TYPE=wayland` is not enough: XWayland may still serve X11, in
which case the X11 driver stays correct.

---

## Build

```sh
git submodule update --init   # first time only: fetch the Fyne fork
go build ./cmd/imgview        # local viewer
go build ./cmd/tie-view        # tie-backed viewer
go build ./cmd/tie-fm          # twin-panel file manager
go build ./cmd/tie-audio  # tag-driven audio player
go build ./cmd/tie-browser    # scene browser + designer (Risor v3)
go build -tags nompv ./cmd/imgview ./cmd/tie-view ./cmd/tie-fm   # without libmpv (no video)
go test ./...
```

All binaries require CGo (Fyne depends on OpenGL / system graphics). Video
playback and video thumbnails require libmpv (`-lmpv`); the `nompv` build tag
selects a stub implementation in `mpvplayer/mpv_stub.go`. Android builds are
now libmpv-backed too (arm64-v8a) — see `docs/ANDROID.md` and
`third_party/android-libs/` for the vendored cross-compiled libraries and
`build-android.sh` / `bundle-native-libs.sh` for the APK wiring; `mpv.go`
compiles under `!nompv` (not `!android`), with EGL vs GLFW glue split into
`mpvplayer/platform_android.go` / `platform_desktop.go`. The
`migrated_fynedo` build tag is implicit in the vendored Fyne fork.

The Android scripts (`build-android.sh`, `install-android.sh`,
`build-install-android.sh`) cover imgview, tie-view, and tie-audio. The
audio player bundles no native libs (local playback outputs through OpenSL
ES, an Android system library), so
the scripts skip the libmpv vendored-libs check and the bundling step for it
(`needs_mpv` gate in `build-android.sh`) and **always build it with
`-tags nompv`**: tie-audio imports `gallery` (album grid) → `mpvplayer`, and
the stub is what keeps a solo `build-android.sh tie-audio` (the per-app path
`build-install-android.sh` uses) from failing on `mpv/client.h` — and keeps
the APK from linking a libmpv it never ships.

**The APK packager must be the fork's `cmd/fyne`.** `build-android.sh`
builds `third_party/fyne/cmd/fyne` into `.build/fyne` (git-ignored;
`FYNE_CMD=` overrides) and never uses a `fyne` from `$PATH`. `fyne package`
compiles no Java: it writes the precompiled `classes.dex` embedded in
`cmd/fyne/internal/mobile/dex.go` of *the tool you run*. The fork's
`GoNativeActivity.java` adds `setSystemBarsVisible(boolean)`, which
`Window.SetFullScreen` reaches via `canvas_android.go` →
`app.SetSystemBarsVisible` → JNI; an APK packaged with the upstream
`fyne.io/tools` CLI lacks that method in its dex, `android.c` logs
`Fyne: cannot find method setSystemBarsVisible (Z)V` at startup, and every
`SetFullScreen` is a silent no-op (the bars stay visible while the gallery
believes it is fullscreen — the cause of the earlier failed attempts). The
Java hides bars in immersive-sticky mode (`WindowInsetsController` on API
30+, `SYSTEM_UI_FLAG_*` below) and re-applies the hidden state in
`onWindowFocusChanged`. After editing the Java, regenerate the dex with
`cd third_party/fyne/cmd/fyne/internal/mobile && go generate` (needs
`javac`, `ANDROID_HOME` with an API 30+ platform and build-tools ≥ 34; the
gendex picks the highest-numbered ones) and commit `dex.go` with it. See
`docs/ANDROID.md`.

---

## Memory Optimization

The gallery implements several optimizations for fluid performance on mobile and
lower-end devices:

### LRU Tile Cache (`gallery/tilecache.go`)
In-memory thumbnail cache with size limits (1500 desktop, 300 mobile — ~3
pages each, so page-back navigation is served from memory; one page exactly
filled the old 500/150 budget, so any round-trip evicted the whole previous
page). Uses insertion-order LRU eviction. Cache operations are
mutex-protected.

### Off-screen culling (Fyne clip)
`TileLayout.Layout` positions **every** tile on the page each pass; it does not
Hide/Show tiles or track a visible-index set. Off-screen tiles cost nothing to
render because Fyne's GL painter culls any object outside the scroll
container's clip rect (`Paint()` early-returns in
`third_party/fyne/internal/painter/gl/painter.go`; the scroll registers as a
clip via `IsClip` in `internal/driver/util.go`).

**Do not** add a `viewer.scroll.OnScrolled` → `gallery.Refresh()` handler: a
`*fyne.Container.Refresh()` refreshes every child (re-uploading every tile
texture) and, fired per scroll frame, made scrolling choppy. This was the
"virtual scrolling" regression removed after commit `6a83e2f`.

**Do not** call `grid.Refresh()` or `scroll.Refresh()` on hot paths either —
both recursively refresh children and force re-upload of every visible tile
texture. Use `layout.relayoutGrid()` (direct `Layout` + `canvas.Refresh(grid)`)
to reposition tiles, and `scroll.ScrollToOffset(...)` for programmatic
scrolling (fast path, also used by the J/K scroll hotkeys).

### Texture cache lifetime (fork patch)
Off-screen tile textures expire after a cache lifetime and are re-uploaded
when scrolled back into view. The vendored fork makes the default
platform-dependent (`third_party/fyne/internal/cache/lifetime_desktop.go` =
**10 min**, `lifetime_mobile.go` = 1 min for mobile/wasm); the `FYNE_CACHE`
env var still overrides. Trade-off: more VRAM on desktop (~500 MB worst case
for a fully scrolled 500-tile page) in exchange for hitch-free scroll-back.

### Pagination Button
Large "Load Next Page ▼" button appended to `grid.Objects` after all tiles
when `currentPage < maxPages - 1`. Handled specially in `Layout()`: given
full width and fixed height (60px desktop, 80px mobile).

### Pagination links & scroll behavior (`gallery/pagination.go`)
The bottom bar shows **2-6 numbered page links** depending on the grid width
(`paginationSlotCount`), with first/last pages pinned, the current page kept
visible, and hidden middle ranges collapsed into "…" labels (`pageSlots`).
Fyne has no window-resize callback, so a transparent `sizeWatcher` widget
stacked **below** the scroll container (it never intercepts pointer events)
reports grid-width changes and rebuilds the links on window resize. The
reported width is stored as `viewer.gridWidth` and is what `buildPagination`
sizes the links against — **not** `grid.Size()`: the stack layout resizes the
watcher *before* the scroll resizes the grid, so `grid.Size()` is still the
old (or 0x0) value when the links are rebuilt, which collapsed them to the
first/last pair until the next window resize.

- **Page navigation scrolls to the top**: `LoadGallery` always resets the
  scroll offset to 0 (new page, new directory, new tag query).
- **Returning from the single-image view scrolls to the opened tile**:
  `ChangeImage` records `viewer.openedInfo`; `showGallery` switches back to
  that entry's page (it may differ from the page the user left, after
  next/prev navigation) and scrolls the tile into view. When the page must
  be re-placed, the tile's page-relative index is handed to
  `layout.pendingReveal`, which `PlaceTiles` consumes after the new page is
  laid out; on an unchanged page the scroll is computed directly from the
  live tile position.

### Mobile Config Adjustments
`Config.AdjustForMobile()` reduces memory footprint on mobile platforms:
- TileWidth: 300 → 200
- ImagesPerPage: 500 → 100
- Workers: 8 → 4
- TileGap: 5 → 3

Applied automatically in both main programs after `LoadConfig` if
`platform.IsMobile()` is true.

### Image Cleanup
`ChangeImage` opens a placeholder ImageView immediately and downloads/decodes
the photo on a background goroutine (bounded by `imageLoadSem`: 1 on mobile,
2 on desktop), applying the result via `fyne.Do` with an atomic load-token
staleness guard. A bounded LRU of decoded ImageViews is kept for fast
back/forward navigation and across `showGallery()`/gallery changes (5 views on
mobile, 8 on desktop — current + prefetched next + recent previous pictures;
evicted views are released). The next image is prefetched on all platforms,
sequentially after the current load finishes. When loading fails a decode the
greyscale SVG placeholder is shown. `LoadImageToCache` remains the synchronous
compatibility API (used by tests).

The placeholder is `gallery/placeholder.svg` (a neutral house icon), rasterized
once in Go (`oksvg`/`rasterx`) to a shared 400×300 RGBA bitmap used by both
placeholder tiles and the ImageView — not a Fyne SVG widget per tile, whose
size-keyed SVG cache would re-rasterize on every repaint of a varied row.
`setImage` updates the existing `canvas.Image` in place because the widget
renderer caches the object at creation — replacing it would leave the released
blank image on screen.

`tieReader.GetReader` deliberately does **not** retain the downloaded original
bytes (10–25 MB per opened photo); it returns a fresh reader each call.
Thumbnail decoding downscales cached thumbnails to `2*TileWidth` (400px on
mobile) and the thumbnailer bounds concurrent full-original thumbnail decodes
with `genSem` (1 mobile, 2 desktop). `ChangeGallery`/`ChangePage` cancel stale
thumbnail generations (`loadSeq` + `cancelPendingLoads`) instead of calling
`currentlyLoading.Wait()` on the UI thread, which used to freeze the app while
old thumbnails were still downloading.

---

## Gallery layout (`gallery/tilelayout.go`)

### Justified row layout

`TileLayout.Layout` implements a **justified row layout**: tiles are grouped
into rows and scaled so each row fills the full container width with no
horizontal gaps. All tiles in a row share the same height, determined by the
sum of their aspect ratios.

Algorithm (O(n)):

```
currentY = 0
for each row:
    accumulate tiles until (containerWidth - gaps) / sumAspects <= targetH
    rowH = (containerWidth - gaps) / sumAspects
    if last row: cap rowH at targetH
    for each tile in row:
        tileW = (tile.width / tile.height) * rowH
        place at (x, currentY), size (tileW, rowH + extraH)
        x += tileW + gap
    currentY += rowH + extraH + gap
```

Key config: `TileWidth` (default 300 px) is the **target row height**. Larger
values → fewer, taller rows. `TileGap` (default 5 px) is the inter-tile gap.
`extraH = labelHeight()` when filename labels are visible. `labelHeight()` is
the theme's measured text height plus `InnerPadding` (27 px at the default
theme), not a constant: a fixed 22 px box let a zoomed/larger-font name draw
into the next row's tile, so the neighbouring folder thumbnail appeared to
overlap the text.

`tile.width` / `tile.height` are the thumbnail's pixel dimensions, which
preserve the original image's aspect ratio (thumbnails are width-scaled with
`imaging.Resize(w, 0, Lanczos)`). When `ImageInfo.Width / .Height` are
pre-populated (from tie metadata), the placeholder tile uses those instead,
giving the correct aspect ratio from the first layout pass.

### Placeholder tiles and lazy loading

`PlaceTiles` queues a `fyne.Do` that builds the placeholder tiles on the UI
goroutine from the shared rasterized SVG placeholder, **installs** them into
`layout.tiles`/`grid.Objects`, and only **then** sends each `ImageInfo` to the
`imagesToLoad` channel. The install-before-enqueue order is load-bearing: a
worker result can only exist after an enqueue, so the tileUpdater's flush
`fyne.Do` is always queued after the install and its staleness guard matches
the new placeholders. Fyne widgets must only be created on the UI goroutine —
building `Tile`/`canvas.Image`/`Label` objects on the loader workers logged
"Error in Fyne call thread" and could corrupt the driver's concurrent state on
Android. Overlapping placements are serialized by `placeMu` so the last
placement wins deterministically.

`Workers` (default 8 desktop, 4 mobile) goroutines drain the channel and do
only pure work off the UI thread: `GetThumbnail` then `decodeTileImage`
(decode, downscale to `2*TileWidth`, convert to `*image.RGBA`), forwarding
`loadedTile{info, image, seq}` to the `tileUpdater`. A failed load (network
error, truncated blob, decode failure) is re-queued with a per-item budget
(`maxTileLoadAttempts` = 3, tracked in `ImageInfo.loadAttempts`, reset by
`PlaceTiles`) so transient failures don't strand placeholders; after the
budget the placeholder stays (`errNoThumbnail` — e.g. a failed video frame
extraction — skips retries). The `tileUpdater` batches write-backs: one
`fyne.Do` per flush (every ~120 ms trailing or 32 tiles) builds the real
`Tile` widgets on the UI goroutine, caches them, swaps them into
`layout.tiles`/`grid.Objects` and calls `relayoutGrid()` — replacing the old
every-20-images `grid.Refresh()` storm that re-uploaded all textures. Stale
cross-page results are dropped via the sequence and `Info`-pointer guards.
Name/subtitle labels are created lazily on the UI goroutine only when labels
are enabled (`ToggleLabels`), updating the renderer's object list in place.

When the current page is not the last page, `PlaceTiles` adds a large
"Load Next Page ▼" button as the final object in `grid.Objects`. This button
is 60px tall on desktop (80px on mobile) and styled with high importance for
easy tapping.

`tileCache *tileCache` holds an LRU in-memory tile cache keyed by path/hash
(access-order: `get`/`put` touch the entry so visible-page tiles aren't
evicted). Cache hits skip thumbnail decoding entirely. Cache size is limited
to 1500 tiles on desktop and 150 on mobile; eviction and `clear` release the
evicted tile's `Content.Image` immediately so Fyne's expiring renderer cache
cannot retain the RGBA buffer.

### Thumbnail pipeline

**Local (`imgview`):** hash file content (HighwayHash) → check
`~/.cache/imgview/<xx>/<yy>/<zz>/<hash>` → on miss: decode + EXIF-rotate
(JPEG only) → `ScaleImage(decoded, tileWidth*2)` (imaging **Linear** filter,
not Lanczos) → JPEG quality 90 → write cache.

**Remote (`tie-view`):** `tiethumb.Thumbnailer.GetThumbnail` (shared package, used by tie-fm's preview grid too; consulted only for reader-backed entries — local files keep the local pipeline even when a `Thumbnailer` is set) →
1. Check the reader's cached `thumbHash` (pre-populated from query expand, or a `tc.Get` fallback) → `GET filehost/<thumbHash>`
2. On miss: download full blob → decode → scale → encode → `PUT filehost/upload/<thumbHash>` → `Set(imageHash, "thumbnail", thumbHash)` → `Set(imageHash, "dimensions", "WxH")`

Thumbnail width is always `TileWidth * 2` (2× for HiDPI). Height is
aspect-preserved. Directory/archive tiles show the preview image at
`ImageInfo.previewIndex` with a semi-transparent folder icon overlaid
(`dirPreviewThumbnail`), disk-cached under `<hash>d` so the icon never leaks
into the same image's plain thumbnail.

---

## Image dimensions in tie metadata

When tie-view generates a thumbnail it writes:
- `(imageHash, "thumbnail", thumbHash)` — content address of the thumbnail blob
- `(imageHash, "dimensions", "WxH")` — original image pixel dimensions, e.g. `"3840x2160"`

Both relations are fetched in the initial `Query(Expand: true)` call at zero
extra cost. `tieReader.dimensions` holds the raw string; `tieReader.Dimensions()`
parses it and implements `gallery.DimensionProvider`.

`gallery.ReadCustom` checks each `CustomReader` for `DimensionProvider` and
pre-populates `ImageInfo.Width` / `ImageInfo.Height`. `NewImageTile` uses
these when non-zero so placeholder tiles already have correct aspect ratios,
preventing layout reflow as thumbnails load.

---

## Key types

### `gallery.TileLayout` (`gallery/tilelayout.go`)
- Implements `fyne.Layout`
- `tiles []*Tile` — current page, indexed 0…pageSize-1
- `offset int` — index of first tile on this page within `viewer.imageFiles`
- `minHeight float32` — total pixel height of all rows; reported by `MinSize`
- `tileCache *tileCache` — session-scoped LRU in-memory thumbnail cache
- `imagesToLoad chan *ImageInfo` — work queue for loader goroutines
- `results chan loadedTile` — finished tiles from workers; the `tileUpdater` goroutine batches them into one relayout per flush (~120 ms trailing / 32 tiles)

### `gallery.Tile` (`gallery/tilelayout.go`)
- `width, height float32` — thumbnail pixel dims (= original aspect ratio)
- `landscape bool` — `width > height` (kept for informational use; layout uses aspect ratio directly)
- `Content *canvas.Image` — the actual rendered image (`ScaleMode = Fastest`, `FillMode = Contain`)
- `Info *ImageInfo` — metadata and reader

### `gallery.ImageInfo` (`gallery/imageinfo.go`)
- `Width, Height int` — pre-stored original dimensions (0 = unknown, use thumbnail dims)
- `CustomReader CustomReader` — tie or archive reader
- `OnOpen func()` — if non-nil, replaces default image display (used for directories)
- `ThumbnailIsScaled bool` — set when thumbnail is already at tileWidth*2
- `PreviewPaths` / `PreviewReaders` / `previewIndex` — collection & video swipe previews (see "Directory/archive/video tiles: preview swipe")

### `gallery.Gallery` (`gallery/gallery.go`)
- Renamed from `Viewer` in Phase 1 refactoring
- `imageFiles []*ImageInfo` — full list for the current gallery source
- `currentPath string` — absolute path of the currently open directory
- `isFullscreen bool` — tracks fullscreen state; toggled by `ToggleFullscreen()`
- `Thumbnailer Thumbnailer` — if non-nil, used instead of the local disk cache for reader-backed items (CustomReader != nil); plain local files always use the local disk cache
- `OnImageChange func(*ImageInfo)` — called after `ChangeImage`
- `Platform() *Platform` — accessor for mobile vs desktop behavior (Phase 5)
- `HideSidebarToggle` / `HideMenuButton` — drop the bottom bar's side buttons
  for apps that host them elsewhere (tie-audio's compact nav bar);
  `ShowMenuAt(anchor)` opens the ☰ menu from such a button. A single-page
  gallery hides its pagination links, and the whole bottom row when no side
  button remains (`syncBottomRow`, relayout of `mainBorder` only — no
  container Refresh); `BottomBarVisible()` reports it. `Loaded()` reports
  whether `LoadGallery` ran (re-show `Content` without reloading).

### Optional `CustomReader` interfaces (`gallery/gallery.go`)
| Interface | Method | Purpose |
|-----------|--------|---------|
| `Openable` | `Open()` | Directory entries: replaces tap with navigation |
| `VideoFile` | `IsVideo() bool` | Marks entry as video (shows placeholder, caller opens player) |
| `VideoStreamer` | `StreamURL() string` | Returns direct HTTP URL so libmpv streams without downloading |
| `DimensionProvider` | `Dimensions() (w, h int)` | Pre-known image dimensions for stable placeholder layout |
| `DisplayNamer` | `DisplayName() string` | Human-readable name for thumbnail label (fallback: filepath.Base(Path())) |
| `PreviewProvider` | `Previews() ([]CustomReader, error)` | Browsable collection (tie dir/archive): supplies preview readers for the tile thumbnail + swipe cycling; called lazily on loader goroutines |
| `CoverProvider` | `CoverThumbnail()` + `StoreCoverThumbnail([]byte)` | Server-cached cover for a collection tile (tie archive): serves previewIndex 0 without enumerating the collection; the gallery stores a generated first preview as the cover on a miss |

---

## Navigation and fullscreen

### Android back button
Handled in `Gallery.KeyPress` (window-level `SetOnTypedKey` handler). On mobile,
`Hotkey{"Back", showGallery}` is registered during `InitHotkeys`. `TypedKey`
on `ImageView` is intentionally not wired on mobile (suppresses soft keyboard).

### Fullscreen on mobile
`ChangeImage` automatically calls `window.SetFullScreen(true)` on mobile when
opening a single image. `showGallery` calls `window.SetFullScreen(false)` when
returning to the gallery grid. Both are guarded by `viewer.isFullscreen` to
avoid redundant calls.

### Directory navigation (imgview)
`ShowImageDir(path)` wipes `imageFiles`, resets pagination, calls `ReadImageDir`,
`LoadGallery`, then `window.SetContent`. **No history stack exists.** The only
back mechanism is `PathLevelUp` (hotkey), which calls
`ShowImageDir(filepath.Dir(currentPath))`. The Android back button returns to
the gallery view but does not pop a directory stack.

### Directory/archive/video tiles: preview swipe
Directory and archive entries carry `ImageInfo.PreviewPaths` (all images in
the folder / all image members in the archive); tie directories and archive
blobs instead resolve `ImageInfo.PreviewReaders` lazily via the
`PreviewProvider` interface (resolved inside `dirPreviewThumbnail` on a
loader goroutine — except that a `CoverProvider` entry's initial view
(previewIndex 0) prefers its server-cached cover, skipping enumeration
entirely).
Video tiles offer up to `videoPreviewFrames` (10) frame thumbnails spread
across the duration by seek percent (`mpvplayer.ExtractFramePercent`), cached
per frame index (`videoThumbnailCachePath` `-N` suffix; frame 0 keeps the
historic suffix-free name). The tile displays the preview at
`ImageInfo.previewIndex` (folder tiles get a folder-icon badge, video tiles
a play icon). A transparent `dirSwipeOverlay` widget covers only tiles whose
`ImageInfo.HasPreviews()` is true (regular image tiles have no overlay, so
the scroller keeps native drag/fling there): taps forward to the tile,
horizontal drags call `Tile.cyclePreview(±1)` (swipe left = next, right =
previous, wraps around), vertical drags forward to `scroll.ScrollToOffset` so
page scrolling still works when a gesture starts on an overlaid tile.
`cyclePreview` regenerates the thumbnail off-thread and swaps `Content.Image`
in place, invalidating only that tile's texture.

### Gallery hotkeys (default bindings)
- **N**: Toggle filename labels on/off (ToggleFilenames) — **desktop only**
- **J** / **Down**: Scroll down
- **K** / **Up**: Scroll up
- **Backspace**: Navigate to parent directory (PathLevelUp)
- **Q** / **Escape**: Quit (gallery view) or return to gallery (image view)

All hotkeys are configurable in `config.toml` under `[Gallery]` section.

**Routing:** gallery-grid hotkeys (scroll, PathLevelUp, ToggleFilenames) are
registered in `TileLayout.InitHotkeys` — `Gallery.KeyPress` (window-level
`SetOnTypedKey`) dispatches `layout.hotkeys` unconditionally, which is
required because no widget is focused in the gallery grid on desktop.
`viewer.hotkeys` (image-view actions) reach the desktop via the focused
`ImageView.TypedKey` and mobile via window-level dispatch
(`ShouldHandleHotkeysAtWindowLevel`). Registering grid hotkeys on
`viewer.hotkeys` leaves them dead on the desktop gallery view.

### Gallery UI controls
- **☰ Menu button** (bottom-right of the gallery grid; a second floating ☰
  instance overlays the bottom-right of the single-image view): Opens popup
  menu with options
  - Show/Hide filenames
  - Image info (only while a single image is displayed): toggles the
    metadata overlay — filename, path, type, dimensions, byte size, format,
    and a curated EXIF section (camera, exposure, dates). Also bound to the
    **I** key (`[Image] ToggleInfo`, image-view hotkey). Tapping the dimmed
    scrim outside the panel closes it; the overlay follows next/prev
    navigation and closes when returning to the grid.
  - (Future: more options)
- **◀/▶ Toggle** (bottom-left, tie-view only): Show/hide tag sidebar
- **Pagination** (bottom-center): 2-6 elided page links by width (see
  "Pagination links & scroll behavior") and the "Load Next Page" button at
  end of gallery

**Default**: Filename labels are OFF by default (saves ~22px vertical space per row). Use ☰ menu → "Show filenames" to enable.

---

## tie-view navigation model

Directory entries are `tieDirReader` instances implementing `Openable`. Tapping
one calls `browseDir(uid)` → `fsTree.showDirUID(uid, "")` — the virtual
filesystem sidebar tree navigates, not the gallery grid. Both `tieDirReader`
and `tieArchiveReader` also implement `PreviewProvider`, so their tiles show
a content thumbnail (first image inside, folder-badged) and support swipe
cycling; the static `folderIcon` in `cmd/tie-view/folder.go` remains only as
the fallback for empty or unreadable collections.

`tieArchiveReader` additionally implements `CoverProvider`: the tile's
initial view uses the server-cached cover (tie relation `(archiveHash,
"thumbnail", thumbHash)`, riding along with the query's expanded attributes
at zero extra cost) instead of downloading the whole archive blob. On a cover
miss the first member is extracted once (one full download) and uploaded as
the cover via `StoreCoverThumbnail`, so the slow path runs once ever per
archive and is shared by every machine. Full-archive downloads (cover misses
and swipe cycling) are capped at 2 concurrent via `archiveFetchSem` in
`cmd/tie-view/tie.go` — each blob is held in memory for swipe cycling.

Tag-based navigation uses `readFromTie(viewer, tc, include, exclude, "tag", browseDir)`.
The query uses `Expand: true` so thumbnail hashes and image dimensions arrive
inline with no extra round-trips.

**tie: URL argument** (`cmd/tie-view/tieurl.go`): the first positional
argument may be a tie: URL — `tie:<hash>` (also `tie://<hash>` or a bare
64-hex hash) for a single subject, or `tie:/virtual/path`. It replaces the
default startup view: an image opens full-size (one-item gallery), a video
plays, a directory (content hash or DirUID — indistinguishable by shape, so
`tc.Get` + tie-type classify) is browsed via `fsTree.showListing`, an
archive opens on its members. A `tie:/path` **file leaf resolves through
`tc.StatPath` and opens its parent directory's gallery focused on the file**
(`StatInfo.ParentUIDs[0]` → `ReadTieDir` → `showListing(dir, hash)`), so
the directory stays arrow-key navigable; a leaf with no parent listing
falls back to the single-image view. A hash with no triples (`ErrNotFound`,
e.g. a never-imported blob) is still attempted as a plain image. tie-fm's
"tie URL" file associations hand the path form to tie-view
(`Command = "tie-view %f"`, `TieURL = true`).

**Local path argument** (`cmd/tie-view/local.go`): when the first positional
argument is neither a tie: URL nor a bare hash and exists on the local
filesystem, tie-view opens it the way imgview does
(`classifyLocalInput`): a directory becomes the gallery (`ReadImageDir` —
subdirectories and archives browsable, videos playable), an image opens
full-size inside its parent directory's gallery, an archive opens on its
image members; anything else shows an "unsupported file type" dialog. The
tile-tap handler dispatches like imgview's (`ShowArchive` →
`ShowImageArchive`, `InputIsDir` → `ShowImageDir`, video → `openLocalVideo`
playing in place when `CustomReader == nil`, else `openTieVideo`), so local
navigation (tiles, PathLevelUp) works without a tie server. Local images
are thumbnailed through the local disk cache even though tie-view sets a
`Thumbnailer` — the gallery only consults it for reader-backed entries
(`layout.thumbnailer != nil && info.CustomReader != nil` in
`TileLayout.GetThumbnail`) — and the tag panel/quick tag bar stay inert
(the tagger is keyed by content hash; `toggleTagger` returns early on a
local image).

---

## tie-fm preview mode (`cmd/tie-fm/internal/ui/preview.go`)

Each pane's toolbar has a picture-icon button (appended by
`FileManager.InitPreview`, wired in main.go) that swaps the table for an
embedded `gallery.Gallery` grid of the pane's listing: folders (badged,
swipe-cyclable content previews; tapping navigates), images, and videos
(frame thumbnails; tapping plays in-pane via libmpv — `fs.Streamer` URL for
tie, materialized temp copy elsewhere). The toggle is runtime-only; both
panes start in table mode. When the tapped image/video's file type has a
configured association (`Config.AppFor`), the tap instead opens the entry
externally through `FileManager.openEntry` — `tie:<hash>` for associations
with `AppAssoc.TieURL`, a stream URL for `Stream`, a materialized copy
otherwise — so e.g. tie-view becomes the image opener end to end.

- The gallery assumes window ownership (`ChangeImage`/`showGallery`/
  `ChangePage` call `window.SetContent`/`SetTitle`/`SetFullScreen`), so the
  pane is wrapped in `paneWindow`/`paneCanvas` facades: content swaps are
  redirected to the pane's center slot (`fm.content.Objects[0]`), canvas Size
  reports the pane size, popups/overlays/focus pass through, and
  title/fullscreen requests are dropped.
- `entryReader` adapts `fs.Entry` to `gallery.CustomReader` (`Path()` = tie
  content hash when known, so the local disk cache and tie relations are
  shared with tie-view/imgview). `tieFileReader` adds `tiethumb.ThumbReader`
  + `DimensionProvider` (server-cached thumbnails/dimensions; `Dimensions`
  never fetches synchronously — `ReadCustom` type-asserts on the UI
  goroutine). `dirReader` adds `Openable` (navigate) + `PreviewProvider`
  (lazy `List` on a loader goroutine). Image/video detection is by extension
  (`isImageName`): `gallery.IsImageFromPath` sniffs content, which tie/mtp
  URIs cannot do.
- The grid is re-fed (`ReadCustom` + `ChangeGallery`) on every `reload` and
  re-sort; `ShowGrid` first drops any open image/video. Bindings that would
  fight tie-fm (`Quit`, `ShowGallery`, `FullScreen`, `PathLevelUp`,
  `SaveImage`, `RunCmdA`) are cleared from the shared `gallery.Config`;
  window-level keys route to the active pane via `PreviewHandlesKey`
  (Escape: image/video → grid → preview off). `Gallery.ShowGrid` and
  `Gallery.VideoActive` were added to the gallery API for this embedding.
- Both panes share one `tiethumb.Thumbnailer` (main.go); it resolves the tie
  client and filehost per call, so tie config/collection switches (which
  replace the registry's `TieFS`) need no rewiring. `TieFS.Client()` exposes
  the underlying client.
- tie-fm now imports `gallery` → `mpvplayer`: the default build needs libmpv;
  `-tags nompv` builds with placeholder video tiles and no in-pane playback.

---

## tie-fm dir-types (`cmd/tie-fm/internal/fs/`, `ui/filemanager.go`)

tie dir-types (`audio-dir`, `image-dir`, `video-dir`, `document-dir`, or custom
free-form labels — extra `(uid,"tie-type",<label>)` triples on a directory,
managed client-side by `GetDirType`/`SetDirType(s)`) classify a virtual
directory as a media collection (tie-view galleries, tie-audio albums). tie-fm
stamps and edits them:

- **Copy/Move into tie as ▸** (submenus next to the plain "Copy/Move into
  tie") transfers with a chosen label — the four built-ins
  (`fs.BuiltinDirTypes`) plus a "Custom…" prompt. `Operations.CopyAs`/`MoveAs`
  set `Op.DirType`; after a successful import the engine type-asserts the
  destination backend to `fs.DirLabeler` and stamps an `fs.DirLabel` (dir-type
  + display name + tag-date) on the freshly created directory root (directory
  transfers) or the destination directory itself (file transfers, name
  skipped). `TieFS.LabelDir` creates the path when absent, so an empty source
  tree still gets its label; stamping is additive (existing labels preserved),
  and a backend without `DirLabeler` fails the op rather than silently
  dropping the label (a name/tag-date-only label is best-effort and skipped
  instead, so plain copies to non-tie backends keep working).
- **Import metadata parity with `tie import`:** every file imported into tie
  (any copy, not just album imports) goes through `TieFS.importFile`, which
  follows `WriteFileWithProgress` with `writeAudioMetadata` —
  `client.ExtractMediaMetadata` + a batch writing the same
  title/artist/album-artist/album/year/track/duration triples
  `client.ImportFile` writes (non-audio files yield no metadata and no
  write). Directory transfers additionally record the new root's folder name
  (`filename`/`name`) and tag-date via the `DirLabel`, so media apps
  (tie-audio) can title the directory and sort it by import time without
  listing it.
- **Directory type…** (tie directory context menu) shows the current labels
  and edits them as a checkbox set (built-ins + current customs) plus a
  comma-separated custom field, applied via `fs.DirTyper.SetDirTypes`
  (diff-replacing; the structural `directory` marker is preserved
  client-side). The Properties dialog shows a "Dir type" row
  (`StatInfo.DirTypes`, filled from `client.GetDirType` — `Stat`'s own
  TieType collapses multi-valued tie-types and never surfaces labels).
- **Import as albums…** (local entry context menu,
  `ui/albumimport.go`; full user docs: `docs/TIE-FM-ALBUM-IMPORT.md`)
  bulk-imports a local library as albums — every selected local directory
  or file when the right-clicked row is part of a multi-selection
  (`menuSet`; the drag-drop menu offers it when the drag holds only local
  entries), filtered by `albumImportSources` (drops non-local entries,
  duplicates, dirs nested in another selected one, and files covered by a
  selected directory) and scanned one source at a time into one combined
  plan (per-source scan errors reported, other sources' albums kept): a
  directory goes through `client.PlanAlbumImport`, a selected file through
  `planAlbumFile` (`ui/albumfiles.go`) — the file-root plan is converted to
  an explicit one-file import, an album-less track is named after its title
  (or file name) and gets its own `<source>/<release>` folder when the
  template cannot render, and files sharing an album identity/destination
  merge into one album row (`mergeStandaloneGroups`). A form picks the
  dir-type
  (built-ins + custom, default `audio-dir` — it selects the label stamped on
  each album root), a **destination template**, and optional
  **tags** (a `tagselection.NewTagChipSelection` picker seeded from
  `TagStore.ListAllTags`; picked/created tags render as removable chips in a
  row below the search entry, and `OnMinSizeChanged` resizes the form dialog
  as the dropdown/chip row appear), then `client.PlanAlbumImport` runs off the UI goroutine with a
  ScanProgress dialog (network-mounted libraries take minutes to probe), and
  a plan dialog lists one checkbox row per album (title, rendered
  destination, tracks, size, warnings; dest-less groups are fixed
  unchecked). The template field pre-fills from the tie config's
  `ImportDest[dir-type]` (falling back to `/{albumartist}/{year} - {album}`,
  refilled on type change unless hand-edited), is validated on Scan via
  `client.ValidateDestTemplate`, and overrides the config lookup as
  `AlbumPlanOptions.Template` (the same semantics as the CLI's `--dest`; an
  empty field keeps source-path placement). The form's "Remember as default
  for this type" checkbox writes the template back into the tie config's
  `[ImportDest]` (`client.SaveConfig` at `Config.Path()`, or a fresh
  user-config `config.toml` when tie-fm runs on its embedded default), so
  the CLI renders the same layout. Placement below the album root is
  **disc-aware** (tie ≥ v0.5.3): multi-disc albums route each disc'd member
  to `cd<N>/…` and single-disc albums drop disc-like directory levels, keyed
  off DISCNUMBER tags with a fallback to disc-like directory names
  (`CD1`, `Disc 2`); the planner records per-file destinations in
  `AlbumGroup.SubPaths`, and a disc-structured whole-tree group converts to
  an explicit `Files`+`Sidecars`+`SubPaths` import (cover art rides along).
  Confirming enqueues one op per selected group via
  `Operations.ImportAlbum` (from a goroutine — the queue is small and
  feeding it blocks), each album shown as its own progress row; failures are
  per-group (one bad album doesn't abort the batch) and summarized when the
  batch finishes. The ops engine's album path (`fs/ops.go`) imports at
  `g.Dest` **verbatim** (`Op.ExactDest` — not the usual `B.Path/<name>`):
  whole-tree groups mirror their `SourceDir` there, file-list groups
  (`Op.Files` = `g.Files` ∪ `g.Sidecars`) place each file per
  `Op.FileSubPaths` (copied from `g.SubPaths`) or, when absent, into
  `Dest/<rel-below-SourceDir>` via the `Importer` interface with `TotalSize`
  preset from the plan, and archive groups are plain single-file imports
  with no dir-type stamp (the blob carries the audio-archive classification
  itself). The form's tags are applied to every imported file (`Op.Tags`,
  via the `fs.TagImporter` interface — a backend without it fails the op)
  and to the album root (`Op.DirTags`), so the albums appear on tie-audio's
  tag-driven cover wall; the group's aggregated artist/album/year ride the
  `DirLabel` onto the album root
  (`Op.AlbumArtist`/`AlbumTitle`/`AlbumYear`). Archive groups tag only the
  blob — the destination directory stays unlabeled, untagged and without
  aggregates. MusicBrainz matches are keyed by `albumGroupKey` (source dir +
  explicit file list), because one directory can produce several groups
  (tag-split albums, standalone tracks) and `SourceDir` alone would make them
  share a match.

---

## tie-fm copy/move conflicts (`cmd/tie-fm/internal/fs/ops.go`, `ui/conflictdialog.go`)

When a copy/move destination name is already occupied, the ops engine consults
`Operations.ConflictResolver` (wired in main to `ui.NewConflictResolver`), which
blocks the ops goroutine while showing a **Dolphin-style conflict dialog** (the
layout/options of KIO's RenameDialog): the sentence + question, a
Source/Destination comparison (name, size, date) with a verdict line ("The
source is more recent." / size delta / "The files seem identical."), a
"Rename:" row with "Suggest New Name" (`fs.UniqueName`), an "Apply to All"
checkbox on multi-item transfers (directories, file lists), and Skip / Rename /
Overwrite (Write Into for directory merges) / Cancel. Answers map to
`fs.ConflictAction`.

A user action's items are grouped into one `fs.Transfer` (`ops.NewTransfer(len(set))`,
then `tr.Copy`/`tr.Move`/`tr.ImportAlbum`): "Apply to All" (SkipAll/OverwriteAll)
is sticky across **every item of the transfer**, not just the current op, and it
is offered whenever the action carries more than one item (a multi-file
selection included). `Cancel` stops the whole transfer — remaining items never
start, and they settle as `fs.StatusCancelled` with `fs.ErrCancelled` (an
expected outcome; callers like the album-import summary must not report it as a
failure). The ops view's stop button cancels the transfer too. Dialog dismissal
with no button (programmatic Hide, window closing) answers Cancel via
`SetOnClosed`, so the ops goroutine can never be left waiting. Rename requires a
name that actually differs from the existing one (the button stays disabled
otherwise) and re-prompts when the new name is occupied as well (the conflict
check loops). Rename retargets the transfer (`op.renameTo`), and a skipped move
keeps its source. A nil resolver keeps the historic silent-overwrite behaviour.
Local destinations are checked with `os.Stat`, remote ones via a memoized
destination listing. Transfer feeds are enqueued off the UI goroutine: the ops
queue is small and blocks when full, and the conflict dialog needs the UI
goroutine free.

## tie-fm file table rendering (`cmd/tie-fm/internal/widget/tablewidget/`)

The twin-panel table is a paginated `TableWidget` over a `FlexTable`
(widget-mode cells: an icon + name/size/date/tags label per row). Two vendored
Fyne quirks used to leave it blank until the window was resized or the table
scrolled, which made a directory change *sometimes* show nothing:

- `container.Clip` does not `ExtendBaseWidget`, so the `Resize` that precedes
  its renderer is dropped. A recycled cell keeps its size, so replacing its
  content triggers no layout pass and the new label/icon stays 0x0.
  `widgetCellRenderer.Layout`/`Refresh` now lay the content out themselves
  (Refresh calls Layout at the cell size after a content swap), and the
  plain-cell `tableCellRenderer` does the same. Regression tests:
  `render_test.go` (also covers an empty listing and listing→listing swaps).
- A stale scroll offset: the table kept the previous listing's offset, so a
  directory change showed the tail of the new listing, or nothing when the new
  one was shorter. `FlexTable.ScrollToTop` is now called by
  `TableWidget.ResetPage` (directory change), page navigation (prev/next/
  first/last/page entry) and filter edits. Plain `reload()` keeps the offset,
  so a refresh or a finished copy does not jump to the top.

## tie-fm terminal panel & select-all (`internal/ui/terminalpanel.go`, `internal/widget/tablewidget`)

**Ctrl+A** (`ui.SelectAllShortcut`, `KeyModifierShortcutDefault`) is a canvas
shortcut → `TabbedPane.SelectAll` → `FileManager.selectAll` →
`TableWidget.SelectAll` → `FlexTable.SelectAll`. It selects the rows of the
current page (an in-page filter limits it to matching rows; `SelectedRows`
maps back through `RowMapping`), then rebuilds `selectedEntries` and fires the
tag panel, so Ctrl+A feeds the same context-menu/tag actions as a click.
Focused text entries keep Ctrl+A for text selection, and the terminal forwards
it to the shell.

**F4** is a plain function key, so Fyne delivers it to the *focused widget*
rather than the canvas; a canvas shortcut cannot see it. The panel is wired
through every focus owner: `keyTable` in `tablewidget/flextable.go` is a
`widget.Table` subclass whose `TypedKey` calls `FlexTable.OnKey` before the
table's arrow handling (the table is the focused object, not `FlexTable`);
`keyEntry` wrappers do the same for the filter and page entries;
`shortcutEntry.onKey` covers the path and search entries; `terminalWidget` in
`terminalpanel.go` intercepts it before the shell; `mainWin.Canvas().SetOnTypedKey`
covers the no-focus case. `TabbedPane.SetKeyHandler` propagates the main
handler to every current and future tab (`FileManager.SetKeyHandler` →
`table.OnKey`/entry hooks).

`TerminalPanel` wraps `github.com/fyne-io/terminal` in the bottom border:
`container.NewVBox(opsPanel, terminalPanel.View())` under the twin panes. Its
body stacks a transparent 260 px spacer with the terminal (the package's
MinSize is ~2 cells); a header shows the followed directory and a close button,
and the drawer starts hidden. F4 / Menu → "Terminal panel (F4)" / the close
button call `Toggle`; hiding keeps the shell (and scrollback/running commands)
alive, closing the window calls `Close`. A shell that exits hides the drawer
and the next F4 starts a fresh one.

`Follow(path)` is called from `main` on active-pane switches
(`setActive`) and on active-tab navigation (`TabbedPane.SetOnPathChanged`,
whose callback ignores the inactive pane). Only absolute local paths count
(`fs.IsLocal`/`fs.LocalPath`); `tie:`/`mtp:` locations leave the shell where it
is, and the last local directory is used when the drawer is next opened. A
running shell gets `\x15cd -- <single-quoted path>\r` (Ctrl+U clears a
half-typed line; Windows uses PowerShell `cd "…"`), deduped by `shellDir`. The
250 ms `ready` gate after startShell avoids writing during PTY setup; a
directory change in that window is applied when it lands. The shell starts via
`SetStartDir` + `RunLocalShell` with `$SHELL` (terminal's own fallback is bash);
the external "Open in terminal" action still uses `Config.Terminal`.

---

## tie-fm archive extraction (`cmd/tie-fm/internal/fs/extract.go`)

The context menu's **Extract archive to here** (`extractMenuItem`,
`ui/filemanager.go`) appears on archive rows — detected by name
(`fs.IsArchiveName`: zip/cbz/rar/cbr/7z/cb7/tar and compressed tarballs; a
bare `.gz` is not an archive), since tie/mtp entries can't be sniffed
without a download. It covers every archive of the selection when the
clicked row is part of it (`menuSet`; "Extract N archives to here"), and is
withheld from tag-query listings (rows from anywhere — no single "here")
and from remote locations without an `Importer`. Each archive becomes one
`Operations.Extract` op (`OpExtract`) into the pane's current directory:

- A remote archive (tie, mtp) is materialized first; a remote destination
  receives each member staged to a temp file and imported via
  `op.importFile` (so tie extraction gets the normal import triples and
  versioning). Remote→remote works because of the materialize step.
- Two passes over `archives.Extractor` (mholt, streaming — not the
  `fs.FS` view, which re-scans solid tarballs per member): headers only
  (placement + `TotalSize`), then the write.
- Placement (`extractPlan`): a single top-level entry extracts as-is;
  several are wrapped in a folder named after the archive (`archiveStem`
  strips `.tar.gz` etc.). The top-level name is made unique against the
  destination's listing (`uniqueName`: `x (2)`, `a (2).txt`), so nothing is
  overwritten.
- Member paths are sanitized (`cleanMemberPath`: absolute and `..` escapes
  dropped — zip slip); symlinks/devices are skipped. Local extraction is
  pausable and counts bytes written; a remote one counts upload bytes.

---

The tie-view sidebar is an `AppTabs` with **Tags** (below), **Files**
(`tree.go`: the tie virtual filesystem tree — directories as branches, image
files as leaves; selecting a directory shows its images, hidden dirs toggled
via the ☰ menu) and **Settings** (see above). On a phone-width window it is a
slide-over drawer instead of an `HSplit` pane (`viewer.SidebarDrawer`, decided
once at startup from the canvas width — tie-view has no shell that re-composes
on resize); picking a tag or a directory closes it, and the selection is
summarised by the gallery's filter chip row. See "Sidebar drawer" under
"tie-audio compact layout".

**Initial load:** `tc.Get("tags")` returns two relations:
- `"all"` — every tag ever applied in the collection
- `"favorite"` — curated quick-pick tags (falls back to `"all"` if empty)

**On selection change:** `CoTagsForQueryExcludingInput(include, exclude, "")` is
called in a goroutine. The result replaces both the search trie and the
quick-pick list. Clearing the selection restores the original full lists.
`SetFavorites([]string)` is used (not `ClearFavorites` + `AddFavorite` loop)
to avoid a double-refresh bug: `ClearFavorites` triggers `Refresh` with 0 items,
then adding items without another `Refresh` leaves the list visually blank.

**Profile switch:** `reloadTags()` (returned from `makeTagSidebar`) clears
selected tags, clears the trie, clears favorites, then re-runs the
`tc.Get("tags")` fetch. Called as the `onApply` callback from `makeSettingsTab`.

`makeTagSidebar` also receives a `*imageTagger`. Whenever the tag list is
(re-)fetched, `tagger.SetAllTags(allTags)` is called so the image tagger's
search trie stays in sync with the sidebar's list without a second network request.
The reverse direction is wired too: the tagger's `OnTagsAdded` callback (fired
after successful tie writes) lets the sidebar grow its trie and full-list
snapshot without a selection-clearing reload.

**Starring from the sidebar:** the sidebar sets `ts.ShowStars = true`, so its
quick-pick rows and search results carry the same ☆/★ button as the image
tagger. `ts.OnStar` persists via `tc.RegisterFavorite`/`UnregisterFavorite`
(optimistic, rolled back on error) and `setStarred` updates the local
`starred` list, the ☆/★ state (`ts.ToggleStar`), the default quick-pick
view (`applyFavoritesView`: favorites, or every tag while none are starred —
only re-shown when no selection narrows the list) and the tagger
(`tagger.SetFavoriteTags`). The tagger's `OnStarChanged` feeds the same
`setStarred` without a second write, so both star sets stay identical.

---

## Settings tab (`cmd/tie-view/settings.go`)

`makeSettingsTab(tc, onApply, quickEditor)` returns a "Settings" tab holding
an inner `AppTabs`:

- **Connection** — the shared `tieconfig.Editor` (`tieconfig/editor.go`),
  which edits the tie client config's `[Collections.*]` entries as plain TOML
  at `tieConfigPath` (resolved once in `main` via `tieconfig.ResolvePath`; on
  Android this is under `$FILESDIR`, so it survives reinstalls). Picking a
  collection in the dropdown fires `onSelect` (immediate switch, no file
  write); Apply writes the file and fires `onApply`. Both rebind the live
  client via the struct-overwrite pattern (`*tc = *client.NewTieClientFor(...)`),
  which propagates the rebuilt inner client (private fields baked at
  construction) to every existing `*TieClient` pointer without tie module
  changes. tie-view remembers its collection selection in Preferences
  (`tie.collection`); see "Per-app tie collection (profile)" below.
- **Quick tags** — `makeQuickTagEditor` (see "Quick tagging mode").
- **Startup** — `makeStartupTab` chooses what the desktop gallery shows at
  launch (Preferences `startup.page`/`startup.tag`, written on change):
  favorites (the default — images tagged `favorite`, the historical `-tag`
  flag default), latest images (`latestFromTie`: a reverse tie-type query for
  every `image-file`, sorted client-side by tag-date, so untagged imports
  appear), a chosen tag, or a blank gallery. An explicit `-tag` flag
  overrides the configured page for that launch; a tie: URL argument and the
  mobile DCIM view take precedence over the setting.

---

## Per-app tie collection (profile)

The tie config file is shared by all GUI apps and the tie CLI, so its
`DefaultCollection` cannot be per-app — apps that bound it directly kept
clobbering each other's selection. Instead each app stores its own selection
and has its own default profile name, and `tieconfig.AppCollection(cfg,
stored, appDefault)` resolves what to bind at startup: the stored selection
(when it still names an entry) → the app's default entry (when present) →
the file's DefaultCollection.

| App | Selection stored in | Default profile |
|-----|---------------------|-----------------|
| tie-view | Fyne Preferences `tie.collection` | `images` |
| tie-audio | `AppConfig.TieCollection` | `audio` |
| tie-fm | `Config.TieCollection` (Menu → "Select tie collection…") | `files` |

In the shared connection editor, picking a collection in the dropdown switches
the picking app immediately (no tie-file write); only Apply writes the tie
file (setting its `DefaultCollection`, which the tie CLI then follows).

---

## tie-audio playback backends (`cmd/tie-audio/internal/playback/`)

tie-audio plays through a `PlaybackBackend` interface (16 methods: queue ops,
transport, seek/volume, `Status()` polling at 500 ms). Two backends:

- **audio remote** (`remote.go`) — drives a tie-audio-server over HTTP.
- **local** (`local.go`) — tieaudio's `player` engine
  (`github.com/uidbz/tie/tieaudio/player`, the same code tie-audio-server runs:
  gapless queue, boundary-accurate position, linear gain 0–2, pure-Go
  FLAC/MP3/WAV/OGG/Opus decoders) running in-process, outputting through the
  engine's platform sink: PipeWire on Linux, OpenSL ES on Android
  (`player/sink_opensl.go` in the pwplay repo; the sink abstraction is
  `PlayerOptions.Sink`, nil = platform default). Queue entries stay
  `Session.StreamURL(hash)` strings — the engine downloads each track to
  `$TMPDIR` on load and sniffs the format from the filehost's Content-Type —
  so the UI's URL-keyed metadata registry, resolver and playlist saving are
  unchanged. Queue mutations settle synchronously (bounded in-process polls
  of the engine's playlist length) so the UI's optimistic-update contract
  holds; `PlayAlbum` is clear (only when the queue is non-empty — an empty one
  matches the settle wait instantly, so a queued clear could land after the
  adds and wipe them) → settle-to-empty → add → settle-to-exactly-the
  new-urls → Play (settling between phases is what makes the clear safe; the
  old append-then-trim-front dance made the engine reload — full download —
  every old track whose removal displaced the current index). `localBackend.Close()`
  (io.Closer) shuts the engine down; `player.SetBackend` swaps backends live on
  settings Save.

**Volume is a level, not gain:** the backends (and pwplay's REST API) take
linear gain 0–2, but every UI control — the sliders (`newVolumeSlider`,
range 0…1), the `VolumeUp`/`VolumeDown` hotkeys (±0.1 level), MPRIS
`Volume` — works in a perceptual *level* 0…1 on PipeWire/pavucontrol's
cubic curve (gain = level³, `volumeLevel`/`volumeGain` in `transport.go`,
backed by `pwplay/client.GainToLevel`/`LevelToGain`), capped at unity gain.
`player.volume`, `pendVol` and `transportState.volume` are levels;
conversion happens only at the backend boundary. The old linear 0–2 slider
put unity gain at its middle, so 10–20 % on it sounded like ~80 % elsewhere,
and its upper half clipped. The Android duck (×0.35) still scales raw gain.

**Shutdown never blocks:** the window's `SetOnClosed` runs on the UI
goroutine and bounds the MPRIS and backend `Close` calls with `closeWithin`
(2 s each, then exit anyway), and `main.forceExitOnSignal` exits 3 s after
SIGINT/SIGTERM (immediately on a second one). Fyne's own handler only
queues `Quit` onto the UI goroutine, so a blocked UI goroutine used to make
Ctrl+C a no-op — tie-audio hung like that when the engine's `Close` waited
on a decoder spinning on its full ring while paused (fixed in pwplay).

Selection: `AppConfig.Backend` = `pwplay` | `local` (Settings → "playback"
select); empty = platform default — **local on Android, pwplay elsewhere**
(`config.DefaultBackend`, FILESDIR probe). `Session.BackendErr` records a
failed local construction (falls back to remote; surfaced as a dialog at
startup and on settings save).

**Desktop build note:** the local backend links `libpipewire-0.3` (build-time
headers via pkg-config; runtime `.so`), so desktop tie-audio now needs
PipeWire dev packages installed to build — same toolchain as pwplay itself.

**Android media session** (`internal/ui/mediabridge.go`): a permanent
`transportView` feeding the fork's `MediaSessionDriver` API
(`fyne.io/fyne/v2/driver/mobile`, Android-only; the type assertion fails
elsewhere). It pushes metadata/state/artwork to the foreground-service
notification + lock screen and owns the audio-focus policy (transient loss →
pause + resume on gain, duck → volume ×0.35 + restore, permanent loss →
pause, becoming-noisy → pause). Enabled only while the local backend is
active. The Java side (`PlaybackService` in the fork's dex), the JNI glue
and tie-audio's custom `AndroidManifest.xml` are documented in
docs/ANDROID.md ("tie-audio local playback").

**Engine notes (pwplay `player`):** the sink always runs at the current
track's native rate and channel count — it is reopened at each format change
(after the previous track's buffered tail drains on a gapless advance, so a
short gap only there; immediately on next/prev/goto), and position/duration
use each track's own rate. Formats are FLAC/MP3/WAV/OGG/Opus only (no
AAC/M4A/ALAC). The decoder loop never blocks on a full ring (it keeps the
leftover samples for its next pass), so `Close` and every queue command are
served promptly while paused.

---

## tie-audio sidebar & settings (`cmd/tie-audio/internal/ui/`)

The browse sidebar is an `AppTabs` (bar at the bottom) with **Tags / Files /
Settings** tabs, mirroring tie-view's sidebar.

- **Tags** mirrors tie-view's tag-sidebar semantics: `ShowStars = true`, the
  quick-pick list shows the starred `("tags","favorite")` tags (falling back
  to every tag while none are starred, labeled "All tags" / "Favorites"),
  ☆/★ toggles persist via `RegisterFavorite`/`UnregisterFavorite`
  (optimistic, rolled back on error), and co-tag refinement narrows the list
  on selection. Both tag relations arrive in one `tc.Get("tags")` fetch
  (`Session.TagSets`). The whole `TagSelection` sits in a
  `container.NewVScroll` so a large tag count doesn't inflate the window's
  minimum size.
- **Files** (`fstree.go`) is the tie virtual filesystem tree, an audio
  variant of tie-view's `tree.go`: directories are branches, audio files
  (media-type `audio/*` or tie-type audio-file) are leaves. Selecting a
  directory replaces the cover wall with its subdirectories as album tiles
  (titles from the subdir's own album/name triple, else the folder name)
  followed by its standalone tracks as single-track albums; selecting a file
  opens it as a single-track album. Successful listings are cached per
  session and failures too (a dead server would otherwise be re-queried per
  tree layout pass) — but an *unmapped* path (no DirUID yet) is deliberately
  not cached, so a directory imported there later appears on the next read.
  The ☰ menu's "Reload albums" (`browsePage.reloadWall`) re-runs whatever
  the wall currently shows — a directory listing is re-read from the server
  (`fsTree.reload`, dropping the tree's cached listings), the latest-albums
  page re-queries, a tag wall re-runs the selection's query — and drops the
  decoded-cover cache, so albums (or artwork) imported while tie-audio runs
  (e.g. via tie-fm) appear without an app restart. The same reload is bound
  to pull-to-refresh on the grid (`gallery.OnPullRefresh`) and the wall
  table's Reload button; while an album track list is open it re-fetches
  that album in place instead. A collection switch likewise resets the tree
  cache (`fsTree.reset`). Hidden directories (leading `.`) are toggled via
  the gallery ☰ menu (matching tie-view).
- **Settings** is built by the App shell (`buildSettingsTab`) and appended
  to the same `AppTabs` **in the regular layout only** — in the compact layout
  the nav bar has its own Settings destination, so `browsePage.syncSettingsTab`
  drops the tab from the drawer (Tags / Files only), which also keeps the
  content object — reused full-screen by the settings view — to a single
  on-screen parent. The page has no Back button (sidebar tab / nav bar /
  system Back cover it). The page is a nested
  border (app form on top, connection editor as the center) — a VBox would
  collapse the scroll-wrapped editor to its small scroll minimum, and border
  sections size to their own MinSize even on narrow mobile windows.
  tie-audio's own `config.Save` writes back to the path `Load` resolved
  (`$FILESDIR` on Android), never re-deriving it via `os.UserConfigDir`
  (which fails on Android — no `$HOME`/`$XDG_CONFIG_HOME` — surfacing an
  "xdg" error on every settings save).

The settings page shares `tieconfig.Editor` with tie-view and applies a
collection switch the same way: picking a collection in the dropdown calls
`Session.SetCollection` (and Apply calls `Session.SetTieConfig`), which
overwrite `*session.Tie` in place with `NewTieClientFor(...)` (the
struct-overwrite pattern), so every existing `*TieClient` holder — browse
page, queue page — sees the new collection. The selection persists as
`AppConfig.TieCollection` (default profile `audio`; see "Per-app tie
collection (profile)" above). The sidebar then reloads its tags (selection
cleared) and `clearAlbums` empties the wall in the background, so stale
albums from the prior collection can neither display nor be opened; the user
stays on the settings page (no `ChangeGallery`).

**Startup page:** the app form's "startup page"/"startup tag" items
(`AppConfig.StartupPage`/`StartupTag`, settings.go) choose what the cover
wall shows at launch and after a collection switch
(`browsePage.applyStartupPage`): the Home page (`StartupHome` = "", the
default; see "tie-audio Home page"), blank (`StartupBlank`), latest albums
(`Session.LatestAlbums` — every audio-dir and audio-archive merged, sorted
by `added-at`, falling back to tag-date, so untagged tie-fm imports appear;
playlists excluded), favorites (the `favorite`
tag), playlists (the reserved `playlist` tag), or a chosen tag. Tag-based
pages select their tag in the sidebar via `SetSelected` (no
`OnSelectedChanged`, and no co-tag refinement — the full tag list stays
until the user changes the selection).

**Empty selection = latest albums:** a tag selection with no *included*
tag (cleared, or exclude-only) feeds the wall with the latest albums instead
of an empty query result (`OnSelectedChanged` → `refreshLatest`, which
applies the selection's excluded tags client-side via
`Session.LatestAlbumsExcluding`). The ☰ menu's "Latest albums"
(`browsePage.showLatest`) clears the selection and gets there from any
wall, including a Files directory listing.

**Compact vs regular layout:** see "tie-audio compact layout" below — on a
phone-width window the sidebar becomes a slide-over drawer, the queue an
album-grouped list, and the transport a mini bar plus a full-screen Now
Playing page. `App.showBrowseView` is the shared back target;
`shellWindow.SetBottom` swaps the pinned bottom bar without touching the
window content.

---

## tie-audio browse wall table view (`cmd/tie-audio/internal/ui/walltable.go`)

The browse wall can render its albums two ways, and the user chooses between
them: the cover grid (default) or a sortable **table** listing the same
albums. The toggle is the gallery ☰ menu's "Table view" item (cover mode) and
the table's own "Cover view" button in its top button row; the choice
persists as `AppConfig.BrowseView` (`covers` | `table`, preserved across
settings saves like the column sets).

- **One listing, two renderings.** Every wall feed (tag query, latest,
  directory listing, clear) records its `[]data.Album` on the browse page via
  `setWallAlbums` (feed goroutines hand off with `fyne.Do`), then calls
  `showWall`, which routes to `viewer.ChangeGallery()` (covers) or
  `showWallTable()` (table). `showBrowse` is view-aware the same way, so Back
  from an open album returns to the active rendering; a layout-mode switch
  keeps it too (`showCurrentView` → `showBrowse`).
- **The table** (`wallTable`, mirroring `trackTable` on the shared
  `tablewidget`): columns `cover`/`title`/`artist`/`year`/`kind`
  (`allWallColumns`; compact layout uses `compactWallColumns` = cover, title,
  artist with no Columns dialog, like the album view). The Columns dialog
  (regular layout) persists to `AppConfig.WallColumns`. Header-click sorting
  re-sorts the table's own album slice via the FlexTable `OnSort` hook and is
  re-applied when a fresh listing arrives, so a reload keeps the order.
  A row tap opens the album (`openAlbum`); a secondary tap opens the same
  Play/Add-to-playlist popup as a cover tile (`showAlbumMenu`, which now
  takes any `fyne.CanvasObject` for positioning).
- **Row/cell consistency:** the Art column's cell *text* is the album UID and
  cells render via `FlexTable.CellText(col, row)` (the cover cell reads the
  UID back from it), so the TableWidget's in-page filter, its pagination
  (1000/page) and sorting can never desync a displayed cell from its album.
  Activation maps display rows back with `albumAt` (`table.Offset + row`,
  already filter-translated by the TableWidget).
- **View composition** (`wallTableRoot`): in the regular layout the sidebar
  is re-parented into the table's own `HSplit` (the gallery's tree is
  off-screen; only one tree is ever attached to the canvas). In the compact
  layout the table gets a locally built `gallery.FilterChipRow` above it and
  the gallery's sidebar drawer is stacked over it via the new
  `Gallery.DrawerObject()` accessor, so `OpenSidebar`/`CloseSidebar`/
  `SidebarOpen` (and the Back-key unwind) work unchanged over the table.
  `gallery.FilterChipRow` is the exported renderer `SetFilterChips` now
  shares. The table view has no cover→queue drag and no gallery swipe
  overlay; its top row carries a Reload button (no pull-to-refresh), and in
  the compact layout a right-edge strip swipes on to the playlist.
- Tests: `walltable_test.go` (columns, cell values, sort, offset mapping,
  re-sort on re-feed) and `walltable_smoke_test.go` (live integration against
  the tie test-env — skips when it is down, self-seeds two fixture albums
  tagged `smoketest` on first run — driving the full App through feed, sort,
  open, back and both toggle directions).

---

## tie-audio tag explorer (`cmd/tie-audio/internal/ui/tagexplorer.go`, `tagcloud.go`; `data/tagindex.go`)

The **Tags** desktop view is a tag-first workspace: a count-scaled tag cloud
(or a virtualized list) on the left and a live result pane on the right. The
cloud size uses a sqrt curve over album counts; favourites carry a ★, included
tags a green wash and excluded tags a red wash. The list is the large-library
and touch-friendly rendering (compact defaults to it), with album count,
last-added age and a star toggle per row.

- **One index, instant filtering.** `Session.LoadTagIndex` fetches the album
  listing plus the tag registry/favorites once, then `BuildTagIndex` builds
  `TagStat`s (album counts, newest-album time, per-album tag sets). The explorer
  never queries once per tag: clicking a tag toggles it into the include
  filter and `MatchingAlbums`/`CountMatching` filter locally. A TTL
  (`tagIndexMaxAge`) refreshes on a later visit; the refresh button reloads
  immediately; a collection switch calls `tagExplorer.reset`.
- **The workspace.** The filter stack is the whole search: include chips and
  `−` exclude chips are removable; `Show albums` mirrors the pair into the
  sidebar via `TagSelection.SetSelectedFiltered` and hands them to the wall's
  existing `refreshAlbums` (or `refreshLatest` for exclude-only). Related tags
  are ranked by how many albums remain after adding them (`Refinements`), and
  each row has an exclude action. The detail pane shows the matching albums'
  cover strip, counts/tracks/duration/year range, and opens albums in place.
  `Shuffle` plays a random matching album; `Surprise me` jumps to a random
  tag. The whole explorer is a workspace: the sidebar selection seeds it once;
  after that `Show albums`/`Cover view` are the explicit ways back.
- **Integration.** `BrowseTags` is persisted in `AppConfig.BrowseView` and
  desktop-only (like Now Playing). The compact layout opens the same page
  transiently from Home's Tags button, the tag drawer's "Explore all tags" and
  the ☰ menu; Back unwinds detail → filter → wall. `tagExplorerOpen` extends
  the App's Back handler and edge swipe, and the nav bar highlights Tags while
  the page is open. The tag search hides the wall's album search bar (the two
  scopes would otherwise stack). Sort and cloud/list preferences persist in
  `AppConfig.TagExplorerSort`/`TagExplorerView`.
- **Scope note.** Counts are album-level tags (the standard tie album import
  tags the album directory and its tracks); a tag applied only to individual
  tracks still works through the wall's normal tag query but is not counted as
  an album tag here.
- Tests: `tagindex_test.go` (counts/dedupe, include/exclude intersection,
  refinement remaining counts, summary), `tagexplorer_test.go` (facets, search,
  compact back, apply-to-wall, star hook, cloud sizing) and
  `tagexplorer_smoke_test.go` (live test-env feed through index, album round
  trip, and Show albums). `site_capture_test.go` renders the cloud, a filtered
  result, list mode and both compact pages.

---

## tie-audio compact layout (`cmd/tie-audio/internal/ui/app.go`, `layout.go`)

The shell renders one of two layouts. On desktop the choice follows the
window width (a narrow window is not forced compact); on touch devices
"auto" always picks the **compact** layout, including landscape, because a
phone rotated sideways is still a phone and the desktop split layout puts
finger-sized controls into cramped panes. The Now Playing page adapts to the
wide shape itself (cover left, controls right). An explicit layout preference
still wins on either kind of device:

| | regular (desktop, or pinned by the user) | compact (phone/tablet, portrait or landscape) |
|---|---|---|
| Tags/Files sidebar | `HSplit` pane inside the gallery | slide-over **drawer** over the grid + filter chip row |
| Playlist | `trackTable` in a permanent right-hand `HSplit` pane, grouped by album headers | full-screen **album-grouped list** (`queueList`) |
| Album track list | persisted column set + Columns dialog | fixed `compactAlbumColumns` (track no / title / duration) |
| Transport | `regularBar` (one row, both sliders, "3 / 42" queue position; cover click scrolls the queue pane to the playing track) | `miniBar` (cover + controls, track line, always-visible volume row) → full-screen `nowPlayingPage` |
| Bottom nav | — | persistent `navBar` (Home / Albums / Tags / Playlist / Settings / ☰) on **every** view |

- **Desktop view tabs** (`ui/viewtabs.go`, `ui/viewmode.go`,
  `ui/nowplayingdesktop.go`, `ui/tagexplorer.go`): the browse wall has
  Covers / Table / Tags / Now Playing buttons above the content. The choice
  persists in `AppConfig.BrowseView`
  (`covers`/`table`/`tags`/`nowplaying`); the gallery ☰ menu carries the same
  switches (Covers/Table/Tags on compact, where Now Playing is the mini bar's
  full-screen page), and the Home header offers All albums and Tags. Now
  Playing is a large current-track cover plus title/subtitle, registered as a
  player view; controls stay on the regular transport bar. `shellWindow.decorate` wraps the main pane (not the
  queue pane) so gallery-initiated `SetContent` calls keep the tabs;
  queue/settings/compact Now Playing clear it. Tags is a desktop view like Now
  Playing; compact reaches the same page transiently from Home, the tag
  drawer's "Explore all tags" button and the ☰ menu.
- **Now Playing landscape** (`nowplaying.go`): a custom layout stacks cover
  above controls in portrait; in landscape it shows the cover + controls on the
  left and the album-grouped playlist on the right, with the transport controls
  still on the page. See "Compact Now Playing landscape" below.

- **Bottom panel** (`App.applyBottomBar`, `navbar.go`): every compact view
  pins mini bar + nav bar on one shared `panelBackground`; Now Playing (its
  own full-size controls) pins the nav bar alone. The `navBar` is a
  transportView (Playlist badge = queue length) and highlights the view's
  tab (`App.currentTab`: an open album counts as Albums, the open drawer as
  Tags, Now Playing as none) with a primary-colored indicator line. Albums →
  `navAlbums` (closes drawer/album, back to the wall); Tags → `navTags`
  (drawer on its Tags page, toggles); ☰ → the gallery menu via
  `Gallery.ShowMenuAt` (enabled only on the albums views; greyed, not hidden,
  elsewhere so the tabs never shift). The nav replaces the gallery's own
  drawer button and ☰ (`browsePage.setGalleryChrome` sets
  `Gallery.HideSidebarToggle`/`HideMenuButton`), so the gallery bar shrinks
  to its page links and disappears on a single-page wall.
- **Mini bar cover:** a tap on the cover opens the playlist scrolled to the
  playing track (`queuePage.revealCurrentSoon`: reveals again after the
  async status refresh, since the rows may be stale at tap time) — or Now
  Playing when the playlist is already shown (`App.onMiniCover`). The rest
  of the strip (tap or swipe up) opens Now Playing.
- **Returning to the wall keeps its scroll position:** `browsePage.showBrowse`
  re-shows `viewer.Content` instead of `ChangeGallery` (which reloads every
  tile and scrolls to the top) unless the contents were swapped behind its
  back (`wallStale`, set by `clearAlbums`) or the gallery was never loaded.
  Feeds still call `showWall` directly.
- **Open album view:** the playing track's row gets a ▶ indicator column and
  a "Now playing: …" chip under the header (`albumNowPlaying`, a
  transportView that refreshes only on track change); the chip opens Now
  Playing (compact) or scrolls to the row (regular).

- `gallery.Platform.CompactLayout(width)` is the gallery library's width
  heuristic (`width <= 0` counts as compact on mobile: the canvas has not been
  laid out yet, and guessing the split layout for a phone shows it for one
  frame). `CompactWidth` is **1000** dp. tie-audio's `ui.compactForWidth`
  keeps all touch devices compact regardless of orientation; desktop windows
  are never compact under `auto`.
- The heuristic is only the default: `AppConfig.Layout`
  (`auto`/`compact`/`regular`, Settings → "layout") pins the mode, because
  width cannot classify a tablet (the same device is ~800dp portrait and
  ~1280dp landscape, dp varies by density bucket, and whether a 10" screen
  *should* show panes is taste). `ui.compactForWidth(pref, platform, width)`
  is the single decision point; `App.refreshLayoutInfo` shows the mode in use,
  what auto would pick, and the measured width — otherwise the user has no way
  to see why the layout looks the way it does. `gallery.NewPlatformFor(bool)`
  builds a Platform with a chosen device type (tests, and callers that know).
- `widthWatcher` (`ui/layout.go`, the same `Resize`-override trick as
  `gallery.sizeWatcher`) is stacked into **every** `shellWindow.wrap`, so a
  rotation or window resize reaches `App.onWidth` → `App.setCompact`. The
  rebuild is deferred through `fyne.Do` because `onWidth` runs inside a layout
  pass. Views keep their state; only the containers around them are rebuilt
  (`queuePage.setCompact`, `browsePage.setCompact`, `applyBottomBar`,
  `showCurrentView`). `shellWindow.dropSplit` remembers the divider offset so a
  compact excursion doesn't reset it.
- **Back key:** `App.syncBackHandler` installs the window-level
  `SetOnTypedKey` handler *only* while it has work to do: something to unwind
  (drawer open, or a view other than the cover wall), or the configured
  desktop hotkeys. With no handler set, Fyne's mobile driver routes Back to
  `GoBack()` (leave the app) — capturing it unconditionally would make
  tie-audio impossible to exit. Gallery hotkeys are deliberately not
  dispatched (their defaults include Quit). Drawer state changes arrive via
  `gallery.Gallery.OnSidebarToggled`, which also fires on a scrim dismiss.
- **Desktop hotkeys** (`ui/hotkeys.go`): the app config's `[Hotkeys]` table
  binds playback actions to Fyne key names — `PlayPause`, `Stop`, `Next`,
  `Previous`, `SeekForward`/`SeekBackward` (±10 s), `VolumeUp`/`VolumeDown`
  (±10 % volume level, see "Volume is a level"). Defaults: Space, X, N, P, Right, Left, `=`, `-`. The table merges
  over the defaults per action (`config.ResolveHotkeys`): an unmentioned
  action keeps its default, an empty list unbinds it, unknown actions are
  ignored. Desktop only (`initHotkeys` returns early on mobile); the
  bindings drive the shared `player`, so they fire from every view, and a
  focused text entry consumes keys first, so Space is safe while typing.
  `App.keyPress` handles the Back/Escape unwind first, then dispatches
  hotkeys.
- Swipes: left on the wall → playlist, right → open the drawer (compact),
  left across the open drawer (panel or scrim) → back to the wall,
  pull down at the top of the wall → reload its feed
  (`gallery.OnPullRefresh`), swipe up on the mini bar → Now Playing, swipe
  down over its cover → back. The other full-screen views get edge strips
  from the shell (`App.edgeOverlay`, evaluated on every `shellWindow.wrap`
  because the gallery and album view push content without telling the App):
  album view left edge → wall; playlist left edge → wall, right edge →
  settings; settings left edge → playlist; wall table right edge → playlist
  (`swipe.go`, `newEdgeSwipe`/`newEdgeSwipeLeft`). The cover grid has none —
  the gallery's own swipe overlay pages from there, and a left strip would
  cover the drawer panel.

### Transport: one controller, three views (`transport.go`, `transportview.go`, `nowplaying.go`)

`player` is the controller (poll loop, URL→Track registry, repeat, pending
seek/volume guards) and holds **no widgets**. Each view (`regularBar`,
`miniBar`, `nowPlayingPage`) builds its own widgets — Fyne objects cannot have
two parents — and receives a `transportState` per poll via `transportView`.
All views stay registered whether on screen or not, so navigating never loses
or double-applies playback state.

The transport buttons (play/pause, prev, next, stop) are the shared
`transportButton` widget (`transportbutton.go`): a round icon button whose
primary style is a filled primary-color disc with a contrasting
(`ColorNameForegroundOnPrimary`) icon — play/pause — and whose flat style is
a bare themed icon that gains a translucent disc on hover (desktop) and while
pressed. Taps get a short ripple fade (`pressFade` + a `fyne.Animation`),
mirroring the standard button's tap animation. `applyPlayIcon` flips the
play/pause icon via `transportButton.SetIcon`.

Sliders are built by `player.newSeekSlider` / `newVolumeSlider`, **not** by the
views: the `applying` / `pendSeek` / `pendVol` echo guards have to be shared.
`apply` sets `applying` once around every view's `SetValue`, so a poll pushing
server state into three views cannot echo back a `Seek` (each `Seek` clears
pwplay's ring buffer — an echo is audible).

`nowPlayingPage` exists because a phone-width bar cannot hold a usable seek
slider *and* the metadata: there both sliders span the full window width, with
the seek times *under* the slider rather than beside it. The `miniBar` has
three rows: a 56 px cover beside prev / play / next / stop (`miniBarButton`
48 / `miniBarPlay` 60 — a notch below the Now Playing sizes, to pay for the
volume row), a one-line "title · artist" label (hidden while nothing plays),
and the volume slider, **always visible**. The track line is a plain Label in
a VBox, which gets the full row width: an ellipsis-truncated Label only
collapses to "…" when a Center/HBox sizes it to its MinSize (why the bar once
showed two rows of dots). The seek slider stays Now-Playing-only.

Player actions shared by views, hotkeys and MPRIS go through `player`
helpers (`play`/`pause`/`togglePlay`/`stop`/`next`/`previous`/`seekTo`/
`setVolume`), which read the backend under the lock (`SetBackend` may swap
it). `transportState` also carries `trackHash`/`albumUID`,
`queueLen`/`queueIndex` and `stopped`.

### Desktop system-wide control: MPRIS (`internal/mpris`, `ui/mprisbridge.go`)

On the desktop (`!IsMobile()`) tie-audio publishes the player on the D-Bus
session bus as an MPRIS 2 player, bus name `org.mpris.MediaPlayer2.tie_audio`
(a second instance takes `….instance<pid>`), so media keys, `playerctl`,
status bars (waybar `mpris`), KDE Connect and window-manager bindings reach
it. `mprisBridge` is a transportView feeding `mpris.Server.Update`
(PropertiesChanged only for changed properties; Position is never signalled,
a >3 s jump on the same track emits `Seeked`); covers are written to
`$XDG_RUNTIME_DIR/tie-audio-<pid>-cover-<n>.png` for `mpris:artUrl`. It drives
whichever backend is active (remote pwplay too). Methods: PlayPause/Play/
Pause/Stop/Next/Previous/Seek/SetPosition, Volume is writable, Raise/Quit;
LoopStatus/Shuffle/Rate are read-only. The package is Fyne-free and
Linux-only (`linux && !android`; `mpris_other.go` stubs return
`ErrUnsupported`); `mpris_linux_test.go` runs against a private
`dbus-daemon`. `ui.enableMPRIS` is switched off by the ui tests so building an
App never claims a name on the developer's bus.

Client mode: `tie-audio -control play-pause|play|pause|stop|next|previous`
sends the action to the running instance over MPRIS and exits (no window, no
playerctl needed; exit 1 when none runs). sway:

```
bindsym XF86AudioPlay  exec tie-audio -control play-pause
bindsym XF86AudioNext  exec tie-audio -control next
bindsym XF86AudioPrev  exec tie-audio -control previous
# or: exec playerctl --player=tie_audio play-pause
```

### Album artwork (`covers.go`)

`coverStore` caches **decoded** album art keyed by album UID, shared by the
cover wall's `coverThumbnailer`, the queue's album header rows, the grouped
list's headers, the mini bar and the Now Playing page. Covers are downscaled
to `coverMaxEdge` (512) and the cache is bounded (`coverLimit` = 120, insertion
-order eviction) — decoded RGBA is ~1 MB each.

- `Lookup` is the non-blocking cache peek; `Request` resolves off the UI
  goroutine and calls back **on** it (synchronously on a hit, so table/list
  cells paint without flicker); `Get` blocks and is for the gallery's
  thumbnail workers. Concurrent asks for one album coalesce (`inflight`).
- A **coverless** album is cached as a nil image (`data.ErrNoCover`) so it is
  never re-probed; a **fetch failure** is *not* cached, so a cover that was
  merely unreachable is retried.
- `coverCell` (table cell / list row) records the album UID it is showing and
  drops a late result if the cell has been recycled — the same hazard that
  forces the queue's play indicator to be a label rather than an icon.
- Resolution: `Session.CoverBytesForUID(uid)` → the album's own `thumbnail`
  relation, else its `cover` relation, else `client.ResolveCover`. The shared
  tie resolver ranks root and `artwork/`/`covers/`/`scans/` images, conservatively
  looks one parent level up for disc/subfolder albums, probes the first tracks
  for embedded pictures, and extracts zip archive covers with HTTP range reads.
  Back/cd/booklet scans are low-confidence last resorts. The chosen source is
  recorded as `(uid, cover, <imageHash>)`; this session still downscales it to
  the 512 px `thumbnail`. A collection switch clears the store and re-points
  its session (`settings.go`).

`data.Track.AlbumUID` is what artwork and grouping key off: `TrackForHash`
takes it from the track's `parent` edges, `AlbumTracks` overrides it with
the album being listed, and the **playlist** path (`playlistTracks`, one
Expand for all tracks) excludes the playlist's own UID and lifts a disc
folder to its album (`discFolderAlbum`) — legacy playlists parented every
track they listed, and grouping by them would collapse a mixed playlist into
one album with one cover.

### Compact playlist (`queuelist.go`)

`buildQueueRows` groups the queue into album headers followed by their tracks
by **consecutive** runs of `AlbumUID` (falling back to the `Album` tag, then
one "Unknown album" run), so the same album at two positions is two groups —
what the user sees and reorders. Header rows carry `groupStart`/`groupCount`
so album-level actions address the block directly. The same row model backs
the **desktop** playlist table (see below).

- tap a track → `playRow` (Goto + a Play when the server still isn't playing:
  pwplay's Goto clears `stopped` but not `paused`, so a bare Goto on a paused
  player loaded the track without resuming); long-press (`TappedSecondary` on
  mobile) → Play / Remove track / Move up / Move down; header ⋮ or
  long-press → Play album / Remove album / Move album up / down (block moves
  reuse `reorderSelection`+`reorderMoves`).
- Reordering uses a `≡` drag handle only: a drag starting anywhere on the row
  is the same gesture as the list's own scrolling. `queueDragHandle` converts
  travelled pixels to queue positions via the fixed track-row height and shows
  a ghost label; `queuePage.setDragging` suppresses poll rebuilds mid-gesture.
- Removal needs `playback.PlaybackBackend.Remove(index)` (pwplay
  `RemoveTrack`); `queuePage.removeRange` deletes back-to-front because each
  backend removal reindexes the entries after it.

`rebuildTracks` feeds **both** the table and the list regardless of which is on
screen, so a layout switch shows a populated view immediately.

### Desktop playlist table (`albumtable.go`, `queuetitlecell.go`)

The regular layout's `trackTable` runs in **grouped mode**: the same
`buildQueueRows` model as the compact list, so consecutive same-album runs
get a two-row-tall header row (72 px, via a new `FlexTable.SetRowHeight`
wrapper — `widget.Table` has no reset-to-template, so 0 recomputes it) with
the cover, album name and artist·year·count line. There is no per-track Art
column: `defaultQueueColumns` is both the queue's default and its available
set (`trackTableOpts.availableCols`), so the Columns dialog can't resurrect
it and a persisted `cover` key is dropped on load. Details:

- The title column's cell is a `queueTitleCell` — one widget that renders
  either a track title or the album header, so a recycled cell never needs
  recreation (the FlexTable only recreates cell content when the *position*
  changes, not when the row kind flips under it).
- Header rows are inert: `FlexTable.RowSelectable` blocks selection, drags
  and double-taps on them.
- Display rows ≠ playlist indices: the play indicator, double-tap play,
  drag-reorder and external drop gaps all map through the row model
  (`playlistIndexForRow`, `playlistGapAt`).
- "Play album" / "Add to playlist" update the view **optimistically**
  (`noteQueueReplaced`/`noteEnqueued`) and `queuePage.pending` suppresses
  status polls until the backend call has settled, so a stale mid-mutation
  poll can't flicker the table back to before the action;
  `pwplayRemote.Enqueue` waits for pwplay's asynchronous add to land before
  returning (mirroring `Insert`). `endQueueMutation` then reconciles with one
  forced status fetch.
- Two latent tablewidget bugs fixed here: `FlexTable.headerBgColor` was never
  set (nil-colored header backgrounds — the GL painter tolerates it, the
  software painter crashes), and `WidgetCell` never resized its content on
  the first layout pass (the vendored `container.Clip` drops its first
  layout), so the renderer resizes the content directly.
- **Status polls must not reset selection.** `queuePage.applyStatus` compares
  the playlist and current index before rebuilding. A queue-content change
  rebuilds the rows (selection resets, as row identities changed); a
  current-track-only poll calls `trackTable.refreshCurrent` /
  `queueList.setCurrent`, which repaint the indicator in place. A queue that
  survived an app restart retries metadata resolution a couple of polls
  (`metaStale` / `metaTries`), then accepts the stub instead of clearing the
  selection forever.
- Double-taps use `FlexTable.doubleTapInterval()`, which reads the platform's
  `fyne.Driver.DoubleTapDelay()` (clamped 300–700 ms), not a hard-coded 300 ms.
  The grouped table's `OnRowDoubleTapped`/`OnRowActivated` bounds check uses
  `rowCount()` (headers included), so the last tracks are not ignored.
- While an album page is open, `queuePage.setEditingLocked(true)` disables
  `FlexTable.DragEnabled` and hides the compact list's `≡` handles (plus a
  toolbar hint); selection and playback stay live. The App unlocks on every
  view that replaces the album page (compact playlist/settings/Now Playing).

### tie-audio album page (`album.go`, `albuminfo.go`, `releasegroup/`)

Opening an album runs `data.Session.LoadAlbum` off the UI goroutine; it
resolves the release row fresh (Files-tree tiles carry no tags), groups sibling
releases, and loads the selected release's tracks. The header shows the cover,
title/artist/year, a technical line (`FLAC · ~912 kbps · 12 tracks · 48:12`),
the release's tags + genres as chips, and a release picker when the group has
more than one release.

- **Track click is additive.** Clicking a track appends the *full release* (in
  natural disc/track order, from the untouchable `b.albumTracks` slice) if it is
  not already a contiguous run in the playlist, then `Goto`s the clicked track
  and resumes. Clicking again inside an existing run only jumps. The table gets
  a clone so header-click sorting never changes the queued order. "Play album"
  keeps its explicit replace-the-queue behavior; search/history track lists use
  `showTrackListView` and retain replace-on-click.
- **Release groups** live in the top-level `releasegroup` package. A release
  dir gets `(uid, release-group, G)` plus a reverse-indexed `(uid, member-of, G)`
  edge; the group subject (`tie-type=release-group`) carries album/artist,
  added-at, member-count and an optional thumbnail. The key is the
  MusicBrainz release-group id when present, else normalized
  `(album-artist, album)`; the group UID is a deterministic SHA-256 of the key,
  so concurrent writers converge without a lookup index. `Ensure` is
  idempotent, writes the MusicBrainz release descriptors, and tolerates
  read-only stores (the picker then falls back to the session's `LatestAlbums`
  cache).
- `IndexCollection` is not extended (tie is not modified); tie-audio records
  the technical summary (`audio-format`, `bitrate`, `bitrate-min`,
  `bitrate-max`, `track-size`) on each release the first time it is opened, and
  derives it on the fly from member rows for the other releases in the picker.
  tie-fm's MusicBrainz apply calls `releasegroup.Ensure` with medium/type/date/
  country/status, so matched albums get descriptors immediately.
- Format comes from `media-type` (fallback filename extension); bitrate is the
  average `filesize*8/duration` and is displayed with `~`. Cue segments share
  one image and are excluded from bitrate math. Optional per-track Format and
  Bitrate columns remain available through the Columns dialog.

### Compact Now Playing landscape (`nowplaying.go`)

In compact layout, rotating the Now Playing page to landscape puts the cover and
the full controls in the left column and the album-grouped playlist in the right
(`nowPlayingLayout` takes a third object). The playlist is a second `queueList`
owned by `queuePage` (`npList`, fed by the same `rebuildTracks`, so the
full-screen playlist keeps its own widget instance); `App.showNowPlaying`
subscribes the queue page while the page is visible. Portrait keeps the
existing cover-above-controls layout and hides the playlist. The player's
`MinSize` ignores the playlist width so a portrait phone is not forced wider.

### Sidebar drawer (`gallery/drawer.go`, `gallery/filterchips.go`)

`Gallery.SidebarDrawer` selects the drawer over the `HSplit` in `CreateView`;
`OpenSidebar` / `CloseSidebar` / `SidebarOpen` / `OnSidebarToggled` drive it,
and `ToggleSidebar` (the bottom-bar button, a filter icon in drawer mode)
flips the overlay instead of rebuilding the content — the grid keeps its
scroll position. The drawer is `drawerLayout{scrim, panel}`: the panel takes
85% of the width capped at 360, the scrim dismisses on tap or a leftward drag,
and both a scrim and a panel-level tap sink stop pointer events reaching the
tiles underneath. A leftward swipe that starts anywhere over the panel — not
only on the scrim — also dismisses it: `drawerSwipe` is a transparent
horizontal scroller under the sidebar, and the touch driver pairs the
horizontal half of a drag with the sidebar's vertical scroller, so swipe-back
works over the tag list while vertical drags keep scrolling it (the scrim
counts `DragEvent.Dragged` travel itself; the mobile driver leaves
`AbsolutePosition` at zero). **`CreateView` must drop the drawer when building
the split** (and vice versa): the sidebar object cannot have two parents.

`SetFilterChips` / `TagFilterChips` render the active tag selection as a
scrollable chip row above the grid (each chip's ✕ removes its tag via
`TagSelection.RemoveSelected`; the row reopens the drawer). It only makes
sense in drawer mode — with the sidebar off-screen the selection would
otherwise be invisible — so callers set it only then. tie-view enables the
same drawer for phone-width windows (decided once at startup; it has no shell
that re-composes on resize).

---

## tie-audio audio-archive playback (`cmd/tie-audio/internal/data/archive.go`)

An `audio-archive` album is a single archive blob (a zip of a ripped album),
so its tracks have no content address until `Session.archiveTracks` mints
one: the blob is downloaded, each audio member is extracted
(`archivelib.List`/`Open`, the same library tie-view uses), content-hashed
(HighwayHash, `putlib.AddressOf`), and **uploaded to the filehost when
missing** (HEAD check, then `PUT /upload/<hash>`). Playback then hands pwplay
the ordinary `baseURL/memberHash` stream URL, which keeps the server —
wherever it runs — fetching from the filehost rather than from the client
device; the filehost's content-sniffed Content-Type lets pwplay pick a
decoder for the extension-less URL, same as any tie blob. The upload happens
once ever per member (content-addressed ⇒ idempotent and shared across
machines); the resolved track list is cached per session keyed by
`archiveHash@hostURL`, so re-opening the album is free and even an app
restart only re-downloads the archive to re-run the existence checks. The
extracted member blobs carry **no triples** — they are invisible to queries,
exactly like tiethumb's uploaded thumbnails before their relation is written.

Track metadata (title/artist/album/year/track no/duration) is parsed from the
member bytes with tie's `metadata/tag` fork (`tag.ReadFrom` on a
`bytes.Reader` — no temp files); untaggable members fall back to the member
filename. Tracks sort by member directory, then track number, then filename,
so multi-disc zips (one subdirectory per disc) stay grouped. Each track's
`AlbumUID` is the archive hash, so queue grouping and artwork key off the
archive. If the archive has no `thumbnail` relation yet, the best cover
(a `cover.*`/`folder.*`/`front.*` image member, else any image member, else
the first track's embedded picture) is scaled to 512 px, uploaded, and
recorded as `(archiveHash, "thumbnail", thumbHash)` — best effort (failures
logged), and afterwards the cover wall, `CoverBytesForUID` and even tie-view
see the artwork. Note the wall's `coverStore` may already have cached the
album as coverless for the session, so a fresh cover can show as the
placeholder until the next wall rebuild.

The Files tab surfaces audio-archives alongside audio files: tree leaves that
open as albums, and archive album tiles in directory listings
(`dir.Archives` filtered by `TieAudioArchive`). `ArchiveEntry.TieType` is a
single value here (an archive carries exactly one `*-archive` type), unlike
the multi-valued tie-type caveat for files.

Testing: `archive_test.go` fakes a filehost with `httptest` (GET serves
hash-verified blobs, HEAD reports presence, `PUT /upload/<hash>` stores after
a checksum compare — that is the whole upload protocol;
`putlib.UploadMultipart` is a raw PUT despite the name) and covers member
resolution, upload dedup, the session cache and the host-keyed cache.
`archive_integration_test.go` skips unless the tie test-env runs and verifies
the flow end to end with real tagged FLAC fixtures
(`testdata/archive-src/`): parsed tags, byte-identical member streaming, and
the cover thumbnail relation. `cover_test.go` / `cover_integration_test.go`
cover the album-cover resolution chain, including the embedded-picture
fallback (fixture `testdata/track-with-cover.flac`, a tagged FLAC with an
embedded cover). Integration configs must set `cfg.DefaultCollection` (not
just `cfg.Collection`) — `NewTieClient` binds the former, and the library
default points at the user's real server via their config file.

## tie-audio CUE sheets (`internal/data/cue.go`)

A single-image rip (one FLAC/APE/WAV plus a `.cue`) is one audio blob in tie,
but the cue describes the album as many tracks. tie-audio downloads and parses
the cue from the filehost (`ParseCue`: FILE/TRACK/INDEX 00/01, global and
per-track TITLE/PERFORMER/SONGWRITER, REM GENRE/DATE/
ALBUMARTIST, multi-FILE sheets, quoted Windows paths), then overlays the sheet
on the image's track row in `AlbumTracks` (both `audio-dir` and
`audio-archive`; cue files are unknown-file rows and are found by walking the
album dir and its plain subdirs, so they need no member-of edge). Covered
images are replaced by `Track.Cue` entries; titles, artists, album/year,
track numbers, disc numbers (from cd<N> folders) and durations come from the
sheet, and files no cue covers keep their ordinary entries. Discovery and
parsed sheets are cached per session (`Session.ClearCueCache` runs on the
wall's Reload).

Each logical track shares the image's content hash but has a distinct queue
key `hash#cue=<start>-<end>` (milliseconds; `Track.Key`, `SplitTrackKey`,
`TrackKeyFromURL`). The filehost ignores the fragment, so the queue can hold
several segments of one blob. `player.enforceCueSegment` seeks to a segment's
start after the backend loads it and advances the queue at its end (the last
segment stops, or restarts at 0 with repeat-all); `segmentClock` translates
the backend's whole-blob position/duration into the logical track's clock, and
`seekTo` translates slider/MPRIS positions back. History records the image
hash as the subject but classifies with the segment duration and stores a
segment-relative position. Saved playlists keep the cue key in
`playlist-track` while `member-of` edges stay on the real image hash
(`SaveQueueAsPlaylist` rewrites the ordered entries). Each segment is its own
queue entry, so pwplay downloads the image once per logical track; a future
single-entry virtual queue (or a backend download cache) would remove that
cost, but the current backend has no cache to key on.

---

## `tagselection.TagSelection` API (`tagselection/tagselection.go`)

| Method | What |
|--------|------|
| `AddTag(tag)` | Insert into search trie (lowercased; original case in `caseMap`) |
| `ClearAllTags()` | Reset trie and caseMap |
| `AddFavorite(tag)` | Append to quick-pick list (no Refresh — use `SetFavorites` for updates) |
| `SetFavorites([]string)` | Replace quick-pick list and call `Refresh` once |
| `ClearFavorites()` | Empty quick-pick list and Refresh |
| `ClearSelected()` | Empty selected-tag list and Refresh |
| `AddSelected(*TagItemData)` | Move tag to selected set; fires `OnSelectedChanged` |
| `SetSelected([]string)` | Replace selected list + Refresh, WITHOUT firing `OnSelectedChanged` (for externally loaded state, e.g. tags fetched from tie) |
| `RemoveSelected(tag) bool` | Drop one selected tag (included or excluded) and fire `OnSelectedChanged`, as if the user had tapped it. For out-of-widget controls over the same selection (the gallery's filter chip row). `SetSelected` is not a substitute: it rebuilds every entry as *included* and fires nothing |
| `SelectedTags() ([]string, []string)` | Returns (included, excluded) tag slices |
| `SetListLabel(string)` | Change the bold label above the quick-pick list |
| `SetFavoriteMaxRows(n)` | Cap visible rows in the quick-pick list (0 = uncapped) |
| `SetSelectedMaxRows(n)` | Cap visible rows in the selected-tag list (0 = uncapped) |
| `SetStarred([]string)` | Replace the starred-tag set and refresh the quick-pick list |
| `OnSelectedChanged func()` | Callback fired on any selection change |
| `NewTagChipSelection(window)` | Compact variant for forms/dialogs: search entry with the selected tags as a horizontal row of removable chips below it (dropdown overlays the chips); no quick-pick list, `KeepSearchFocus` on |
| `OnMinSizeChanged func()` | Fired when MinSize may have changed (dropdown open/close, chip row changes) — for parents that don't re-measure children themselves, e.g. a dialog (`FormDialog.Resize(fyne.NewSize(0, 0))`) |
| `OnNewTag func(tag string)` | Called when user presses Enter with typed text but no row highlighted; nil in sidebar, set by image tagger |
| `OnStar func(tag string, starred bool)` | Called when user clicks ☆/★ on a quick-pick item; set by the tie-view/tie-audio sidebars and the image tagger |
| `ShowStars bool` | When true, quick-pick items show a ☆/★ toggle button; must be set before first render; used by the tie-view/tie-audio sidebars and the image tagger |
| `KeepSearchFocus bool` | When true, the search entry keeps keyboard focus after a dropdown selection or Escape (image tagger: lets the user type the next query). Sidebar leaves it false so focus is released and window-level gallery hotkeys keep working; the sidebar additionally calls `window.Canvas().Unfocus()` in `OnSelectedChanged` because Fyne List/Check widgets grab focus on tap |

**Critical:** `ClearFavorites()` calls `Refresh`. If you then call `AddFavorite`
in a loop without a final `Refresh`, the list stays visually blank. Always use
`SetFavorites` when replacing the list contents.

---

## Image tagger (`cmd/tie-view/imagetagger.go`)

`imageTagger` is a floating panel that overlays the single-image view and
lets the user add and remove tags for the displayed image.

**Interaction:** A single tap on the image calls `viewer.OnTapped`, which
calls `tagger.Toggle(hash)`. The panel slides in from the bottom; a second
tap closes it. Navigating to a different image while the panel is open
resets it to the new image's tags automatically.

**Panel contents:** a standard `TagSelection` widget reused with different
semantics from the sidebar:
- The **selected** list = tags currently applied to the image in tie.
  Clicking a tag removes it.
- The **favorites quick-pick list** = all known tags, each with a ☆/★
  toggle button. Starred tags (those in the tie `("tags","favorite")`
  relation) show ★; clicking toggles the star and persists the change to
  tie. Clicking the tag itself (not the star) adds it to the image.
- The **search box + dropdown** = full-text search across all known tags.
  Search-result items also show ☆/★ buttons. Clicking a result (not the
  star) adds it to the image. Typing a name that does not exist and
  pressing Enter creates the tag via `OnNewTag` (see below).
- The include/exclude checkbox has no meaning in this context (it is
  present because the widget is shared); toggling it fires
  `OnSelectedChanged` but the diff against `appliedTags` will be empty,
  so no tie write occurs.

**Persistence:** `syncTags(newTags)` diffs `newTags` against the
`appliedTags` snapshot and calls `tc.Add` / `tc.Delete` in a goroutine.
Newly added tags are also registered via `tc.Add("tags","all",tag)` so
they appear in the sidebar and future tagger sessions, and are fired to the
sidebar via `OnTagsAdded` (wired in `makeTagSidebar`) so its search trie and
full-list snapshot update without a selection-clearing reload.

**State tracking:** `it.hash` is the currently VIEWED image (updated by
`SetCurrentHash` whether the panel is open or not); `it.panelHash` is the
image whose tags are LOADED in the panel. `ShowForImage`/`SetCurrentHash`
reload the panel whenever `panelHash` differs from the image being shown —
using a single field for both made the panel keep the previous image's tags
after navigation. `loadCurrentTags` and the reconcile path populate the
widget with `SetSelected` (never `AddSelected` loops: those fire
`OnSelectedChanged` per tag and each partial state diffs into spurious tie
delete/add writes).

**Layout wiring:** `viewer.OnImageChange` appends a persistent
`taggerOverlay = container.NewBorder(nil, tagger.Panel, nil, nil)` to
`viewer.Content.Objects` each time a single image is displayed.
`tagger.Panel` starts hidden; showing/hiding it via `Show()`/`Hide()`
controls visibility without rebuilding the content stack.

```
viewer.Content (Stack)
  ├── viewer.CurrentImage      ← ImageLayout container with ImageView
  └── taggerOverlay            ← Border container (transparent when panel hidden)
        └── tagger.Panel       ← Stack(bg rect, padded VBox(header, TagSelection))
```

**Tag list sync:** `makeTagSidebar` calls `tagger.SetAllTags(allTags)` after
every `tc.Get("tags")` fetch (startup and profile switch), keeping the
tagger's search trie up to date without a separate network request.

**Key methods:**

| Method | What |
|--------|------|
| `newImageTagger(window, tc)` | Create; Panel is hidden; call `SetAllTags` to populate trie |
| `SetAllTags([]string)` | Replace search trie + favorites list |
| `SetFavoriteTags([]string)` | Replace the starred-tag set and refresh the ☆/★ buttons |
| `Toggle(hash)` | Open panel for hash, or close if already open for that hash |
| `ShowForImage(hash)` | Open panel; fetches current tags from tie if `panelHash` changed |
| `HidePanel()` | Hide panel without clearing state; fires `OnHide` |
| `SetCurrentHash(hash)` | Track current image hash; if panel is open, switches it |
| `OnHide func()` | Called after the panel hides; used to restore keyboard focus on desktop |
| `OnTagsAdded func([]string)` | Called on the UI goroutine with tags successfully written to tie; the sidebar uses it to grow its search trie |
| `OnTagsChanged func(hash, tags)` | Called on the UI goroutine with the panel image's full tag list after a user edit (and after a failure reconcile); wired to `quickTagBar.SetTags` |
| `OnRatingChanged func(hash, rating)` | Called on the UI goroutine when the user rates the panel image; wired to `quickTagBar.SetRating` |
| `OnStarChanged func(tag, starred)` | Called on the UI goroutine after a ☆/★ toggle here (and with the reverted state on write failure); the sidebar's `setStarred` consumes it |
| `SetTags(hash, tags)` | External update (from the quick tag bar) of the panel's applied list via `SetSelected` — no tie write; ignored unless `panelHash == hash` |
| `SetRating(hash, rating)` | External update of the panel's star rating — no tie write; ignored unless `panelHash == hash` |

---

## Quick tagging mode (`cmd/tie-view/quicktag.go`, `quicktagconfig.go`, `quicktag_editor.go`)

A mode for tagging many images fast: the picture stays full-size and two
translucent pills (`quickTagBar`) overlay its edges. The **tags bar**
(`Position`, bottom by default) holds one icon button per configured tag;
the **rating bar** holds the 1–5 star `starRating` (shared with the tagger
panel, `rating.go`) plus every tag flagged `RatingBar = true` (the favorite
heart by default) and sits on the opposite edge unless `Rating` says
otherwise. Tapping a button (or pressing its key) toggles the tag on the
displayed image and writes to tie immediately (optimistic flip, revert +
"failed: tag" flash on error); the stars write `(hash, "rating", n)` the same
way (`rate`: delete old, add new). A status line beside the tags bar names
the hovered control on desktop and confirms changes ("+ favorite" /
"− favorite" / "rating 3").

**Layout** (`Rebuild`): the `quickTagBar` widget itself is the column at the
tags' edge — a plain `VBox` of status line and tags pill (image → edge
order, reversed for `Position = "top"`), and `Overlay` is a Border layout
anchoring it to that edge and the rating pill to the other. When
`Rating` names the tags' edge, the rating pill joins the column as the row
nearer the image; `off` drops the stars (flagged tags still form the pill).
There is exactly one `starRating` (`b.stars`, nil when off) and one
rendering of each button; `b.cells` keeps config order across both pills.
The earlier design (`Rating = "inline"`: stars inside the tags pill, with a
`barLayout` that swapped a merged row for stacked pills at layout time via
hidden duplicate renderings and a `fyne.Do(Overlay.Refresh)` from inside
`Layout`) drew the tag buttons over the stars on narrow screens and is
gone. `RatingKeys` optionally binds one key per star (the current rating's
key clears it).

**Size** (`Size` in the set): one of five presets `xs`/`s`/`m`/`l`/`xl`
(`quickTagSizes`), scaling the platform base icon size (40 desktop / 56
mobile, `quickTagIconSize`) by `quickTagSizeScale` (0.7 … 1.4); stars are
0.75× the icon and the pill padding is 0.12× (min theme padding). A numeric
`IconSize > 0` (hand edit) overrides the preset; the editor clears it when a
Size is picked.

**Toggling the mode:** `[Image] ShowTagbar` key (**T**, previously an
unbound config slot) or ☰ menu → "Quick tagging mode". The on/off state
persists in Fyne Preferences (`quicktag.enabled`). `OnImageChange` appends
`quickBar.Overlay` to `viewer.Content.Objects` (below `taggerOverlay`, so an
open tag panel covers the bar) and calls `quickBar.SetImage(curReader)`;
toggling while an image is shown adds/removes the overlay in place
(`syncQuickOverlay`, using `Gallery.ImageViewActive()`).

**Speed:** `tieReader.tags`/`rating`/`tagsKnown` cache the image's tags and
rating from the query's expanded attributes (`buildReaders` reads
`RowValues(row, "tag")` and `rowRating`), so the bar paints correctly the
instant an image opens; a background `tc.Get(hash)` then reconciles
(directory listings carry no tags). Changes made while that fetch is in
flight are kept via `pending`/`ratingPending` and a `gen` counter drops
stale results. The bar mirrors its state back into the reader
(`syncReader`) and to the image tagger (`OnTagsChanged` ↔ `SetTags`,
`OnRatingChanged` ↔ `SetRating` in both directions, no ping-pong since the
`Set*` methods never write). Adds also register the tag in `("tags","all")`
once per session.

**Hotkeys:** `Gallery.RegisterHotkey(name, fn)` (new, `gallery/gallery.go`)
appends to `viewer.hotkeys` so bindings reach the desktop via the focused
`ImageView.TypedKey` and mobile via window-level `KeyPress`, like the
configured `[Image]` keys. Call it **after** `viewer.Init()` (which resets
the list). Bindings can't be removed, so main.go registers each key name
once and looks up the live action in `quickKeys` at press time; per-tag
`Key` defaults to the button's position 1–9 (`quickTagConfig.normalized`).
Bar keys only fire while the mode is on and the image view is active.

**Hit-testing:** only the cells (`Tappable`+`Hoverable`) and the pill
(`tapSink`, swallows near-miss taps) are hit-testable; the rest of the bar
strip is transparent to taps, and nothing is `Draggable`, so swipes and the
floating ☰ button keep working.

**Config** (`quicktagconfig.go`): `<config dir>/tieview/quicktags.toml`
(`$FILESDIR` on Android, else `os.UserConfigDir()`); a commented default
(favorite with `heart.png`/`heart-grey.png`) is written on first run. The
top level is the **default set** (`QuickTagSet`, embedded in
`quickTagConfig` — exported name because go-toml's marshaler skips
unexported embedded fields); `[Collections.<name>]` tables are
**per-collection overrides** keyed by the tie config's collection name.
```toml
Position = "bottom"   # tags bar edge: "bottom" or "top"
Size = "m"            # "xs" / "s" / "m" / "l" / "xl"
Rating = "auto"       # rating bar edge: "auto" (opposite the tags), "top", "bottom", "off" (no stars)
RatingKeys = ["F1", "F2", "F3", "F4", "F5"]   # optional, one per star

[[Tag]]
Tag = "favorite"
On  = "heart.png"      # applied
Off = "heart-grey.png" # not applied; empty = grayscale On icon (grayscaleResource); both empty = text button
Key = "1"              # optional Fyne key name
RatingBar = true       # show next to the stars instead of in the tags bar

[Collections.photos]   # this collection gets its own bar
Position = "top"       # optional; falls back to the top-level value
[[Collections.photos.Tag]]
Tag = "print"
On  = "icons/printer.png"
```
`quickTagConfig.For(collection)` resolves the set to show: an override's
`Tag` list replaces the default list entirely (even when empty), while its
`Position`/`Size`/`IconSize`/`Rating`/`RatingKeys` fall back to the
top-level values when unset; `""` or an unknown collection yields the
default. `loadQuickTagConfig` runs `migrateLegacy`: a file whose default set
has `Rating = "inline"` or neither `Rating` nor `Size` predates the two-bar
layout, so every set gets `inline` → `auto` and, if it flags no tag, its
`favorite` entry gets `RatingBar = true` (the top level also gets
`Size = "m"` so the file counts as migrated on the next save). The active
collection is
`tieClient.Config.DefaultCollection` (the connection editor sets it to the
applied entry); `applyQuickTagConfig` in main.go re-resolves it and is also
run from the settings tab's `onApply` (`onCollectionChanged`) so the bar
follows a connection switch.

Icon paths are absolute or relative to the config dir; `heart.png`,
`heart-grey.png`, `star-filled.png`, `star-empty.png` are embedded built-ins
(a same-named file on disk shadows them). Settings → **Quick tags**
(`makeQuickTagEditor`) edits the same file in-app: a "Bar for" dropdown
(Default / each configured collection, plus any override-only names so
stale ones can be removed) picks the set being edited; per-tag cards with a
PNG file picker, an "In rating bar" check (`RatingBar`), a Size select
(XS–XL) and a rating-bar placement select (Opposite edge / Top / Bottom / No
stars), plus (picked files are copied into `<config dir>/icons/`)
reorder, delete, Apply (save + `quickBar.Rebuild`), "Use default bar"
(drops the selected collection's override) and "Reload file" for hand edits.
Switching scope stores unsaved edits in memory (`storeForm`), but a
collection without an override only gains one if its form differs from the
default, so browsing the dropdown never creates overrides. The editor
returns a `refresh` func that re-reads the collection list and jumps to the
active collection after a connection change. `Rebuild` swaps the buttons
and re-anchors `Overlay` (same container object, new Border layout) so the
live view updates without navigation.

---

## `tieReader` (`cmd/tie-view/tie.go`)

```go
type tieReader struct {
    seeker     io.ReadSeeker
    data       []byte
    host       client.FileHost
    client     *http.Client
    hash       string       // content address (HighwayHash, 64 hex chars)
    thumbHash  string       // content address of cached thumbnail
    dimensions string       // "WxH" from tie metadata, e.g. "3840x2160"
    isVideo    bool
    tags       []string     // cached tie tags (quick tag bar); tagsKnown marks them loaded
    rating     int          // cached 1-5 rating (0 = unrated), same lifecycle as tags
    tagsKnown  bool
}
```

Implements: `CustomReader`, `VideoFile`, `VideoStreamer`, `DimensionProvider`.

`Dimensions()` parses `dimensions` via `tiethumb.ParseDimensions(s)`. The
reader also implements `tiethumb.ThumbReader` (`ThumbHash`/`SetThumbCache`)
so the shared thumbnailer can read and write back its thumbnail/dimensions
cache.

---

## Content addressing

Both local thumbnails and tie blobs use the same HighwayHash key
(`galleryKey` in `gallery/hash.go` = `tieKey` in `tie/client/tie.go`). This
means a file's content address is identical whether computed locally or by the
tie triplestore, and thumbnail caches are portable across machines.

Local thumbnail cache path: `ThumbnailDir/<xx>/<yy>/<zz>/<64-char-hash>`
(3 levels × 2 hex chars, then full hash as filename).

---

## Config (`gallery/config.go`, `gallery/config.toml`)

| Key | Default | Effect |
|-----|---------|--------|
| `TileWidth` | 300 | Target row height in the justified layout; thumbnail width = `TileWidth * 2` |
| `TileGap` | 5 | Pixel gap between tiles |
| `Workers` | 8 | Concurrent thumbnail loader goroutines |
| `ImagesPerPage` | 500 | Pagination page size |
| `ThumbnailDir` | `~/.cache/imgview` | Local thumbnail disk cache root |

Config file locations: `~/.config/imgview/config.toml` (Linux),
`%AppData%\imgview\config.toml` (Windows).

---

## Threading model

- All widget mutations must run on the UI goroutine via `fyne.Do(func(){...})`.
- `TileLayout.Layout` and all `fyne.WidgetRenderer` methods are called on the
  UI goroutine automatically.
- `imageLoader` goroutines write to `layout.tiles[idx]` and `layout.grid.Objects[idx]`
  via `fyne.Do`; the grid `Refresh` is also dispatched via `fyne.Do`.
- `makeTagSidebar` closure variables (`allTags`, `allFavorites`, `allFavoritesLabel`)
  are only read/written inside `fyne.Do` blocks, so no mutex is needed.
- Network calls (`tc.Get`, `tc.Query`, `CoTagsForQueryExcludingInput`,
  `getlib.ReadFile`) must run in goroutines, never on the UI goroutine.
- `Gallery.cache` is guarded by `cacheMu` and managed on the UI goroutine:
  `ChangeImage`/`warmNextImage` create placeholder ImageViews on the UI and
  start off-thread loads; no background prefetch goroutine touches the cache
  or creates Fyne widgets. `ChangeImage`'s async image load applies its result
  through `fyne.Do` and drops stale results via the view's atomic `loadToken`.
- `layout.placement` (a `sync.WaitGroup`) tracks a running `PlaceTiles` so
  tests can await page placement deterministically (with the test driver's
  inline `fyne.Do`, `Wait` covers the whole placement); production code
  never blocks on it — blocking the UI goroutine would deadlock, since
  `PlaceTiles` enqueues `fyne.Do` work to it.
- The Fyne **test driver runs `fyne.Do` inline on the calling goroutine**
  instead of marshalling to a UI thread, so background work that is safe in
  production races with test-goroutine widget access. Tests therefore swap
  in synchronous seams (`Gallery.infoMetadataFn` for the info overlay's
  EXIF load) and wait on `placement` + `currentlyLoading` + the tile
  updater's trailing debounce before asserting (`Gallery.WaitSettled()` is
  the exported wait — call it from a non-UI goroutine, since the work it
  waits for is queued *to* the UI thread). (The `gallery` package's own
  tests still report races under `-race`; tie-audio's and tie-fm's ui tests
  do not.)
- tie-audio's and tie-fm's ui tests instead model the UI thread:
  `newTestApp(t)` (`internal/ui/uithread_test.go`, use it instead of
  `test.NewApp()`) installs a driver wrapper under which `fyne.Do` from the
  test goroutine runs inline and `fyne.Do` from any other goroutine is
  **queued** until the test goroutine pumps it (`waitForCond`, `sleepUI`,
  `pumpUI`). Use those, never a bare `time.Sleep`/poll loop, or queued UI
  work never runs. tie-fm's variant adds `settleGallery(g)` (pump +
  `WaitSettled` on its own goroutine + the updater's ~120 ms trailing flush)
  and `waitReloadUI(fm)`, used by the preview-mode tests that embed the
  gallery. This keeps `go test -race ./cmd/tie-audio/internal/ui
  ./cmd/tie-fm/...` clean: every async feed (tags, wall, Home, covers, queue
  polls, preview tiles) reports through `fyne.Do`.
- The next-image prefetch runs on all platforms and starts only after the
  current image finishes loading; it prefetches a strictly later entry
  (`currentIndex+1 < len(imageFiles)`), resolved on the UI goroutine, so at
  most one full-size decode runs at a time. The ImageView LRU keeps recent
  previous pictures (5 mobile / 8 desktop).
- `LoadGallery` snapshots `layout.offset` (with `imageFiles`) on the UI
  goroutine for the background `placeTiles`; `ChangeGallery`/`ChangePage`
  rewrite it there. tie-audio's `loadTags` drops a fetch superseded by a
  later call (`tagGen`), so a collection switch mid-fetch can't land the
  previous collection's tags.
- Wall feeds (`refreshAlbums`, `refreshLatest`, `startSearch`) must not gate
  the gallery readers they return on a flag set inside `fyne.Do`: `fyne.Do`
  is **asynchronous** (only `DoAndWait` waits), so the fetch would always see
  the flag unset and return no readers — the Covers page went blank while the
  Table view (which reads `b.albums`) kept working, and mobile search results
  were blank too. Staleness is decided by the atomic `feedGen`
  (`feedSuperseded`) before returning readers; `fyne.Do` only applies the
  album list/status to the widgets.

---

## Shared app helpers (`gallery/apphelper.go`, Phase 4)

Phase 4 refactoring factored common bootstrap code from both mains into shared
helpers:

- **`NewApp(appID, windowTitle, iconData)`** — creates Fyne app with ID, icon,
  and window. Eliminates copy-pasted 3-line bootstrap.
- **`ConfigFlag(helpText)`** — defines `-config`/`-c` flags and returns pointer.
  Caller controls when `flag.Parse()` is called.
- **`NormalizeConfigPath(path)`** — appends `.toml` suffix if needed.
- **`FocusImageViewOnDesktop(window, viewer)`** — focuses image view on desktop,
  skips on mobile (soft keyboard avoidance). Used in `OnImageChange` handlers.

Video is played **in the main window** via `Gallery.ShowVideo(player,
displayName, onClose)` (`gallery/gallery.go`), mirroring `ChangeImage`'s
in-window content swap — it does not spawn a separate window. The
`mpvplayer.Video` widget carries a fullscreen button (`OnFullscreen` callback →
`Gallery.toggleVideoFullscreen`) and toggles its controls bar on tap while
fullscreen (`Video.Tapped` / `SetFullscreen`). Mobile auto-enters fullscreen on
open. `Gallery.showGallery` (also the Q/Escape/Back handler) closes the player,
runs `onClose` (temp-file cleanup), and restores the grid. Desktop
Escape/Q/fullscreen/Space keys are routed through `Gallery.KeyPress` while a
video is showing.

## Platform abstraction (`gallery/platform.go`, Phase 5)

Phase 5 refactoring centralized ~10 scattered `IsMobile()` checks into a single
platform abstraction. The `Platform` struct wraps device detection and provides
semantic methods for platform-specific behavior:

**Focus & keyboard routing:**
- `ShouldFocusImageView()` — focus image view for keyboard nav (desktop only)
- `ShouldHandleHotkeysAtWindowLevel()` — route keys to window handler (mobile)
- `ShouldRegisterBackButton()` — register Android/iOS Back key (mobile)

**Fullscreen management:**
- `ShouldAutoFullscreen()` — auto-fullscreen on image open (mobile)
- `ShouldExitFullscreenOnGalleryView()` — exit fullscreen on gallery view (mobile)

**GPU & gesture optimization:**
- `ShouldDownscaleImages()` — downscale for GPU memory (mobile)
- `UsesMobileDragGestures()` — pinch-zoom, momentum scroll (mobile)
- `ShouldUseTapForAction()` — prefer tap over swipe (desktop)

**Responsive layout:**
- `CompactLayout(width)` — true when a *mobile* window is narrower than
  `CompactWidth` (1000): panels become full-screen views or slide-over drawers
  instead of split panes. Width-based, not `IsMobile()`-based, because Fyne
  reports tablets as mobile; the threshold sits at a tablet in landscape, so a
  tablet in portrait is compact. A non-positive width (canvas not laid out
  yet) counts as compact on mobile. Used by tie-audio's shell (re-evaluated on
  resize, overridable via `AppConfig.Layout`) and tie-view's sidebar (decided
  once at startup). `NewPlatformFor(isMobile)` builds one explicitly.

Platform detection happens once at `Gallery` creation via `NewPlatform()`. All
platform-specific logic routes through `viewer.Platform()` accessor. This is a
**runtime seam** (unified codebase, no build tags), not compile-time.

## Extension API (`gallery/extension.go`, Phase 6)

Phase 6 added comprehensive documentation of the stable extension contract
between the gallery library and applications. See `gallery/extension.go` for
full documentation of:

- Core interface: `CustomReader`
- Optional behaviors: `Openable`, `VideoFile`, `VideoStreamer`, `DimensionProvider`
- Thumbnailing: `Thumbnailer`
- Callbacks: `OnImageChange`, `OnTapped`, `OnSwipeUp`, etc.

The Gallery struct is now organized with extension points clearly separated from
internal wiring. See struct definition in `gallery/gallery.go` for the three
sections: Extension API (Callbacks), Extension API (Public Fields), and
Internal Wiring.

---

## Common patterns

**Replacing a tie client's connection without changing the pointer:**
```go
// ws.Client bakes URL and TLS at construction; mutating tc.Config.Webservice
// alone has no effect. Overwrite the struct in place instead:
*tc = *client.NewTieClient(tc.Config)
// All existing *TieClient pointers now see the new ws.Client.
```

**Pre-populating ImageInfo dimensions from a CustomReader:**
```go
// In ReadCustom — already wired:
if dp, ok := r.(DimensionProvider); ok {
    info.Width, info.Height = dp.Dimensions()
}
// In NewImageTile — already wired:
if context.Width > 0 && context.Height > 0 {
    t.width, t.height = float32(context.Width), float32(context.Height)
}
```

**Updating a fyne List atomically (single Refresh):**
```go
// Wrong — list stays blank after ClearFavorites triggers Refresh:
ts.ClearFavorites()
for _, tag := range tags { ts.AddFavorite(tag) }   // no Refresh here!

// Correct — SetFavorites does one Refresh at the end:
ts.SetFavorites(tags)
```

The same applies to the selected list when loading external state (image
tagger): use `SetSelected` — it fires no `OnSelectedChanged`, so partial
states never diff into spurious tie writes:
```go
ts.SetSelected(tagsFromTie)
```

---

## tie-audio and the tie media model (`internal/data/albums.go`)

tie-audio reads tie's collection contract (tie `client/media.go`):

- **Albums open in one query:** `AlbumTracks` lists an audio-dir's tracks via
  its `member-of` edges (`tc.CollectionMembers`, expanded rows — no per-track
  Get), falling back for un-indexed data (or a triplestore without the
  member-of reverse index) to walking the dir **and its plain subdirectories**
  (`collectionAudioRows`: disc folders `cd<N>`, skipping nested collections
  and `_prev`) plus one Expand. Tracks sort by disc, track no, filename.
  Multi-disc albums (tie ≥ v0.5.3 files them under `cd<N>/`) used to open
  empty.
- **One tile per album:** `QueryAlbums` folds tracks into their album tile
  through `member-of` and through plain dirs in the result (disc folders) —
  disc tracks used to show as single-track tiles.
- `Album` carries the expanded collection fields at no extra cost: `Genres`,
  `Tags`, `AddedAt` (added-at, else tag-date), `TrackCount`, `Duration`,
  `Stats` (`client.PlayStats`); `Artist` prefers `album-artist`. Kind
  `AlbumPlaylist` for playlists (`client.IsPlaylistRow`, legacy ones too).
- **Covers:** listings record thumbnail hashes (`Session.thumbHints`), so
  `CoverBytesForUID` fetches the thumbnail blob without a Get per tile; an
  album with no root files (multi-disc) resolves art from its members.
- **Playlists** are tie playlist subjects (`Tie.CreatePlaylist` from
  `SaveQueueAsPlaylist`); `App.startHistory` runs `MigratePlaylists` once per
  session (legacy audio-dir playlists with fake per-track parent edges).

## tie-audio play history (`internal/history`, `playback/history.go`)

Plays are measured by the pwplay engine (`PlayerOptions.OnPlay`: heard time
on the output clock, seeks/pauses excluded) and logged with sequence numbers:
on the pwplay-server (`GET /history`, so plays made while tie-audio was
closed are picked up) or, for the local backend, in
`<config dir>/local-plays.jsonl` (`config.PlayLogPath`). Backends expose the
log via the optional `playback.HistorySource` interface (fakes need not
implement it); the local backend also implements `PlayNotifier`. Every
backend is wrapped by `playback.Serialized` (`data.NewSession`), so the
wrapper must forward the optional interfaces the app asserts on —
`HistorySource`, `PlayNotifier`, `localMarker`, `io.Closer`. A missing
`HistorySource` forward is silent: `pull` treats the backend as log-less and
no play is ever recorded.

`history.Recorder` (started by `App.startHistory`, gated by
`enableHistory` — tests switch it off) drains the log on start, every 60 s,
when `historyKicker` (a transportView) sees the track change/stop, and when
the local engine logs a play; and once more on window close (after the
backend's Close, which flushes the open play). App lifecycle transitions
(`SetOnEnteredForeground`/`SetOnExitedForeground`) drain directly too:
Android keeps playing while the activity is backgrounded, and on a foreground
return the visible Home page is rebuilt if the drain found nothing new. Each
record is classified
with `client.ClassifyPlay`, attributed to the album it was played from (the
queue registry's `Track.AlbumUID`, else `Session.TrackAlbum`), appended to
`history-spool.jsonl`, the per-backend cursor (`history-cursors.json`, keyed
`local` / `pwplay:<url>`, holding source + seq; a new source re-reads from 0)
advances, then the spool is flushed with `Tie.RecordPlays` and deleted only
on success. Event ids derive from (source, seq), so re-delivery never double
counts. `OnRecorded` invalidates the Home page and, when it is on screen,
rebuilds it in place (`homeView.refresh`; a build invalidated while in flight
re-runs when it lands, and `render` refreshes the page's scroll container so a
newly appearing shelf is reachable), so the history shelves update without
navigating away.

## tie-audio Home page (`internal/data/home.go`, `internal/ui/home.go`)

The default startup page and the compact nav bar's **Home** tab (also ☰ →
"Home"; the nav bar is now Home / Albums / Tags / Playlist / Settings / ☰,
and Albums from Home opens the latest-albums wall). It is a wall feed
(`feedHome`): `showWall`/`showBrowse`/`Content()`/`reloadWall` route to
`showHomeView`, so Back from an album returns to it without a rebuild
(rebuilt when stale — new plays, collection switch — or older than 5 min).
`homeRoot` composes it like the table view (sidebar split / drawer stack).

`Session.Home` costs ~5 round trips (LatestAlbums ×2 with stats expanded,
`RecentPlays` limit 3000, `ListPlaylists`, one Expand for recent tracks);
`data.BuildHome` is pure (inputs + clock + `DaySeed`, so random picks are
stable per day) and unit-tested. Shelves, hidden below 3 items (1 for
personal-history rows): Jump back in (albums of the latest complete plays),
Recently played tracks, Recently added (added-at ≤ 30 d, unplayed first),
Because you played *X* (seeds: the 1–2 albums most played in 14 d;
candidates scored by co-listening in the same sessions (30-min gap), same
album artist, genre/tag Jaccard, year ±5, minus skip ratio; excludes albums
heard in the last 7 d), Haven't heard in a while (≥ 2 plays or `favorite`,
last played > 180 d; `log1p(plays)·(1−e^(−days/180))`), On this day (±3 d in
earlier years), Favorites, Never played (in the library > 30 d), Your
playlists. "See all" puts a shelf on the wall (`feedList`); track tiles play
the album from that track (`playFromAlbum`).

## tie-audio and tie-fm free-text search

Both apps use the tie client's new `Search` request (tie `client/search.go`,
`docs/search.md`) rather than building their own index.

**Shared model.** `client.AudioSearchProfile` (title/album/album-artist/
artist/genre/tag/filename, scoped to audio-file/audio-dir/audio-archive) and
`client.FileSearchProfile` (filename/name, scoped to directory plus every
file/archive type) are the vocabularies. Search is case/accent-folded,
`words`-mode by default (different tokens may match different fields), and
returns ranked subject hits with optional expanded attributes. No matches is a
normal empty result. The server caches a corpus per collection and invalidates
it on writes; the apps do not manage that.

**tie-audio (`internal/data/search.go`, `internal/ui/browse.go`).**
`Session.Search` expands the audio hits, fetches the owning collection rows
named by each track hit's `member-of`/`parent` in one `Expand`, and builds the
wall with `searchAlbumsFromHits`: an album/playlist/archive hit is an album
tile; a track hit is its own **track tile** (matched song title, "Artist ·
Album" subtitle, the owning album's cover, opening the album) unless that album
also matched in its own right — then the album tile represents it and the track
does not repeat. Results keep the server's rank. `data.SearchWithin` filters a
result to the current wall's UID set for the "Current selection" checkbox (a
track tile survives when its owner album is in the set). The UI is a new
`feedSearch` wall feed:

- desktop: a search row under the Covers/Table tabs (entry + "Current
  selection" check + result status), installed by `decorateContent`;
- compact: ☰ → "Search…" opens the same flow through a one-field dialog, and
  the **Tags drawer** (the nav bar's magnifier) carries a "Search library"
  entry above the tag filter — submitting it closes the drawer and runs the
  query, so free-text search is one tap from the nav bar;
- `startSearch` runs `ReadCustomAsync`, guards against a superseded query with
  `feed != feedSearch || searchQuery != query`, and re-runs through
  `reloadWall`; `clearSearch` restores the tag wall (when the selection still
  has terms) or the latest wall. Submitting fewer than two characters clears.

**tie-fm (`internal/fs/tie.go`, `internal/ui/filemanager.go`).**
`TieFS.Search` implements the new `fs.Searcher` interface: it calls
`FileSearchProfile`, maps expanded rows to `fs.Entry` (name from
filename/name, path from `path`, `IsDir` from `tie-type`, size/date from
filesize/tag-date) and drops entries without a path. The file manager has a
search row under the breadcrumb, a toolbar search action that focuses it, and
a Clear button/status line; `searchActive` makes `reload` re-run the query and
makes `setPath`/`goBack`/`goUp` leave search mode. Results keep the server's
rank with directories first; activating a row opens a file or enters a
directory through the existing `activate` path. Search is offered only when
the current provider implements `fs.Searcher` (tie); local/MTP panes explain
that it is unavailable.

---

## Offline mode (`offline/`, tie-view + tie-audio + tie-fm)

"Bandcamp-style" downloads: pin images / folders / albums / playlists so they
stay readable when the tie server is gone. One shared solution, wired into
all three apps (user docs: `docs/OFFLINE.md`).

**Core design:** the offline mirror is a *real `.tie` collection* opened in
tie's **direct mode** (`TripleStoreFile` in the client config → in-process
webservice), holding only the **closure of pinned items** — triples are
copied verbatim (`copyRow`), blobs into a content-addressed file store. No
new schema. A full-metadata mirror is possible later (the server has a
streaming NDJSON `Dump` API), but tiedb keeps its association indexes (trie
+ rb-trees) in RAM even disk-backed, so a full mirror would be GiB-scale on
phones — closure-only keeps it small. The whole-app offline toggle **swaps
the live tie client** for the mirror's direct-mode client (not a per-item
hybrid). **Write-back exists:** tags/ratings/favorite-curation edits made
against the mirror are replayed to the remote when the app goes back online
(`writeback.go`, see below); play history is held out of the mirror entirely
and recorded to the server after reconnecting (tie-audio).

**Package layout:** `offline.go` (relations `offline-pin`/`-label`/
`-synced-at`/`-sync-error`/`offline-member`, kinds `KindSubject`/`KindDir`/
`KindAlbum`, `MediaTypeExt`); `store.go` (`Open(dir, collection)` →
`Store{Client, Blobs}`; direct mode refuses to *create* the primary `.tie`
file, so Open writes an empty one first; `ReverseRelations` = the server
default set + `offline-pin`; `FileHosts` empty, `Namespace` ""; a failed
`Open` probe surfaces here, not at the first query; a collection name must
be a plain file name); `blobs.go` (blob store `<dir>/blobs/<xx>/<yy>/
<zz>/<hash>` + `PlaybackLink`/`PlaybackPath` symlinks under `<dir>/play/`
named `<hash>.<ext>` so extension-sniffing players accept local playback);
`sync.go` (`Sync{remote, host, store}`: `PinSubject`/`PinDir` (recursive
subtree walk)/`PinAlbum`/`PinPlaylist`, `EstimateDir`/`EstimatePlaylist`
size preflight, `Unpin` + prune (blobs no *remaining* pin still needs are
deleted: `closureOfAllPins`); a playlist pin also pulls its entry tracks —
cue fragments stripped by `TrackKeyFromEntry` — and their `parent` album
rows (`mirrorSubject` recurses on `client.IsPlaylistRow` rows, `visited`
guards the recursion, and `walkDir` mirrors the dir row *before* reading
its listing so the visited guard cannot skip it); every pin mirrors the
remote `("tags","all"/"favorite")` registry into the store first
(`mirrorTagRegistry`, best-effort) so tag sidebars work offline);
`writeback.go` (offline edits are a **diff against a baseline snapshot**:
`TakeWritebackSnapshot` records the `tag`/`rating` values of every pinned
subject plus the `("tags","all"/"favorite")` registry after each successful
pin and after each replay; `ApplyWriteback(live)` diffs the mirror against
that snapshot and replays adds/deletes to the remote — favorites via
`RegisterFavorite`/`UnregisterFavorite` — skipping subjects the remote no
longer has (last-writer-wins per triple, no resurrection), then
re-baselines; `Sync.writebackIfPending` replays before a pin re-mirrors a
subject (which would destroy unsynced edits); the snapshot file is
`<collection>.writeback.json`, written atomically); `gc.go`
(`GarbageCollect(dir, collections)`: deletes unreferenced blobs across the
directory's stores plus mirror files (and writeback snapshots) of
collections gone from the tie config; aborts entirely if a valid store
cannot be opened, never touches a store open in this process);
`manager.go`+`registry.go` (per-app-run `Manager`; Stores cached
**process-wide with refcounting** by (dir, collection) — direct mode takes
an exclusive file lock, so session rebuilds / multiple managers share one
open Store; `Manager.Close` on `errClosed` afterwards; `Store("")` errors —
legacy flat tie configs have no collection name → offline unavailable,
report and stay online).

**Mirror-client marker for readers:** `tc.Config.TripleStoreFile != ""`
(set only by `offline.Open`; its `FileHosts` map is empty).

**tie-audio:** `data.Session` carries `Mirror *offline.Store` in **both
modes** (online it answers the pin manifest; offline it IS the source);
`OfflineMode()` = `Cfg.Offline && Mirror != nil`, `OfflineErr` records a
failed open; `UseOffline(mgr)` is legal only at construction
(`NewSessionWith`); live sessions rebuild via `applySession`. Config
`AppConfig.Offline`. Offline forces `BackendLocal`; queue entries are local
play symlink paths (`<hash>.<ext>`, cue segments `<hash>@cue-<startMS>-
<endMS>.<ext>`, round-tripped by `data.playNameToKey`/`TrackKeyFromURL`).
Archive albums offline: members go through `Session.makeMemberPlayable`
(BlobStore.PutBytes + `(archiveUID,"offline-member",memberHash)`) instead
of filehost HEAD/PUT. UI: ☰ "Work offline" / "Downloaded albums", startup
page "Downloaded", download/remove controls in the album header + tile menu
(`internal/ui/offline.go`, cancellable progress dialog; playlists are
downloadable too — `confirm` uses `EstimatePlaylist` and `run` calls
`sync.PinPlaylist`); offline dir = `config.StateDir()/offline` (test seam
`ui.offlineDir`). `Session.FlushWriteback()` (goroutine, logged) runs from
`adoptSession` and `NewApp` whenever a live session has a mirror with a
pending diff; `NewApp` also runs `offline.GarbageCollect` at startup over
the tie config's collection names. `history.Recorder.Drain()` is a no-op
while `OfflineMode()`: the backend play log and spool persist on disk and
the cursor does not advance, so offline plays flush to the server after
reconnecting (offline Home shelves stay stale until then). End-to-end test:
`internal/data/offline_integration_test.go` (seed → online pin → offline
session → tracks/stream URLs/blob presence → unpin prunes).

**tie-fm:** `main.go` owns the state (`offMgr` at `offlineDir()` =
`~/.config/tie-fm/offline`, `curStore`, `bindTie()`); `bindTie` is the one
place the registry's `TieFS` is rebuilt (startup, config/collection
switches, the Menu's checkable "Work offline" item, persisted as
`Config.Offline`): offline it binds `st.Client` and
`TieFS.SetBlobs(st.Blobs)`, online it binds the live client and flushes
`st.ApplyWriteback` in the background. `TieFS.Materialize` copies pinned
blobs out of the store (never editing the shared store) and `StreamURL`
returns the blob path directly when present. Context-menu pin actions
(`internal/ui/offline.go`, `SetOfflineHooks`): "Download for offline…"
(estimate + confirm; directories recursive via `PinDir`, files via
`PinSubject`, whole `menuSet` multi-selection), then "Re-download" /
"Remove download"; withheld offline and on tag-query listings. The preview
grid's shared `tiethumb.Thumbnailer` gets `SetLocalBlobs` too.

**tie-view:** `cmd/tie-view/offline.go` holds the state: `offMgr`,
`offStore` (`atomic.Pointer[offline.Store]`, open in **both** modes),
`offlineOn`, `prefOffline` (Preferences `offline.enabled`), `offlineDir()`
= `quickTagConfigDir()/offline`, and `offlineBlobs(tc)` — readers built
through a mirror client get the blob store at construction. The current
browsed directory is tracked package-side (`setCurTieDir`/
`getCurTieDir`/`clearCurTieDir`, set by the *winning* `showDir`/
`showDirUID` fetch in its `fyne.Do` apply, cleared by tag/archive/local
views) as the "Download folder" target. `setOffline(on)` in main.go flips
the app exactly like a collection switch: `tieClient.swap(mirror-or-live)`
+ `galleryGen.Add(1)` + `fsTree.reset()` + `reloadTags(true)` +
`refreshGallery()`; `onSwitchCollection` re-`openOffline(name)` and re-swaps
(a failed store open drops offline); both online paths build the live
client once and call `flushWriteback(live)` (background
`ApplyWriteback`), and `runOfflineGC` reclaims orphaned stores/blobs at
startup over the tie config's collection names. ☰ menu: "Work offline ✓", "Download
image"/"Remove image download" (for `curReader`), "Download folder <label>"
(asks after an `EstimateDir` walk), "Show downloaded" (gallery via
`Query{HasRelation: offline.RelPin, Expand:true}` → `buildReaders`).
Download progress is a cancellable dialog; a cancelled/failed pin stays as
an incomplete pin row (`offline-sync-error`) for retry or removal. Readers
(`tie.go`): `tieReader`/`tieDirReader`/`tieArchiveReader` carry `blobs
*offline.BlobStore` (+ `mediaType` on `tieReader`); offline branches in
`GetReader` (blob bytes), `StreamURL` (`blobs.PlaybackPath(hash, ext)` from
the media type → libmpv plays the local file; "" → `openTieVideo` falls
back to GetReader→temp file), `Previews`, `CoverThumbnail`, and
`StoreCoverThumbnail` (local cache, never uploads); `browseTieArchive`
takes a blobs param; `tree.go`/`tieurl.go` fill blobs via `offlineBlobs(tc)`.

**tiethumb offline:** `BlobSource` interface (`Exists`/`ReadAll`/
`PutBytes`) + `SetLocalBlobs(func() BlobSource)` (tie-view returns the
store's blobs only while offline). On an offline thumbnail miss the
thumbnailer generates from the local original and caches into the blob
store + records local `(hash,"thumbnail",thumbHash)` + `dimensions`
triples (exported `CacheLocalThumbnail`; the blob hash is the JPEG's real
content hash, so it merges with filehost cache semantics). A later online
re-sync's `copyRow` may drop local-only thumbnail relations — harmless.

**Tests/ops:** `offline/sync_test.go`, tie-view
`offline_integration_test.go` (pin → mirror query → `buildReaders` →
`GetReader` bytes vs the imported image → unpin prune), the tie-audio
integration test above; all skip without the test-env. The test-env server
binaries must be rebuilt (`test-env/build.sh`) for client features newer
than the running ones (e.g. the `Search` request 404s otherwise).

---

## tie-browser (`cmd/tie-browser/`)

A browser and in-place designer for [fynerisor](https://github.com/uidbz/fynerisor)
scenes stored as tie directories: `tie:/scenes/home/` holds `scene.json`
(versioned in `_prev`), an optional `page.risor` sidecar and a generated
`thumbnail.png`. The directory DirUID is the scene identity; `(D, scene-doc, H)`
is the version pointer, `member-of`/`links-to` index presented media and scene
navigation. fynerisor is pinned to the `gui/scene3-prototype` branch (the
Risor v3 scene kernel); there is no v2 sidecar path.

- **Load path**: `loadPage` resolves the tie path, loads the document and (when
  `script` is set) its sidecar in the navigation goroutine. The starter page is
  created only when the scene directory does not exist at all; a directory
  without a document is an error, never overwritten. The window appears before
  any network work, and failures render an in-page error panel with Retry.
- **Render path**: `renderScene` mounts the scene through `gui/scene3` (Risor
  v3 only — there is no v2 kernel or fallback). `scene3.Open` assembles the
  page, mounts the view and runs `init` on its own goroutine, so a broken
  script never blanks the page; a sidecar that fails v3 compilation is
  reported and reopened with `sceneDataOnlyScript` (validation errors render
  with a banner). `browser.Page.Dispose` closes the v3 page and destroys the
  view when the page is replaced or the editor opens. Pages compile against
  `sceneSpecVersion` `3.0`; the host-declared `State` is the open record
  `map<any>` (`sceneStateText`) because a scene document cannot describe an
  arbitrary page's state fields.
- **Editing**: Ctrl+E or the pencil opens fynerisor's designer (F4 also works
  while the editor has focus). Done/Ctrl+E go through Save/Discard/Cancel; a
  persistent `● Unsaved / Saving… / Saved / Save failed` indicator lives in the
  browser status bar (`designer.Options.OnSaveState`). Saves are queued and
  checkpointed, so edits made during a save stay dirty.
- **Sidecar**: Menu → "Edit Page Script…" edits `page.risor` in a multi-line
  dialog (refused while the designer is open). Saving writes the script
  pointer and, when the scene had no `script`, adds `"script": "page.risor"`
  and saves the document; the page then reloads. Script errors never blank the
  page (data-only render first). Sidecars are v3 page programs: exported
  entry points (`export const on_x_tapped = (doc: Doc, state: State, ev:
  Event): Outcome => ...`) returning `{state, actions}`. The designer's
  "Edit handler" opens a handler and `script3.go` inserts a v3 stub; the
  designer's `BeforeSave` hook (`rewriteSidecar`) names unnamed `call`
  actions and appends a stub for every call handler. Legacy v2 sidecars
  (`page.Bind`/`page.Node`) are detected by `isV3Sidecar` and left unchanged
  — the page stays data-only rather than mixing v2 and v3 text. The scene3
  host carries the v2 event surface (`hoverIn`/`hoverOut` with `x`/`y`,
  `itemTapped`/`itemSelected` with `item`/`value`, form `cancelled` among
  them); handler `open`/`play` actions default to the event item and
  `navigate` resolves against the page base. Node handles expose
  `type/name/prop/props/place/children/parent/setName/setPlace/setRows/setCell`,
  and `page()` adds `find/root/title` beside `node/values`. Props containing
  `${...}` are bindings evaluated against state after every run (`${count}`
  reads `state.count`; exact expressions keep raw number/bool values).
  `node().on(event, handler)` / `off(event)` register named entry points
  dynamically (handler names, never closures). tie-browser declares the pure
  `scene.parse`/`scene.encode`/`scene.new` helpers over the data-only Doc
  (`sceneDecls` in `scenehelpers.go`; `scene.encode` takes `any` because
  risor rc.3's checker recurses on the recursive Doc type as a host-function
  argument).
- **Thumbnails**: `saveThumbnail` renders a clone of the saved document
  offscreen off the UI thread (bounded wait for async assets, `recover` around
  the software painter) and serializes thumbnail writes in the tie store.
- **Playback**: `tie.audio` taps call the opener; `pwplay.go` replaces the
  pwplay queue and settles it by content before Play (pwplay applies queue
  mutations asynchronously and keeps its queue across restarts). Downloads and
  pwplay calls run off the UI thread.
- **tie store**: `scene/store/tie` only treats `client.ErrNotFound` as "no
  document" (a transport error used to look like a conflict or a missing page);
  `LoadScript`/`SaveScript` keep sidecars inside the scene directory.

## tie apps (`tieapps/`, `app:<name>`)

Built-in scene apps: a fynerisor scene3 page (`scene.json` + `page.risor`)
embedded in the binary plus an optional Go host. tie-browser's `loadPage`
serves `app:<name>` from `tieapps.Get` (read-only, `Version: "builtin"`), and
`renderScene` asks `appHost` (`cmd/tie-browser/apps.go`) for the app's host:
its `Decls()` join `hostkit.DocDecls()`, the page gets `appLimits()` (5M steps,
2 s per event; stored scenes keep the 100k/250 ms default), and the `Attach`
hook stores the page so `Env.Emit` can `page.Dispatch` host answers from any
goroutine; Dispose cancels `Env.Ctx` and calls `Host.Close`. **Stored scenes
never get a host** — they are collection data anyone with write access can
change; apps are code we ship. Menu → Admin opens `app:admin`.

**admin** (`tieapps/admin`): `Targets` merges the tie config (TripleStoreURL,
per-collection TripleStoreURLs, FileHosts) with `~/.config/tie/admin.toml`
(`[[TripleStores]]`, `[[FileHosts]]`, `[[Runners]]`, `[[SMB]]`; an entry with
a matching URL replaces the tie-config one — that is how an admin account is
given; `TIE_RUNNER` fills in a runner). `collect` polls everything
concurrently (8 s timeout) — filehost/triplestore/tie-smb `GET /-/admin/stats`
(admin role; falls back to `/-/version` with a note), runner `/api/fleet`,
`/api/capabilities`, `/api/running`, `/api/queue`, `/api/stats` — and emits one
`onSnapshot` record whose shape `wire.go` decouples from the tie module
version. The host exposes only `refresh`, `every`, formatting helpers and the
harmless HostBase `fmtTime`/`copyText`/`confirm`: no file, exec or fetch.
`page.risor` is presentation only; its types must match `meta.state`.
Tests: `cmd/tie-browser/apps_test.go` (end-to-end against fake servers;
`TIE_ADMIN_SHOT=<dir>` renders every tab to PNG), `tieapps/admin/admin_test.go`.
