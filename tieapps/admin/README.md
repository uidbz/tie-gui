# tie admin

One page for the state of a tie installation, refreshed on a timer
(off / 5 s / 15 s / 60 s; default 15 s or `RefreshSeconds`):

```bash
tie-browser -home app:admin        # or Menu → Admin
```

| Tab | Shows |
|---|---|
| **Overview** | One card per kind — triplestores, filehosts (disk use), runners (jobs, CPU), SMB shares — coloured green / amber / red / grey, and every server with its state, version, uptime, memory, latency and a one-line note |
| **Filehosts** | Pick a filehost (or all): disk space, blobs and quarantine, read-cache hit rate, reaper state; every disk with mode, online state, use, blobs, scrub progress and a note (why it is offline, how to heal) |
| **Triplestores** | Loaded collections, entries, record files, server memory; per collection entries, records, file size, free slots, write queue, caches, I/O errors |
| **Runners** | Running and queued jobs, success rate, fleet CPU and memory in use; every runner's resources and capabilities; running and queued jobs; jobs per month |
| **SMB** | tie-smb shares: users and roles, targets, blob cache, pending writes, failed commits to recover |

## Which servers it shows

By default the triplestore and filehosts of your tie config
(`~/.config/tie/config.toml`): `TripleStoreURL`, any `[Collections.*]` with
its own `TripleStoreURL`, and every `[FileHosts.*]`. Runners and tie-smb are
not in the tie config, so list them in **`~/.config/tie/admin.toml`** (next to
the tie config). A runner can also come from `TIE_RUNNER`.

```toml
RefreshSeconds = 15

# An entry whose URL matches one from the tie config replaces it: the way to
# use an admin account for a server the tie config reaches as an uploader.
[[FileHosts]]
Name = "media"
URL = "https://<filehost>:1162"
Username = "ops"
Password = "…"

[[TripleStores]]
URL = "https://<triplestore>:1161"
Username = "ops"
Password = "…"

[[Runners]]
Name = "fleet"
URL = "https://<runner>"     # the seed; its /api/fleet lists the others

[[SMB]]
Name = "nas"
URL = "http://127.0.0.1:1163"  # tie-smb's StatusListen
Username = "ops"
Password = "…"
Insecure = false               # true skips TLS verification (any target)

# IgnoreTieConfig = true       # show only what is listed here
```

Keep `admin.toml` private (`chmod 600`): it holds passwords.

## What each server needs

| Server | Endpoint | Account |
|---|---|---|
| tie-filehost | `GET /-/admin/stats` | `Role = "admin"` |
| tie-triplestore | `GET /-/admin/stats` | `Role = "admin"` |
| tie-smb | `GET /-/admin/stats` on `StatusListen` | `Role = "admin"` in tie-smb's `[[Users]]` |
| runner | `GET /api/fleet`, `/api/capabilities`, `/api/running`, `/api/queue`, `/api/stats` | none (public reads) |

A server that answers but refuses the admin stats (older version, or an account
without the admin role) still shows as up, from `GET /-/version`, with a note
saying why the details are missing.

## How it works

The Go host (`host.go`, `collect.go`) polls every server concurrently with an
8-second timeout, normalizes the answers into flat records with a fixed set of
fields (`wire.go` declares the server reply shapes, so any server version
works), and sends them to the page as one `onSnapshot` event. The page
(`page.risor`) only presents: it formats, filters and colours. Credentials stay
in Go, and the page has no file, exec or network access of its own.

Edit `scene.json` directly, keeping `meta.state` identical to the types at
the top of `page.risor`; `go test ./cmd/tie-browser -run AdminApp` fails when
the page no longer compiles or the snapshot no longer fits.
