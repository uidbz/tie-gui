package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"fyne.io/fyne/v2"

	"github.com/uidbz/tie/client"
	"github.com/uidbz/tie/io/archivelib"
	"github.com/uidbz/tie/io/getlib"

	"github.com/uidbz/tie-gui/gallery"
	"github.com/uidbz/tie-gui/offline"
	"github.com/uidbz/tie-gui/tiethumb"
)

// tieHostName names the filehost to fetch content from, set by the -host
// flag. Empty means the default resolution in tiethumb.FileHost.
var tieHostName string

// galleryGen numbers gallery content replacements: tag/rating queries, tree
// and directory browsing, archive browsing, tie: URLs and startup loads all
// go through fetchGallery. A fetch whose generation is no longer current —
// the user picked another tag, opened another directory or switched
// collections while it was in flight — is dropped whole, so the last
// *completion* can no longer overwrite the last *request*.
var galleryGen atomic.Uint64

// fetchGallery runs fetch (store queries, archive downloads) on a background
// goroutine and installs its result as the gallery contents in one UI pass.
// It replaces the old `ReadCustomAsync(fetch); viewer.ChangeGallery()` shape:
// ChangeGallery waits for pending fetches, so calling it on the UI goroutine
// froze the window for the whole query (or archive blob download). Here the
// fetch is done before ChangeGallery runs, and superseded fetches never
// reach the gallery at all.
func fetchGallery(viewer *gallery.Gallery, fetch func() []gallery.CustomReader) {
	fetchGalleryPost(viewer, fetch, nil)
}

// fetchGalleryPost is fetchGallery with a post hook: post runs on the UI
// goroutine in the same pass that installs the readers (after
// ChangeGallery), e.g. to select and open one entry of a listing.
func fetchGalleryPost(viewer *gallery.Gallery, fetch func() []gallery.CustomReader, post func(readers []gallery.CustomReader)) {
	gen := galleryGen.Add(1)
	go func() {
		readers := fetch()
		if readers == nil {
			return // fetch failed and logged; keep the current gallery
		}
		fyne.Do(func() {
			if gen != galleryGen.Load() {
				return // superseded by a newer gallery change
			}
			viewer.CustomReaders = readers
			viewer.ReadCustom(readers)
			viewer.ChangeGallery()
			if post != nil {
				post(readers)
			}
		})
	}()
}

// tieFileHost resolves the filehost used to fetch tie content: the host
// named by -host when given, otherwise the default resolution (the "fast"
// host, else the first configured default host).
func tieFileHost(tc *client.TieClient) client.FileHost {
	if tieHostName != "" {
		// Validated against the config at startup, so this always hits.
		return tc.Config.FileHosts[tieHostName]
	}
	return tiethumb.FileHost(tc)
}

type tieReader struct {
	host client.FileHost
	// clientMu guards the lazily-created HTTP client: thumbnail workers and
	// the asynchronous single-image loader can call GetReader concurrently on
	// the same reader.
	clientMu sync.Mutex
	client   *http.Client
	hash     string
	// thumbMu guards thumbHash and dimensions: tile loader workers write
	// them via SetThumbCache while a new gallery's fetch (and the tree's
	// shared reader cache) can read them concurrently.
	thumbMu sync.Mutex
	// thumbHash is the content hash of the filehost-cached thumbnail, learned
	// from the query's expanded attributes or after uploadTieThumbnail.
	thumbHash string
	// dimensions is the original image size as "WxH", pre-populated from the
	// query's expanded attributes so placeholder tiles have the correct aspect
	// ratio before the thumbnail blob is fetched.
	dimensions string
	// filename is the original filename from tie metadata, pre-populated from
	// the query's expanded attributes for display in the gallery label.
	filename string
	isVideo  bool
	// tags and rating cache the image's tie tags and 1-5 rating (0 =
	// unrated): seeded from the query's expanded attributes for tag/rating
	// queries (tagsKnown = true), left unknown for directory listings, and
	// kept current by the quick tag bar. UI-goroutine state once the reader
	// is handed to the gallery.
	tags      []string
	rating    int
	tagsKnown bool
	// blobs is the offline mirror's blob store when this reader was built
	// through an offline (direct-mode) client: content is then read from
	// disk by hash — there is no filehost — and only pinned hashes resolve.
	blobs *offline.BlobStore
	// mediaType is the blob's media-type triple ("video/mp4"), taken from
	// the query row when known; it lets offline video playback name its
	// local file with the extension libmpv needs.
	mediaType string
}

