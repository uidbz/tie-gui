# Offline mode (downloaded content)

tie-view, tie-audio and tie-fm can **pin** images, folders, albums and
playlists to disk so they stay readable and playable when the tie server is
gone — "Bandcamp-style" downloads.

Each app keeps its own offline folder (under its config/state directory,
e.g. `~/.config/tie-view/offline/`, `~/.local/state/tie-audio/offline/`,
`~/.config/tie-fm/offline/`). Inside it lives one **mirror** per tie
collection — a real `.tie` database holding only the triples of the pinned
items and their closure — plus a shared content-addressed blob store with
the downloaded files and thumbnails. Downloads are per app: pinning in
tie-view does not fill tie-audio's copy.

## Downloading

- **tie-view** — the ☰ menu offers *Download image* (the displayed image),
  *Download folder* (the browsed directory, recursively; you are asked after
  a size estimate) and *Remove image download*. *Show downloaded* opens a
  gallery of everything pinned.
- **tie-audio** — an album (or playlist) tile's menu has *Download for
  offline…*; its info page carries the same button (✓ once downloaded, with
  a retry icon after a failed sync) and a Remove button. The ☰ menu's
  *Downloaded albums* shows the manifest, and the startup page can be set
  to it. A playlist download pulls the playlist itself, its entry tracks
  (blobs included) and their album rows — not whole albums.
- **tie-fm** — the context menu on `tie:` rows has *Download for offline…*
  (a directory pins its whole subtree; the whole multi-selection when the
  clicked row is part of it), plus *Re-download* / *Remove download* once
  pinned.

A cancelled or failed download stays as an **incomplete pin** (a retry icon)
so it can be retried or removed. Re-downloading is the update path:
everything is content-addressed and idempotent.

## Working offline

Toggle *Work offline* (☰ menu in tie-view/tie-audio, the tie-fm Menu). The
app then answers every query, the file tree and the tag lists from the
mirror, and reads content from the blob store — pinned images display,
pinned albums play (tie-audio switches to on-device playback automatically),
pinned folders browse in tie-fm, and preview grids thumbnail from the local
originals. Unpinned content is simply not there. The choice is remembered
across restarts.

## Edits made offline go back (write-back)

Tags, ratings and favorite-tag curation made while offline are written to
the mirror and **replayed to the server when you go back online** (also at
app start, and before any re-download of an edited subject). The replay
diffs the mirror against the snapshot taken at the last sync:

- Conflicts are last-writer-wins per triple: if the server changed the same
  tag while you were away, your offline edit lands on top.
- A subject deleted on the server while you were away is skipped — its
  offline edits die with it, it is not resurrected.
- tie-audio's **play history** is not written to the mirror: plays made
  offline stay in the local play log and are recorded to the server after
  reconnecting.
- Playlist *edits* (reordering, adding tracks to a playlist) are not
  replayed; playlists are downloadable, not editable offline.

## Disk space

- Removing a download unpins it and deletes the blobs no remaining pin needs.
- At startup each app garbage-collects its offline folder: blobs no mirror
  references anymore, and mirror stores of collections that were removed or
  renamed in the tie config.

## Caveats

- The mirror holds only the pinned closure — offline search sees pinned
  items plus the mirrored tag registry, not the whole collection.
- Offline write-back covers tags/ratings/favorites only; importing new files
  or uploading thumbnails requires the server.
- A cue-sheet album pinned offline plays the image blob from the segment
  start; the cue sheet itself rides along only if it was mirrored as part of
  the pin.
