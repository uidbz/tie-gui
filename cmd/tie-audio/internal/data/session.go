// Package data holds the live tie + pwplay clients and (later) the album/track
// query layer that maps tie metadata onto the browser and playback UI.
package data

import (
	"errors"
	"sync"

	pwclient "github.com/uidbz/tie/tieaudio/client"
	tieclient "github.com/uidbz/tie/client"

	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/config"
	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/playback"
	"github.com/uidbz/tie-gui/offline"
	"github.com/uidbz/tie-gui/tieconfig"
)

// Session bundles the app config with the live tie and pwplay clients plus the
// playback backend they drive. It is rebuilt whenever the user changes
// settings.
type Session struct {
	Cfg     config.AppConfig
	Tie     *tieclient.TieClient
	Pwplay  *pwclient.Client
	Backend playback.PlaybackBackend
	// Collection is the [Collections] entry name the tie client is bound to
	// (the app's own profile selection), tracked so the connection editor can
	// preselect it.
	Collection string
	// BackendErr records a failed local-backend construction (the session
	// fell back to the pwplay remote); nil when the configured backend is
	// in use.
	BackendErr error
	// Mirror is this app's offline store for the current collection (nil
	// when the session was built without an offline manager, or the store
	// failed to open — OfflineErr then). It answers pin lists and download
	// actions in both modes; OfflineMode decides whether tie queries go to
	// it instead of the server.
	Mirror     *offline.Store
	OfflineErr error

	// archives caches resolved audio-archive track lists, keyed by
	// "archiveHash@hostURL" (see archiveTracks). Guarded by archivesMu:
	// album loading runs on background goroutines. archiving coalesces
	// concurrent resolutions of the same archive (single-flight).
	archivesMu sync.Mutex
	archives   map[string][]Track
	archiving  map[string]*archiveFlight

	// discUp caches disc folder → album lookups (discFolderAlbum).
	discMu sync.Mutex
	discUp map[string]string

	// thumbHints remembers each listed album's thumbnail hash (from the
	// query-expanded rows), so cover resolution skips a Get per tile.
	thumbHints sync.Map // uid → thumbHash

	// mediaTypes caches hash → media-type triple lookups for offline
	// playback-path resolution (the local store answers cheaply, but a queue
	// poll should not repeat even that per track).
	mediaTypes sync.Map // hash → string

	// cueData caches each album's cue discovery (parsed sheets + audio file
	// listing), keyed "albumUID@hostURL"; cueSheets caches cue parses by
	// content hash. Guarded by cueMu: album loads run on background goroutines.
	cueMu     sync.Mutex
	cueData   map[string]*cueAlbumData
	cueSheets map[string]*CueSheet

	// libMu guards the fallback library listing used to group releases before
	// the store has a release-group subject for them.
	libMu     sync.Mutex
	libAlbums []Album
	libLoaded bool
}

// NewSession constructs the tie and pwplay clients and the playback backend
// from the given app config. The tie client binds the app's own collection
// selection (Cfg.TieCollection, preferring DefaultTieCollection when unset)
// rather than the tie config's shared DefaultCollection.
//
// The backend follows Cfg.Backend: the pwplay remote, or the on-device
// engine (pwplay player) for BackendLocal. When local construction fails the
// session falls back to the remote so the app stays usable, and BackendErr
// records the failure for the UI to surface.
//
// Both are wrapped with playback.Serialized: the backend contract is "one
// action at a time", but the UI fires actions from fresh goroutines per
// click beside the continuous status poll — serialization keeps PlayAlbum
// settles, queue moves and polls from interleaving.
func NewSession(cfg config.AppConfig) *Session {
	return NewSessionWith(cfg, nil)
}

// NewSessionWith is NewSession with the app's offline store manager. When
// cfg.Offline is set the session binds the manager's direct-mode client for
// the app's collection — every query, the FS tree and the tag lists answer
// from the pinned mirror — and forces on-device playback (the pwplay-server
// sits next to the tie server, unreachable by definition offline). A failed
// store open falls back to the remote and records the reason in OfflineErr.
func NewSessionWith(cfg config.AppConfig, mgr *offline.Manager) *Session {
	tieCfg := config.LoadTieConfig(cfg.TieConfig)
	collection := tieconfig.AppCollection(tieCfg, cfg.TieCollection, config.DefaultTieCollection)
	pw := pwclient.New(cfg.PwplayServer)
	s := &Session{
		Cfg:        cfg,
		Pwplay:     pw,
		Backend:    playback.Serialized(playback.NewAudioRemote(pw)),
		Collection: collection,
	}
	if cfg.Offline {
		if mgr == nil {
			s.OfflineErr = errors.New("offline store unavailable")
		} else if store, err := mgr.Store(collection); err != nil {
			s.OfflineErr = err
		} else {
			s.Mirror = store
			s.Tie = store.Client
		}
	} else if mgr != nil {
		// Online, but the mirror still answers pin lists, badges and
		// download management. A failed open just hides those features.
		if store, err := mgr.Store(collection); err == nil {
			s.Mirror = store
		} else {
			s.OfflineErr = err
		}
	}
	if s.Tie == nil {
		s.Tie = tieclient.NewTieClientFor(tieCfg, collection)
	}
	backend := cfg.Backend
	if cfg.Offline {
		backend = config.BackendLocal
	}
	if backend == "" {
		backend = config.DefaultBackend()
	}
	if backend == config.BackendLocal {
		cachePath, cacheStream := newSessionPlaybackCache(s)
		if lb, err := playback.NewLocal(config.PlayLogPath(), cachePath, cacheStream); err == nil {
			s.Backend = playback.Serialized(lb)
		} else {
			s.BackendErr = err
		}
	}
	return s
}

// UseOffline attaches the offline store manager to a freshly built session,
// before any goroutine uses it (App.NewApp; main's startup session). When
// offline mode is on it also rebinds the tie client to the mirror — legal
// only at construction, exactly once. Live sessions never rebind: they are
// rebuilt (applySession) instead.
func (s *Session) UseOffline(mgr *offline.Manager) {
	if mgr == nil || s.Mirror != nil {
		return
	}
	store, err := mgr.Store(s.Collection)
	if err != nil {
		s.OfflineErr = err
		return
	}
	s.Mirror = store
	s.OfflineErr = nil
	if s.Cfg.Offline {
		s.Tie = store.Client
	}
}
func (s *Session) PingPwplay() error {
	_, err := s.Pwplay.Status()
	return err
}

// NOTE: there is deliberately no SetCollection/SetTieConfig here. A live
// Session is never rebound in place: that struct-overwrite pattern races with
// every background goroutine reading through the same *TieClient. Connection
// and collection changes build a NEW Session (config.AppConfig carries the
// choice) and the UI adopts it (App.applySession/adoptSession); in-flight
// operations keep using the old session and their pages drop the results.
