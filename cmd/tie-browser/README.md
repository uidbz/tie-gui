# tie-browser

A point-and-click browser for [tie](https://github.com/uidbz/tie) scenes, built
on [fynerisor](https://github.com/uidbz/fynerisor)'s scene runtime, the
`gui/scene3` Risor v3 page host (the scene3 prototype kernel) and the designer.

A scene is a directory in a tie collection:

```
tie:/scenes/home/
  scene.json      content-addressed, versioned in _prev
  page.risor      optional Risor v3 page program
  thumbnail.png   generated on save
```

- `scene.json` is a declarative page: x/y hotspots, layout containers, tie
  media components, actions and optional Risor v3 behaviour.
- Sidecars run **only on Risor v3**. tie-browser has no v2 kernel and no v2
  fallback: a page written against the old `page.Bind`/`page.Node` scripting
  API renders data-only and the compile error is reported. Rewrite it as a v3
  page program to restore behaviour.
- **Ctrl+E** (or the pencil) opens the in-place designer; **Done** validates,
  saves, indexes and reloads. **Ctrl+S** saves without leaving, including while
  an inspector field has focus. The live page (and its script runs) is closed
  while editing; Done reloads it.
- **Menu → Edit Page Script…** edits the sidecar in place. Saving writes
  `page.risor` (and adds `"script": "page.risor"` to the scene when it had
  none), then reloads. The page stays usable if the script has errors.
- The designer can add or edit a widget event handler. “+ handler” creates the
  `on_<node>_<event>` call action; “Edit handler” opens the sidecar at that
  handler (a v3 stub is inserted if it is missing). On save, unnamed call
  actions are named and the sidecar gains a stub for every call action.
- A sidecar is a Risor v3 page program: exported entry points receive
  `doc`, the host-owned `state` and the event, and return the next state plus
  the actions to apply:

  ```risor
  export const init = (doc: Doc, state: State): Outcome => ({
      state: state,
      actions: [{do: "set", node: "title", prop: "text", value: "Hello"}]
  });

  export const on_go_tapped = (doc: Doc, state: State, ev: Event): Outcome => ({
      state: state,
      actions: [{do: "navigate", to: "tie:/scenes/next"}]
  });
  ```

  tie-browser declares the page state as an open record (`map<any>`), so a
  page keeps whatever keys it needs between events. Actions (`set`, `hide`,
  `show`, `toggle`, `navigate`, `back`, `open`, `play`, `pause`, `status`,
  `append`, `rows`) are data; the imperative `node(id)` / `page()` handles
  expose the v2-parity reads and writes (`type`, `name`, `prop`, `props`,
  `place`, `children`, `parent`, `setName`, `setPlace`, `setRows`, `setCell`,
  `on`/`off`, and `page().find/root/title/values`).
- Props containing `${...}` are **bindings**, re-evaluated against the page
  state after every run: `"text": "count: ${count}"` reads `state.count`
  (`${state.count}` also works). Exact expressions keep their raw value for
  number/int/bool props.
- `node("id").on("changed", "on_id_changed")` registers a **named dynamic
  listener**; `node("id").off("changed")` removes it. The handler is an
  exported entry point, never a stored closure.
- `scene.parse(json)`, `scene.encode(doc)` and `scene.new()` are the pure
  document helpers; `scene.encode` serializes the same data-only Doc view
  scripts receive (event wiring is host state).
- Every scene event reaches v3 entry points: `tapped`, `doubleTapped`,
  `secondaryTapped`, `hoverIn`/`hoverOut` (with `x`/`y`), `changed`,
  `submitted`/`cancelled`, `selected`, `itemTapped`/`itemSelected` (with
  `item`/`value`), `cellTapped`, plus `shortcut`, `timer` and `page`. Handler
  actions `open`/`play` default to the event item, and `navigate` resolves
  relative targets against the scene URL.
- A v3 sidecar compiles before the page mounts. If compilation fails
  (including every legacy v2 script), the document mounts data-only and the
  error is shown in a banner and the status bar — a broken script never leaves
  a blank page.
- `(dirUID, scene-doc, hash)` is the current version pointer; `member-of`
  edges list the media a scene presents, `links-to` records scene navigation,
  so "which scenes use this photo?" and "what links here?" are tie queries.
- The generated `thumbnail.png` is stored on the directory and refreshed after
  each save (best effort: asset loads get a short window to finish).

## Run

```sh
go run ./cmd/tie-browser
go run ./cmd/tie-browser -config work -collection main
go run ./cmd/tie-browser -home tie:/scenes/house/living-room
```

The first run creates `tie:/scenes/home` with a starter page, but only when
the scene directory does not exist at all: a directory that exists without a
document is reported instead of being overwritten. Loading happens in the
background, so the window appears immediately even when the triplestore is
unreachable (an error panel with Retry is shown).

`tie.audio` `play` actions stream the blob to a pwplay-server (`-pwplay`,
default `http://localhost:8080`); tapping a `tie.audio` card plays it even
without an explicit action. Playback replaces the pwplay queue and waits for
the async queue mutation to settle, so the tapped track actually starts.
Images/documents and the `tie.video` card use the system handler; downloads
run off the UI thread.

## Built-in apps

`app:<name>` opens a scene app compiled into the binary (`tieapps/`), e.g.
`tie-browser -home app:admin` or Menu → **Admin**: the status of every tie
server in your config — see [`tieapps/admin/README.md`](../../tieapps/admin/README.md).
Apps are read-only and, unlike stored scenes, may have a trusted Go host.

## Components

The `tie.*` family is registered by `scene/render/tie`:
`tie.image`, `tie.gallery`, `tie.collection`, `tie.tags`, `tie.related`,
`tie.document`, `tie.audio`, `tie.video`. The designer palette picks them up
automatically; `tie.gallery` runs a live tag query through the collection.

## Status

Implemented: scene pages over tie hosted on the Risor v3 scene kernel with the
v2-parity event/action/handle surface, `${...}` state bindings, named dynamic
listeners (`node.on/off`), the `scene.parse/encode/new` helpers, home scene,
Ctrl+E/F4 designer with tie components and assets, save with conflict handling
and a persistent save indicator, queued/coalesced saves, member/link indexing,
thumbnails,
media/scene asset pickers, pwplay audio playback, in-place sidecar editing,
and a touch-first designer layout. The story map loads linked scenes.

Roadmap: native mpv video surfaces and richer tag/chip pickers.
