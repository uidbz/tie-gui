package data

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/uidbz/tie/client"
	"github.com/uidbz/tie/io/archivelib"
	"github.com/uidbz/tie/io/putlib"
	"github.com/uidbz/tie/metadata/tag"

	"github.com/uidbz/tie-gui/offline"
)

// archiveTracks resolves an audio-archive album to its playable tracks.
//
// An audio-archive is a single blob (a zip of a ripped album, say), so its
// tracks have no content address of their own until one is minted here: the
// archive is downloaded, each audio member is extracted, and its content hash
// (the same HighwayHash every tie client computes) is uploaded to the
// filehost when missing. Playback then streams the member like any other tie
// blob (baseURL/hash), which keeps pwplay — wherever it runs — fetching from
// the filehost rather than from this device. The upload happens once ever
// per member; the resolved track list is cached per session (keyed by
// archive hash and host), so re-opening the album costs nothing and even an
// app restart only re-downloads the archive to re-run the existence checks.
//
// The whole archive blob plus one member are held in memory at a time — the
// same order of footprint as tie-view's archive browsing.
func (s *Session) archiveTracks(a Album) ([]Track, error) {
	host := s.Host()
	if host.URL == "" && !s.OfflineMode() {
		return nil, errors.New("no filehost configured")
	}
	key := a.UID + "@" + host.URL
	s.archivesMu.Lock()
	if cached, ok := s.archives[key]; ok {
		s.archivesMu.Unlock()
		// Hand out a copy: the cached slice is shared, and callers sort or
		// filter in place would corrupt each other.
		return slices.Clone(cached), nil
	}
	// Single-flight: concurrent opens of the same archive (album view + the
	// Play-album/drag-to-queue action) must trigger exactly one blob
	// download, not one per goroutine.
	if fl, ok := s.archiving[key]; ok {
		s.archivesMu.Unlock()
		<-fl.done
		return slices.Clone(fl.tracks), fl.err
	}
	fl := &archiveFlight{done: make(chan struct{})}
	if s.archiving == nil {
		s.archiving = map[string]*archiveFlight{}
	}
	s.archiving[key] = fl
	s.archivesMu.Unlock()

	fl.tracks, fl.err = s.resolveArchive(a, host)
	s.archivesMu.Lock()
	if fl.err == nil {
		if s.archives == nil {
			s.archives = make(map[string][]Track)
		}
		s.archives[key] = fl.tracks
	}
	delete(s.archiving, key)
	s.archivesMu.Unlock()
	close(fl.done)
	return slices.Clone(fl.tracks), fl.err
}

// archiveFlight coalesces concurrent resolutions of one archive.
type archiveFlight struct {
	done   chan struct{}
	tracks []Track
	err    error
}

// resolveArchive does archiveTracks' work on a cache miss.
func (s *Session) resolveArchive(a Album, host client.FileHost) ([]Track, error) {
	blob, err := s.fetchBlob(a.UID)
	if err != nil {
		return nil, fmt.Errorf("downloading archive: %w", err)
	}
	members, err := archivelib.List(bytes.NewReader(blob))
	if err != nil {
		return nil, fmt.Errorf("listing archive members: %w", err)
	}

	pc := putlib.PutConfig{Client: client.HTTPClientFor(host), Store: host.Store}

	// memberTrack keeps the member's directory alongside its track so the
	// sort below can keep multi-disc archives (one subdirectory per disc)
	// grouped: disc directory first, then track number, then filename.
	type memberTrack struct {
		dir   string
		track Track
	}
	var mts []memberTrack
	var cueMembers []struct {
		name string
		data []byte
	}
	var coverName string // best cover-image member so far (see coverScore)
	coverScore := -1
	var coverData, embeddedCover []byte
	for _, m := range members {
		// A cue sheet inside the archive describes one member image as an
		// album (single-image rips zipped as-is). It is not media itself, so
		// collect it before the kind switch.
		if strings.EqualFold(path.Ext(m.Name), ".cue") {
			if data, err := readArchiveMember(blob, m.Name); err == nil {
				cueMembers = append(cueMembers, struct {
					name string
					data []byte
				}{name: m.Name, data: data})
			}
			continue
		}
		switch m.Kind {
		case archivelib.Audio:
			data, err := readArchiveMember(blob, m.Name)
			if err != nil {
				return nil, fmt.Errorf("extracting %s: %w", m.Name, err)
			}
			hash, err := pc.AddressOf(bytes.NewReader(data))
			if err != nil {
				return nil, fmt.Errorf("hashing %s: %w", m.Name, err)
			}
			t := Track{Hash: hash, Filename: path.Base(m.Name), AlbumUID: a.UID, Size: int64(len(data))}
			if mt := archiveMemberMediaType(m.Name); mt != "" {
				t.MediaType = mt
			}
			if meta, err := tag.ReadFrom(bytes.NewReader(data)); err == nil {
				t.Title = meta.Title()
				t.Artist = meta.Artist()
				t.Album = meta.Album()
				if y := meta.Year(); y > 0 {
					t.Year = strconv.Itoa(y)
				}
				if n, _ := meta.Track(); n > 0 {
					t.TrackNo = n
				}
				t.Duration = meta.Duration().Seconds()
				// First embedded picture wins when the archive carries no
				// cover image file.
				if embeddedCover == nil {
					if pic := meta.Picture(); pic != nil {
						embeddedCover = pic.Data
					}
				}
			}
			if err := s.makeMemberPlayable(a.UID, pc, host, hash, data, m.Name); err != nil {
				return nil, fmt.Errorf("making %s playable: %w", m.Name, err)
			}
			mts = append(mts, memberTrack{dir: path.Dir(m.Name), track: t})
		case archivelib.Image:
			if score := coverScoreOf(m.Name); score > coverScore {
				coverScore = score
				coverName = m.Name
			}
		}
	}
	if len(mts) == 0 {
		return nil, errors.New("archive contains no audio tracks")
	}
	sort.Slice(mts, func(i, j int) bool {
		if mts[i].dir != mts[j].dir {
			return mts[i].dir < mts[j].dir
		}
		if mts[i].track.TrackNo != mts[j].track.TrackNo {
			return mts[i].track.TrackNo < mts[j].track.TrackNo
		}
		return mts[i].track.Filename < mts[j].track.Filename
	})
	tracks := make([]Track, 0, len(mts))
	for _, mt := range mts {
		tracks = append(tracks, mt.track)
	}

	// Cue sheets inside the archive turn one member image into many logical
	// tracks, exactly like a directory rip.
	if len(cueMembers) > 0 {
		d := &cueAlbumData{}
		for _, cm := range cueMembers {
			sheet, err := ParseCue(bytes.NewReader(cm.data))
			if err != nil {
				continue
			}
			hash, _ := pc.AddressOf(bytes.NewReader(cm.data))
			d.sheets = append(d.sheets, cueSource{
				hash: hash, dir: path.Dir(cm.name), sheet: sheet,
			})
		}
		for _, mt := range mts {
			dir := mt.dir
			if dir == "." {
				dir = ""
			}
			d.files = append(d.files, albumTreeFile{
				file: client.File{
					Uid:      mt.track.Hash,
					Filename: mt.track.Filename,
					TieType:  client.TieAudioFile,
				},
				rel:  path.Join(dir, mt.track.Filename),
				dir:  dir,
				disc: discNumber(path.Base(dir)),
			})
		}
		tracks = mergeCueTracks(tracks, d)
	}

	// Cover, best effort: the archive's own thumbnail relation is what the
	// cover wall and CoverBytesForUID read, so storing it once gives every
	// machine (and tie-view) the artwork. Only runs when the archive has no
	// thumbnail yet.
	if a.ThumbHash == "" {
		if coverName != "" {
			coverData, err = readArchiveMember(blob, coverName)
			if err != nil {
				coverData = nil
			}
		}
		if coverData == nil {
			coverData = embeddedCover
		}
		if coverData != nil {
			s.coverThumbnail(a.UID, coverData)
		}
	}
	return tracks, nil
}