// setTags replaces the cached tag list and marks the cache known.
func (t *tieReader) setTags(tags []string) {
	t.tags = append([]string(nil), tags...)
	t.tagsKnown = true
}

// setRating replaces the cached rating and marks the cache known.
func (t *tieReader) setRating(rating int) {
	t.rating = rating
	t.tagsKnown = true
}

// Dimensions implements gallery.DimensionProvider. It parses the "WxH" string
// stored in tie metadata and returns the original image pixel dimensions.
// Returns (0, 0) when no dimensions have been stored yet.
func (t *tieReader) Dimensions() (int, int) {
	t.thumbMu.Lock()
	defer t.thumbMu.Unlock()
	w, h, ok := tiethumb.ParseDimensions(t.dimensions)
	if !ok {
		return 0, 0
	}
	return w, h
}

// ThumbHash implements tiethumb.ThumbReader: the content hash of the
// filehost-cached thumbnail, pre-populated from the query's expanded
// attributes or after the thumbnailer generated one.
func (t *tieReader) ThumbHash() string {
	t.thumbMu.Lock()
	defer t.thumbMu.Unlock()
	return t.thumbHash
}

// SetThumbCache implements tiethumb.ThumbReader: records the thumbnail hash
// (and, when non-empty, the "WxH" dimensions) the thumbnailer just resolved
// or generated, so later lookups skip the Get round-trip.
func (t *tieReader) SetThumbCache(thumbHash, dimensions string) {
	t.thumbMu.Lock()
	defer t.thumbMu.Unlock()
	t.thumbHash = thumbHash
	if dimensions != "" {
		t.dimensions = dimensions
	}
}

// IsVideo implements gallery.VideoFile so ReadCustom can set InputIsVideo.
func (t *tieReader) IsVideo() bool { return t.isVideo }

// StreamURL implements gallery.VideoStreamer. It returns the direct HTTP URL
// for this entry so libmpv can stream without downloading the blob first.
// The tie filehost URL scheme is: baseURL + "/" + contentHash.
//
// A filehost that requires credentials gets them in the URL's userinfo:
// libmpv's ffmpeg demuxer parses userinfo and sends HTTP Basic Auth, and that
// is the only channel a bare stream URL has. A filehost running
// AnonymousAccess = "none" answers 401 otherwise, and openTieVideo only falls
// back to downloading the blob when the URL is *empty* — a 401 URL is non-empty,
// so without this the video window opens and never plays.
func (t *tieReader) StreamURL() string {
	if t.blobs != nil {
		// Offline: libmpv can play the pinned blob straight from disk when
		// its media type names an extension; otherwise the caller falls
		// back to copying GetReader's bytes to a temp file.
		if ext := offline.MediaTypeExt(t.mediaType); ext != "" {
			if p, err := t.blobs.PlaybackPath(t.hash, ext); err == nil {
				return p
			}
		}
		return ""
	}
	if t.host.URL == "" {
		return ""
	}
	return streamBase(t.host) + "/" + t.hash
}

// streamBase returns h.URL with the filehost's credentials folded into the
// userinfo, or h.URL unchanged when it has none, already carries userinfo, or
// does not parse. url.UserPassword escapes the password, so a generated one
// containing ':' or '@' survives the round trip.
func streamBase(h client.FileHost) string {
	if h.Username == "" {
		return h.URL
	}
	u, err := url.Parse(h.URL)
	if err != nil || u.User != nil {
		return h.URL
	}
	u.User = url.UserPassword(h.Username, h.Password)
	return u.String()
}

func (t *tieReader) Path() string {
	return t.hash
}

func (t *tieReader) DisplayName() string {
	if t.filename != "" {
		return t.filename
	}
	// Fallback: show first 8 chars of hash (content-addressed identifier)
	if len(t.hash) >= 8 {
		return t.hash[:8] + "..."
	}
	return t.hash
}

