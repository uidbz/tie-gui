// Package offline provides the shared "available offline" layer for the tie
// GUI apps (tie-view, tie-audio).
//
// The design rests on tie's direct mode (client.Config.TripleStoreFile): a
// local .tie database file served by the full tie webservice in-process. The
// offline store is therefore a real tie collection holding a *copy* of the
// triples for the pinned items — every query, the virtual-FS tree, tags and
// search work against it unchanged. Apps switch between server and offline by
// overwriting their live *client.TieClient with the store's direct-mode
// client (the same struct-overwrite pattern used for collection switches).
//
// Only the closure of pinned subjects is mirrored: a pinned image is itself
// (its triples, its blob, its cached thumbnail blob); a pinned directory is
// its whole subtree. This keeps the local association index — which tiedb
// keeps in RAM even in disk-backed mode — small enough for a phone, where the
// full collection may hold millions of items.
//
// Blobs (originals, thumbnails, audio tracks) live in a content-addressed
// BlobStore beside the .tie file, sharded like the gallery thumbnail cache.
// Pins, sync state and resolved archive members are recorded as triples in
// the local collection itself (relations "offline-*"), so the store is
// self-describing and pin lists come from a normal query.
package offline

// Relations written into the local collection. They are never copied from the
// remote: the mirror filters them out.
const (
	// RelPin marks a pinned subject; the value is the pin kind below.
	RelPin = "offline-pin"
	// RelLabel carries a human-readable label for the pin (album title,
	// folder name) so pin lists render without extra lookups.
	RelLabel = "offline-label"
	// RelSyncedAt records the unix time of the last fully successful sync.
	RelSyncedAt = "offline-synced-at"
	// RelSyncError records the last sync failure message, cleared on success.
	RelSyncError = "offline-sync-error"
	// RelMember records the content hashes of archive members extracted for
	// offline playback (audio archives resolve lazily; the hashes keep their
	// blobs referenced by the prune pass).
	RelMember = "offline-member"
)

// Pin kinds stored as RelPin values.
const (
	// KindSubject pins one subject: a single image, file, or archive blob.
	KindSubject = "subject"
	// KindDir pins a virtual-FS directory recursively.
	KindDir = "dir"
	// KindAlbum pins an audio album (directory or archive) for offline
	// playback; semantically a dir pin with audio semantics.
	KindAlbum = "album"
	// KindPlaylist pins a playlist subject: the playlist row, its entry
	// tracks (blobs included) and their album rows, so a saved queue plays
	// end to end offline.
	KindPlaylist = "playlist"
)

// mediaTypeExt maps a media-type triple value to the file extension pwplay's
// decoder needs when handed a local path. Formats pwplay cannot decode map to
// "" so callers can refuse them early.
func mediaTypeExt(mediaType string) string {
	switch mediaType {
	case "audio/flac", "audio/x-flac":
		return ".flac"
	case "audio/mpeg", "audio/mp3", "audio/x-mp3":
		return ".mp3"
	case "audio/wav", "audio/x-wav", "audio/wave":
		return ".wav"
	case "audio/ogg", "audio/vorbis", "application/ogg":
		return ".ogg"
	case "audio/opus", "audio/x-opus+ogg", "audio/ogg;codecs=opus":
		return ".opus"
	}
	return ""
}

// MediaTypeExt is the exported form, used by playback integrations to build
// local queue paths.
func MediaTypeExt(mediaType string) string { return mediaTypeExt(mediaType) }
