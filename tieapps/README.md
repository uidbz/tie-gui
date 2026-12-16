# tieapps — built-in scene apps

A **tie app** is a fynerisor scene3 page — `scene.json` plus a `page.risor`
sidecar — compiled into the binary, with an optional trusted Go host.
tie-browser opens one as `app:<name>`:

```bash
tie-browser -home app:admin        # or Menu → Admin
```

| App | What |
|---|---|
| [`admin/`](admin/) | Status and statistics of every tie server in your config: triplestores, filehosts, runner fleets, tie-smb shares |

## Why apps are different from stored scenes

A scene stored in a tie collection is *data*: anyone with write access to the
collection can change it, so tie-browser gives such pages no host capabilities
(no files, no network, no exec). An app is *code shipped with the binary*, so
it may bring a host. The admin app's host, for instance, talks to tie servers
with the credentials from your tie config — and the credentials never reach
the script. App pages are read-only: the designer does not open them.

## Anatomy of an app

```
tieapps/
  tieapps.go          App, Env, Host, Register/Get/List
  admin/
    scene.json        the page document (layout, components, event wiring)
    page.risor        the v3 sidecar: presentation only
    admin.go          //go:embed + tieapps.Register in init()
    host.go           the host() record the script calls
    collect.go …      the Go work behind it
```

- **Register** from the package's `init`, and link it into a binary with a
  blank import (`import _ "github.com/uidbz/tie-gui/tieapps/admin"`).
- **`NewHost(env)`** builds one host per open page. `env` carries the Fyne
  window, the user's tie config and its directory (where an app keeps its own
  settings file), a context cancelled when the page closes, and `Emit`, which
  dispatches a synthetic event to a named page handler from any goroutine.
- **The host's `Decls()`** are added to the page environment — normally one
  `scene3.HostDecl("Host", "host", …)` record. Expose only what the page needs;
  the admin host deliberately offers no file, exec or fetch methods.
- **Async work answers as events.** A host method starts work and returns at
  once; the result arrives as `Emit("onSomething", record)`, handled by an
  exported entry point whose parameter type the script declares. Records are
  `map[string]any` with `int64`, `float64`, `string`, `bool`, `[]any` values,
  and every field the script's type names must be present.
- **Typed state.** Declare the state record in `meta.state` (and its initial
  value in `meta.initial`); keep it identical to the script's types.
- **Budget.** App pages get a larger per-event budget than stored scenes
  (tie-browser `appLimits`: 5M steps, 2 s), because they render whole tables
  per event.

## Writing the script (Risor v3 notes)

- No loops, no `function`, no `switch`: arrows, `map`/`filter`, `match` with
  comma-separated arms and a `_ =>` default.
- `const` lines end with `;`, declarations are use-after-declare, and a record
  literal in final position needs parentheses: `({state: s, actions: a})`.
- Annotate action helpers with `: Action` / `: Action[]`, or the checker merges
  the literals into one record that is no longer an `Action`.
- Read optional event fields with `ev?.value ?? ""`.
- Formatting (bytes, durations, thousands) is easiest as host helpers; the
  admin host's `bytes`, `dur`, `num`, `pct`, `ago`, `frac` are examples.

## Testing

`cmd/tie-browser/apps_test.go` opens `app:admin` the way a user does, against
fake servers, and fails if the page does not compile or the snapshot does not
arrive. `TIE_ADMIN_SHOT=<dir> go test ./cmd/tie-browser -run AdminAppScreenshots`
renders every tab to PNG for looking at the design.