func (t *tieReader) httpClient() *http.Client {
	t.clientMu.Lock()
	defer t.clientMu.Unlock()
	if t.client == nil {
		t.client = client.HTTPClientFor(t.host)
	}
	return t.client
}

// GetReader downloads the blob fresh and returns an independent reader. It
// intentionally does not cache the full original bytes in the reader: tieReader
// instances live in the gallery's ImageInfo list for the whole query, so
// caching a 10-25 MB JPEG per opened photo retained hundreds of MB (and froze
// Android after browsing a few images). Fresh readers also make concurrent
// thumbnail/image loads on one tieReader safe.
func (t *tieReader) GetReader() (io.ReadSeeker, error) {
	if t.blobs != nil {
		// Offline mirror: the pinned blob is on disk; nothing to fetch.
		data, err := t.blobs.ReadAll(t.hash)
		if err != nil {
			return nil, fmt.Errorf("blob not available offline: %w", err)
		}
		return bytes.NewReader(data), nil
	}
	r, err := getlib.ReadFile(t.httpClient(), t.host.URL, t.hash)
	if err != nil {
		return nil, err
	}
	if c, ok := r.(io.Closer); ok {
		defer c.Close()
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return bytes.NewReader(data), nil
}

// tieDirReader is the gallery entry for a tagged tie directory (tie-type
// image-dir). It is not image content — GetReader always fails; opening the
// entry browses the directory instead (Openable). Its thumbnail is the first
// image inside (badged with a folder icon by the gallery), and swiping the
// tile cycles through the directory's images (PreviewProvider).
type tieDirReader struct {
	uid  client.DirUID
	tc   *client.TieClient
	host client.FileHost
	// blobs is the offline mirror's blob store when built offline (see
	// tieReader.blobs); preview readers inherit it.
	blobs *offline.BlobStore
	open  func()
}

func (t *tieDirReader) Path() string {
	return string(t.uid)
}

func (t *tieDirReader) DisplayName() string {
	// Directory UID is like "dir-name" or "parent/child", extract last component
	return filepath.Base(string(t.uid))
}

func (t *tieDirReader) GetReader() (io.ReadSeeker, error) {
	return nil, errors.New("tie directory is not image content: " + string(t.uid))
}

func (t *tieDirReader) Open() {
	t.open()
}

// Previews implements gallery.PreviewProvider: the directory's image files
// as tieReaders. Called lazily from a gallery loader goroutine.
func (t *tieDirReader) Previews() ([]gallery.CustomReader, error) {
	dir, err := client.ReadTieDir(t.tc, t.uid)
	if err != nil {
		return nil, err
	}
	readers := make([]gallery.CustomReader, 0, len(dir.Files))
	for _, f := range dir.Files {
		if !isImageFile(f) {
			continue
		}
		readers = append(readers, &tieReader{host: t.host, blobs: t.blobs, hash: f.Uid, filename: f.Filename})
	}
	return readers, nil
}

// tieArchiveReader is the gallery entry for an archive blob (tie-type
// image-archive / audio-archive / ...). Like a directory it is not image
// content itself: opening it browses the archive's image members (Openable).
// Its tile thumbnail is the server-cached cover when available
// (CoverProvider, tie relation (hash, "thumbnail", thumbHash)); otherwise
// the first image member is extracted — which downloads the blob once — and
// stored as the cover for next time. Swiping the tile cycles through the
// members (PreviewProvider).
type tieArchiveReader struct {
	hash     string
	filename string
	host     client.FileHost
	tc       *client.TieClient
	// blobs is the offline mirror's blob store when built offline (see
	// tieReader.blobs): the archive blob and its cover thumbnail are read
	// from disk, and cover generation never uploads.
	blobs     *offline.BlobStore
	thumbHash string // cover thumbnail hash, from expanded query attrs or after StoreCoverThumbnail
	open      func()
}

func (t *tieArchiveReader) Path() string { return t.hash }

func (t *tieArchiveReader) DisplayName() string {
	if t.filename != "" {
		return t.filename
	}
	if len(t.hash) >= 8 {
		return t.hash[:8] + "..."
	}
	return t.hash
}

func (t *tieArchiveReader) GetReader() (io.ReadSeeker, error) {
	return nil, errors.New("tie archive is not image content: " + t.hash)
}

func (t *tieArchiveReader) Open() { t.open() }

// archiveFetchSem bounds concurrent full-archive downloads: each download
// holds the whole blob in memory, and a page of archives without cached
// covers would otherwise fetch them all at once (one per loader worker).
var archiveFetchSem = make(chan struct{}, 2)

// Previews implements gallery.PreviewProvider: the archive blob is fetched
// once and its image members become preview readers sharing the blob.
// Called lazily from a gallery loader goroutine.
func (t *tieArchiveReader) Previews() ([]gallery.CustomReader, error) {
	archiveFetchSem <- struct{}{}
	defer func() { <-archiveFetchSem }()

	var data []byte
	var err error
	if t.blobs != nil {
		data, err = t.blobs.ReadAll(t.hash)
	} else {
		data, err = tiethumb.FetchBlob(t.host, t.hash)
	}
	if err != nil {
		return nil, err
	}
	members, err := archivelib.List(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	readers := make([]gallery.CustomReader, 0, len(members))
	for _, m := range members {
		if m.Kind != archivelib.Image {
			continue
		}
		readers = append(readers, &archiveMemberReader{archiveHash: t.hash, data: data, member: m})
	}
	return readers, nil
}

// CoverThumbnail implements gallery.CoverProvider: the archive's
// server-cached cover thumbnail, resolved via the (hash, "thumbnail",
// thumbHash) relation. Avoids downloading the archive blob. Returns an
// error when no cover exists yet (the caller then generates and stores one
// via the PreviewProvider path).
func (t *tieArchiveReader) CoverThumbnail() (io.ReadSeeker, error) {
	thumbHash := t.thumbHash
	if thumbHash == "" {
		row, err := t.tc.Get(t.hash)
		if err != nil {
			return nil, err
		}
		thumbHash = client.RowFirst(row, "thumbnail")
		if thumbHash == "" {
			return nil, errors.New("no cover thumbnail for archive " + t.hash)
		}
		t.thumbHash = thumbHash
	}
	var data []byte
	var err error
	if t.blobs != nil {
		data, err = t.blobs.ReadAll(thumbHash)
	} else {
		data, err = tiethumb.FetchBlob(t.host, thumbHash)
	}
	if err != nil {
		return nil, err
	}
	return bytes.NewReader(data), nil
}

// StoreCoverThumbnail implements gallery.CoverProvider: uploads the
// generated cover thumbnail and records the (hash, "thumbnail", thumbHash)
// mapping. Failures are logged; the generated thumbnail remains usable,
// just uncached.
func (t *tieArchiveReader) StoreCoverThumbnail(jpegBytes []byte) {
	if t.blobs != nil {
		// Offline mirror: cache the generated cover in the local blob store
		// and record the mapping there; there is no filehost to upload to.
		if thumbHash := tiethumb.CacheLocalThumbnail(t.tc, t.blobs, t.hash, jpegBytes); thumbHash != "" {
			t.thumbHash = thumbHash
		}
		return
	}
	thumbHash, err := tiethumb.UploadThumbnail(t.tc, t.host, t.hash, jpegBytes)
	if err != nil {
		fmt.Println("Error storing archive cover thumbnail:", err)
		return
	}
	t.thumbHash = thumbHash
}

// archiveMemberReader serves one image member's bytes out of an archive blob
// that has already been fetched into memory. The whole archive is shared across
// its members (viewing an archive means holding it), and each member's
// decompressed bytes are extracted lazily on first read.
type archiveMemberReader struct {
	archiveHash string
	data        []byte // the whole archive blob, shared between members
	member      archivelib.Member
	mu          sync.Mutex
	memberData  []byte // this member's decompressed bytes, extracted once
}

func (a *archiveMemberReader) Path() string { return a.archiveHash + "/" + a.member.Name }

func (a *archiveMemberReader) DisplayName() string { return filepath.Base(a.member.Name) }

func (a *archiveMemberReader) GetReader() (io.ReadSeeker, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.memberData == nil {
		rc, err := archivelib.Open(bytes.NewReader(a.data), a.member.Name)
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		b, err := io.ReadAll(rc)
		if err != nil {
			return nil, err
		}
		a.memberData = b
	}
	// Return a fresh reader so concurrent callers never share a seek cursor.
	return bytes.NewReader(a.memberData), nil
}

// browseTieArchive fetches an archive blob and replaces the gallery with its
// image members, mirroring how a directory listing is shown. The blob is read
// once and shared across the member readers.
func browseTieArchive(viewer *gallery.Gallery, host client.FileHost, blobs *offline.BlobStore, hash string) {
	clearCurTieDir() // the gallery now lists archive members, not a folder
	fetchGallery(viewer, func() []gallery.CustomReader {
		var data []byte
		if blobs != nil {
			var err error
			data, err = blobs.ReadAll(hash)
			if err != nil {
				fmt.Println("Error reading offline archive", hash, ":", err)
				return nil
			}
		} else {
			r, err := getlib.ReadFile(client.HTTPClientFor(host), host.URL, hash)
			if err != nil {
				fmt.Println("Error fetching archive", hash, ":", err)
				return nil
			}
			data, err = io.ReadAll(r)
			if err != nil {
				fmt.Println("Error reading archive", hash, ":", err)
				return nil
			}
		}
		members, err := archivelib.List(bytes.NewReader(data))
		if err != nil {
			fmt.Println("Error listing archive", hash, ":", err)
			return nil
		}
		readers := make([]gallery.CustomReader, 0, len(members))
		for _, m := range members {
			if m.Kind != archivelib.Image {
				continue
			}
			readers = append(readers, &archiveMemberReader{archiveHash: hash, data: data, member: m})
		}
		return readers
	})
}

// tieRowKind is how a tag-query row appears in the gallery.
type tieRowKind int

const (
	tieRowSkip    tieRowKind = iota // hidden (audio, plain dirs, ...)
	tieRowFile                      // a viewable image
	tieRowDir                       // a browsable tagged image directory
	tieRowVideo                     // a playable video file
	tieRowArchive                   // a browsable archive blob (zip of images)
)

// classifyTieRow reports how a tag-query row should appear. The gallery
// shows only image-file and image-dir entries. The raw expanded attributes
// are checked (not client.File.TieType, which collapses multi-valued
// tie-types to unknown-file); the media type is the fallback discriminator
// for image files without a clean tie-type (see isImageFile).
func classifyTieRow(row client.Row) tieRowKind {
	types := client.RowValues(row, client.RelType)
	if slices.Contains(types, client.TieImageDir.String()) {
		return tieRowDir
	}
	for _, tp := range types {
		if client.IsArchiveType(client.StringToTieType(tp)) {
			return tieRowArchive
		}
	}
	mediaType := client.RowFirst(row, client.RelMediaType)
	if isRaw(mediaType, client.RowFirst(row, "filename")) {
		return tieRowSkip
	}
	if slices.Contains(types, client.TieImageFile.String()) {
		return tieRowFile
	}
	if strings.HasPrefix(mediaType, "image/") {
		return tieRowFile
	}
	if strings.HasPrefix(mediaType, "video/") {
		return tieRowVideo
	}
	return tieRowSkip
}

// latestFromTie replaces the viewer's gallery with every image in the
// collection, most recently imported first — the startup "latest" page. The
// match runs on tie-type (a reverse query over the image-file subjects), so
// untagged images are included; ordering is by tag-date (the last import
// time), so a re-imported image resurfaces at the top.
func latestFromTie(viewer *gallery.Gallery, tc *client.TieClient, browseDir func(client.DirUID)) {
	clearCurTieDir()
	spec := client.QuerySpec{
		Terms:   []string{client.TieImageFile.String()},
		Filter:  string(client.RelType),
		Reverse: true,
		Expand:  true,
		Limit:   -1,
	}
	fetchGallery(viewer, func() []gallery.CustomReader {
		rows, _, err := tc.Query(spec)
		if err != nil {
			fmt.Println("Error happened querying tie:", err)
			return nil
		}
		sortRows(rows, sortNewest)
		return buildReaders(viewer, tc, rows, browseDir)
	})
}

// readFromTie queries tie for images carrying all of the include tags and
// none of the exclude tags, and replaces the viewer's gallery with the
// results. Tagged image directories in the results become browsable
// entries: opening one calls browseDir with the directory's UID.
func readFromTie(viewer *gallery.Gallery, tc *client.TieClient, include, exclude []string, filter string, browseDir func(client.DirUID)) {
	clearCurTieDir()
	if len(include) == 0 {
		return
	}
	// Terms is the full AND-list of tags a match must carry; there is no
	// positional seed key. Reverse selects matches by reverse association
	// (the tag-query case). Limit -1 disables pagination. Expand attaches
	// each match's forward attributes, so thumbnail mappings ride along
	// without a per-image lookup.
	spec := client.QuerySpec{
		Terms:   include,
		Exclude: exclude,
		Reverse: true,
		Filter:  filter,
		Expand:  true,
		Limit:   -1,
	}

	fetchGallery(viewer, func() []gallery.CustomReader {
		rows, _, err := tc.Query(spec)
		if err != nil {
			fmt.Println("Error happened querying tie:", err)
			return nil
		}
		return buildReaders(viewer, tc, rows, browseDir)
	})
}

// buildReaders turns tag/rating query rows into gallery readers, classifying
// each row into a viewable image, a browsable directory/archive, or a video.
// Rows that classify as tieRowSkip are dropped.
func buildReaders(viewer *gallery.Gallery, tc *client.TieClient, rows []client.Row, browseDir func(client.DirUID)) []gallery.CustomReader {
	host := tieFileHost(tc)
	blobs := offlineBlobs(tc)
	readers := make([]gallery.CustomReader, 0, len(rows))
	for _, row := range rows {
		switch classifyTieRow(row) {
		case tieRowFile:
			readers = append(readers, &tieReader{
				host:       host,
				blobs:      blobs,
				hash:       row.Key,
				thumbHash:  client.RowFirst(row, "thumbnail"),
				dimensions: client.RowFirst(row, "dimensions"),
				filename:   client.RowFirst(row, "filename"),
				mediaType:  client.RowFirst(row, client.RelMediaType),
				tags:       client.RowValues(row, "tag"),
				rating:     rowRating(row),
				tagsKnown:  true,
			})
		case tieRowDir:
			uid := client.DirUID(row.Key)
			readers = append(readers, &tieDirReader{uid: uid, tc: tc, host: host, blobs: blobs, open: func() { browseDir(uid) }})
		case tieRowArchive:
			hash := row.Key
			readers = append(readers, &tieArchiveReader{
				hash:      hash,
				filename:  client.RowFirst(row, "filename"),
				host:      host,
				tc:        tc,
				blobs:     blobs,
				thumbHash: client.RowFirst(row, "thumbnail"),
				open:      func() { browseTieArchive(viewer, host, blobs, hash) },
			})
		case tieRowVideo:
			readers = append(readers, &tieReader{
				host:      host,
				blobs:     blobs,
				hash:      row.Key,
				filename:  client.RowFirst(row, "filename"),
				mediaType: client.RowFirst(row, client.RelMediaType),
				isVideo:   true,
			})
		}
	}
	return readers
}

// rowRating parses a row's expanded "rating" attribute (0 when absent).
func rowRating(row client.Row) int {
	n, _ := strconv.Atoi(client.RowFirst(row, "rating"))
	return n
}

// ratingMode selects how the rating filter constrains the gallery.
type ratingMode int

const (
	ratingAny     ratingMode = iota // no rating constraint
	ratingExact                     // exactly n stars
	ratingMin                       // at least n stars
	ratingUnrated                   // no rating triple at all
)

// ratingFilter is a gallery rating constraint. n is the star count for the
// exact/min modes and ignored otherwise.
type ratingFilter struct {
	mode ratingMode
	n    int
}

// matches reports whether a query row satisfies the rating filter, read from
// the row's expanded "rating" attribute.
func (rf ratingFilter) matches(row client.Row) bool {
	switch rf.mode {
	case ratingUnrated:
		return len(client.RowValues(row, "rating")) == 0
	case ratingExact:
		r, _ := strconv.Atoi(client.RowFirst(row, "rating"))
		return r == rf.n
	case ratingMin:
		r, _ := strconv.Atoi(client.RowFirst(row, "rating"))
		return r >= rf.n
	default:
		return true
	}
}

// sortMode selects how gallery rows are ordered client-side.
type sortMode int

const (
	sortDefault    sortMode = iota // engine order (unspecified)
	sortNameAsc                    // filename A→Z
	sortNameDesc                   // filename Z→A
	sortRatingDesc                 // highest rating first
	sortRatingAsc                  // lowest rating first
	sortNewest                     // most recent tag-date first
	sortOldest                     // oldest tag-date first
)

// sortRows orders rows in place per mode. Rating is numeric; name and date are
// string comparisons (tag-date's fixed layout sorts chronologically as text).
func sortRows(rows []client.Row, mode sortMode) {
	rating := func(r client.Row) int { n, _ := strconv.Atoi(client.RowFirst(r, "rating")); return n }
	name := func(r client.Row) string { return client.RowFirst(r, "filename") }
	date := func(r client.Row) string { return client.RowFirst(r, "tag-date") }
	switch mode {
	case sortNameAsc:
		sort.SliceStable(rows, func(i, j int) bool { return name(rows[i]) < name(rows[j]) })
	case sortNameDesc:
		sort.SliceStable(rows, func(i, j int) bool { return name(rows[i]) > name(rows[j]) })
	case sortRatingDesc:
		sort.SliceStable(rows, func(i, j int) bool { return rating(rows[i]) > rating(rows[j]) })
	case sortRatingAsc:
		sort.SliceStable(rows, func(i, j int) bool { return rating(rows[i]) < rating(rows[j]) })
	case sortNewest:
		sort.SliceStable(rows, func(i, j int) bool { return date(rows[i]) > date(rows[j]) })
	case sortOldest:
		sort.SliceStable(rows, func(i, j int) bool { return date(rows[i]) < date(rows[j]) })
	}
}

// galleryFilter is the full set of sidebar constraints driving the gallery.
type galleryFilter struct {
	include, exclude []string     // tag AND / NOT lists
	rating           ratingFilter // star constraint
	untaggedOnly     bool         // show only items with no tag at all
	sort             sortMode     // client-side ordering
}

// queryGallery populates the viewer from tie according to gf. The server seed is
// chosen by precedence — untagged, then tags, then a rating-only browse — and
// uses the MissingRelation predicate for the "untagged" and "unrated" cases so
// only qualifying rows cross the wire. The rating filter and sort are applied
// client-side over the expanded rows. It calls ReadCustomAsync; the caller is
// responsible for viewer.ChangeGallery().
func queryGallery(viewer *gallery.Gallery, tc *client.TieClient, gf galleryFilter, browseDir func(client.DirUID)) {
	clearCurTieDir()
	spec := client.QuerySpec{Reverse: true, Expand: true, Limit: -1}
	imageScope := client.TieImageFile.String()
	tieType := string(client.RelType)
	switch {
	case gf.untaggedOnly:
		spec.Terms = []string{imageScope}
		spec.Filter = tieType
		spec.MissingRelation = "tag"
	case len(gf.include) > 0:
		spec.Terms = gf.include
		spec.Exclude = gf.exclude
		spec.Filter = "tag"
	case gf.rating.mode == ratingUnrated:
		spec.Terms = []string{imageScope}
		spec.Filter = tieType
		spec.MissingRelation = "rating"
	case gf.rating.mode == ratingExact:
		// Scope to image files (like the unrated/min modes): rating triples
		// also hang off tagged directories and archives, and querying the
		// bare value admitted those into the images gallery. The exact count
		// is then applied client-side by rf.matches.
		spec.Terms = []string{imageScope}
		spec.Filter = tieType
	case gf.rating.mode == ratingMin:
		spec.Terms = []string{imageScope}
		spec.Filter = tieType
	default:
		// Nothing selected (no tags, no rating): leave the gallery unchanged,
		// matching the prior readFromTie behavior for an empty selection.
		return
	}

	rf := gf.rating
	sm := gf.sort
	fetchGallery(viewer, func() []gallery.CustomReader {
		rows, _, err := tc.Query(spec)
		if err != nil {
			fmt.Println("Error happened querying tie:", err)
			return nil
		}
		filtered := rows[:0]
		for _, row := range rows {
			if rf.matches(row) {
				filtered = append(filtered, row)
			}
		}
		sortRows(filtered, sm)
		return buildReaders(viewer, tc, filtered, browseDir)
	})
}

// The filehost thumbnailer, thumbnail upload and blob fetching live in the
// shared tiethumb package (used by tie-fm's preview grid as well).