// archiveMemberMediaType maps a member filename to the media type tie records
// for standalone imports, so an archive track's format summary matches a dir
// rip's.
func archiveMemberMediaType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".flac":
		return "audio/flac"
	case ".mp3":
		return "audio/mpeg"
	case ".ogg", ".oga":
		return "audio/ogg"
	case ".opus":
		return "audio/opus"
	case ".wav":
		return "audio/wav"
	case ".m4a":
		return "audio/mp4"
	case ".aac":
		return "audio/aac"
	case ".ape":
		return "audio/x-ape"
	}
	return ""
}

// readArchiveMember extracts one member's bytes from an in-memory archive.
func readArchiveMember(blob []byte, name string) ([]byte, error) {
	rc, err := archivelib.Open(bytes.NewReader(blob), name)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

// coverScoreOf ranks an image member as an album cover with the same rules
// every other resolver uses (client.CoverNameScore). -1 in the caller leaves a
// previously scored candidate in place.
func coverScoreOf(name string) int {
	return client.CoverNameScore(name)
}

// makeMemberPlayable makes an extracted archive member fetchable: online it
// uploads the blob to the filehost when missing (the upload is once ever per
// member, shared by every machine); offline it stores the bytes in the pinned
// mirror's blob store and records the archive's offline-member triple so the
// prune pass keeps the member while the archive stays pinned.
func (s *Session) makeMemberPlayable(archiveUID string, pc putlib.PutConfig, host client.FileHost, hash string, data []byte, name string) error {
	if !s.OfflineMode() {
		return ensureBlob(pc, host, hash, data, name)
	}
	if !s.Mirror.Blobs.Exists(hash) {
		if err := s.Mirror.Blobs.PutBytes(hash, data); err != nil {
			return err
		}
	}
	row, err := s.Tie.Get(archiveUID)
	if err != nil {
		return nil // the member is playable; the bookkeeping can wait
	}
	for _, v := range row.Attributes[offline.RelMember] {
		if v == hash {
			return nil
		}
	}
	if _, err := s.Tie.Add(archiveUID, offline.RelMember, hash); err != nil {
		fmt.Println("offline: record archive member:", err)
	}
	return nil
}

// ensureBlob makes hash fetchable from the filehost, uploading data when the
// blob is absent. The existence check is a HEAD request, so a member that any
// client has already extracted costs one round-trip and no bytes.
func ensureBlob(pc putlib.PutConfig, host client.FileHost, hash string, data []byte, name string) error {
	ok, err := blobExists(pc.Client, host.URL, hash)
	if err != nil {
		return err
	}
	if ok {
		return nil
	}
	item := pc.UploadMultipart(client.FileHostClient(host), hash, bytes.NewReader(data), len(data), name)
	if item.ErrorMsg != "" {
		return errors.New(item.ErrorMsg)
	}
	if item.Hash != hash {
		return fmt.Errorf("checksum mismatch uploading %s", name)
	}
	return nil
}

// blobExists reports whether the filehost holds hash, via a HEAD request
// (200 present, 404 absent; anything else is an error, not an absence).
func blobExists(hc *http.Client, baseURL, hash string) (bool, error) {
	req, err := http.NewRequest(http.MethodHead, baseURL+"/"+hash, nil)
	if err != nil {
		return false, err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	default:
		return false, fmt.Errorf("filehost stat %s: unexpected status %s", hash, resp.Status)
	}
}
