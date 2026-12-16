package admin

// Collection: one snapshot of every target, fetched concurrently, normalized
// into flat records with a fixed set of fields (the page script declares the
// matching record types, so every field is always present).

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// rec is one script record.
type rec = map[string]any

// fetchTimeout bounds every request.
const fetchTimeout = 8 * time.Second

// errStatus is a non-2xx answer.
type errStatus struct{ code int }

func (e errStatus) Error() string {
	switch e.code {
	case http.StatusUnauthorized:
		return "401: no valid credentials"
	case http.StatusForbidden:
		return "403: the account lacks the admin role"
	case http.StatusNotFound:
		return "404: endpoint not available (older server?)"
	}
	return fmt.Sprintf("HTTP %d", e.code)
}

func httpClient(t Target) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if t.Insecure {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // opted in per target
	}
	return &http.Client{Transport: tr, Timeout: fetchTimeout}
}

// getJSON fetches base+path with the target's credentials into out.
func getJSON(ctx context.Context, hc *http.Client, t Target, base, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil {
		return err
	}
	if t.Username != "" {
		req.SetBasicAuth(t.Username, t.Password)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return errStatus{resp.StatusCode}
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out)
}

// snapshot is one collection pass, appended to by the per-target workers.
type snapshot struct {
	mu                                        sync.Mutex
	services, branches, filehosts, colls, tss []rec
	runhosts, jobs, runstats, smb             []rec
}

func (s *snapshot) add(list *[]rec, r rec) {
	s.mu.Lock()
	*list = append(*list, r)
	s.mu.Unlock()
}

// collect fetches every target and returns the onSnapshot event.
func collect(ctx context.Context, targets []Target, now time.Time) map[string]any {
	s := &snapshot{}
	var wg sync.WaitGroup
	for _, t := range targets {
		wg.Add(1)
		go func(t Target) {
			defer wg.Done()
			start := time.Now()
			svc := rec{"name": t.Name, "kind": t.Kind, "url": t.URL, "ok": false, "err": "",
				"ms": int64(0), "version": "", "uptime": int64(0), "heap": int64(0), "note": ""}
			var err error
			switch t.Kind {
			case KindFileHost:
				err = s.fileHost(ctx, t, svc)
			case KindTripleStore:
				err = s.tripleStore(ctx, t, svc)
			case KindSMB:
				err = s.smbHost(ctx, t, svc)
			case KindRunner:
				err = s.runner(ctx, t, svc)
			}
			svc["ms"] = time.Since(start).Milliseconds()
			if err != nil {
				svc["err"] = shortErr(err)
			} else {
				svc["ok"] = true
			}
			s.add(&s.services, svc)
		}(t)
	}
	wg.Wait()
	byKey := func(list []rec, keys ...string) {
		sort.SliceStable(list, func(i, j int) bool {
			for _, k := range keys {
				a, b := fmt.Sprint(list[i][k]), fmt.Sprint(list[j][k])
				if a != b {
					return a < b
				}
			}
			return false
		})
	}
	order := map[string]int{KindTripleStore: 0, KindFileHost: 1, KindRunner: 2, KindSMB: 3}
	sort.SliceStable(s.services, func(i, j int) bool {
		a, b := s.services[i], s.services[j]
		if a["kind"] != b["kind"] {
			return order[a["kind"].(string)] < order[b["kind"].(string)]
		}
		return a["name"].(string) < b["name"].(string)
	})
	byKey(s.branches, "target", "store", "path")
	byKey(s.filehosts, "target")
	byKey(s.colls, "target", "ns", "name")
	byKey(s.tss, "target")
	byKey(s.runhosts, "target", "server")
	byKey(s.jobs, "target", "server", "status", "id")
	byKey(s.runstats, "target")
	byKey(s.smb, "target")
	if len(s.filehosts) != 1 {
		s.filehosts = append([]rec{sumFileHosts(s.filehosts)}, s.filehosts...)
	}
	return map[string]any{
		"overview": overview(s),
		"kind":     "snapshot", "time": now.Format("15:04:05"),
		"services": list(s.services), "branches": list(s.branches), "filehosts": list(s.filehosts),
		"colls": list(s.colls), "tss": list(s.tss), "runhosts": list(s.runhosts),
		"jobs": list(s.jobs), "runstats": list(s.runstats), "smb": list(s.smb),
	}
}

// list converts records to the []any a script array is built from.
func list(rs []rec) []any {
	out := make([]any, len(rs))
	for i, r := range rs {
		out[i] = r
	}
	return out
}

func process(svc rec, p wireProcess) {
	svc["version"] = p.Build.Version
	svc["uptime"] = p.UptimeSeconds
	svc["heap"] = int64(p.HeapAllocBytes)
}

// version falls back to /-/version when the admin stats are unavailable, so
// a reachable server without an admin account still shows as up.
func versionOnly(ctx context.Context, hc *http.Client, t Target, svc rec, statsErr error) error {
	var v wireVersion
	if err := getJSON(ctx, hc, t, t.URL, "/-/version", &v); err != nil {
		return statsErr
	}
	svc["version"] = v.Build.Version
	svc["note"] = "no admin stats: " + statsErr.Error()
	return nil
}

func (s *snapshot) fileHost(ctx context.Context, t Target, svc rec) error {
	hc := httpClient(t)
	var w wireFileHost
	if err := getJSON(ctx, hc, t, t.URL, "/-/admin/stats", &w); err != nil {
		return versionOnly(ctx, hc, t, svc, err)
	}
	process(svc, w.Process)
	var total, free uint64
	var blobs, bytes int64
	nBranches, offline, quar := 0, 0, 0
	for _, st := range w.Stores {
		for _, b := range st.Branches {
			nBranches++
			if !b.Online {
				offline++
			}
			quar += b.Quarantined
			total += b.TotalBytes
			free += b.FreeBytes
			blobs += b.Blobs
			bytes += b.BlobBytes
			scrubbed, corrupt, last := int64(0), int64(0), ""
			if b.Scrub != nil {
				scrubbed, corrupt, last = b.Scrub.Checked, b.Scrub.Corrupt, b.Scrub.LastComplete
			}
			s.add(&s.branches, rec{"target": t.Name, "store": st.Name, "id": b.ID, "path": b.Path,
				"mode": b.Mode, "online": b.Online, "reason": b.OfflineReason,
				"total": int64(b.TotalBytes), "free": int64(b.FreeBytes), "frac": b.FreeFraction,
				"blobs": b.Blobs, "bytes": b.BlobBytes, "quar": int64(b.Quarantined),
				"scrubbed": scrubbed, "corrupt": corrupt, "scrubLast": localTime(last)})
		}
	}
	reaper := "off"
	switch {
	case !w.Reaper.Enabled:
	case len(w.Reaper.HeldBy) > 0:
		reaper = "held: corrupt manifest awaiting healing"
	case len(w.Reaper.SkippedFor) > 0:
		reaper = "paused: a disk is offline"
	case w.Reaper.Passes == 0:
		reaper = "on, no pass yet"
	default:
		reaper = fmt.Sprintf("on, %d removed last pass", w.Reaper.LastRemoved)
	}
	r := rec{"target": t.Name, "stores": int64(len(w.Stores)), "branches": int64(nBranches),
		"offline": int64(offline), "total": int64(total), "free": int64(free), "blobs": blobs,
		"bytes": bytes, "quar": int64(quar), "reaper": reaper,
		"cacheBytes": int64(0), "cacheMax": int64(0), "hits": int64(0), "misses": int64(0)}
	if c := w.Cache; c != nil {
		r["cacheBytes"], r["cacheMax"], r["hits"], r["misses"] = c.Bytes, c.MaxBytes, c.Hits, c.Misses
	}
	s.add(&s.filehosts, r)
	switch {
	case offline > 0:
		svc["note"] = fmt.Sprintf("%d of %s offline", offline, plural(nBranches, "disk", "disks"))
	case quar > 0:
		svc["note"] = plural(quar, "corrupt blob", "corrupt blobs") + " in quarantine"
	default:
		svc["note"] = plural(len(w.Stores), "store", "stores") + ", " + plural(nBranches, "disk", "disks")
	}
	return nil
}

func (s *snapshot) tripleStore(ctx context.Context, t Target, svc rec) error {
	hc := httpClient(t)
	var w wireTripleStore
	if err := getJSON(ctx, hc, t, t.URL, "/-/admin/stats", &w); err != nil {
		return versionOnly(ctx, hc, t, svc, err)
	}
	process(svc, w.Process)
	var entries, file int64
	for _, c := range w.Collections {
		entries += c.Entries
		file += c.FileBytes
		mode := "disk"
		if !c.OnDisk {
			mode = "memory"
		}
		s.add(&s.colls, rec{"target": t.Name, "ns": c.Namespace, "name": c.Collection, "mode": mode,
			"ro": c.ReadOnly, "entries": c.Entries, "file": c.FileBytes, "records": c.Records,
			"triples": c.Triples, "free": int64(c.FreeSlots), "queue": int64(c.WriteQueue),
			"tcache": int64(c.TripleCacheEntries), "tcap": int64(c.TripleCacheCapacity),
			"scache": c.SearchCacheBytes, "err": c.Error})
	}
	s.add(&s.tss, rec{"target": t.Name, "colls": int64(len(w.Collections)), "entries": entries,
		"file": file, "inflight": int64(w.Requests.InFlight), "maxc": int64(w.Requests.MaxConcurrent)})
	svc["note"] = plural(len(w.Collections), "collection", "collections") + " loaded"
	return nil
}

func (s *snapshot) smbHost(ctx context.Context, t Target, svc rec) error {
	hc := httpClient(t)
	var w wireSMB
	if err := getJSON(ctx, hc, t, t.URL, "/-/admin/stats", &w); err != nil {
		return versionOnly(ctx, hc, t, svc, err)
	}
	process(svc, w.Process)
	users := make([]string, 0, len(w.Share.Users))
	for _, u := range w.Share.Users {
		users = append(users, u.Name+" ("+u.Role+")")
	}
	s.add(&s.smb, rec{"target": t.Name, "share": w.Share.Name, "listen": w.Share.ListenOn,
		"ro": w.Share.ReadOnly, "users": strings.Join(users, ", "), "ts": w.TripleStore, "fh": w.FileHost,
		"cache": w.Cache.Bytes, "cacheMax": w.Cache.MaxBytes, "entries": int64(w.Cache.Entries),
		"pending": int64(w.PendingWrites), "spooled": int64(w.Spooled), "spoolDir": w.SpoolDir})
	switch {
	case w.Spooled > 0:
		svc["note"] = plural(w.Spooled, "failed commit", "failed commits") + " spooled"
	default:
		svc["note"] = "share " + w.Share.Name + ", " + plural(len(w.Share.Users), "user", "users")
	}
	return nil
}

// runner reads a runner fleet: the seed's fleet list and merged stats, then
// each runner's capabilities, running jobs and queue.
func (s *snapshot) runner(ctx context.Context, t Target, svc rec) error {
	hc := httpClient(t)
	var fleet wireFleet
	if err := getJSON(ctx, hc, t, t.URL, "/api/fleet", &fleet); err != nil || len(fleet.Servers) == 0 {
		fleet.Servers = []string{t.URL}
	}
	var st wireRunStats
	statsErr := getJSON(ctx, hc, t, t.URL, "/api/stats", &st)
	var wg sync.WaitGroup
	var mu sync.Mutex
	reachable := 0
	for _, srv := range fleet.Servers {
		srv = strings.TrimRight(srv, "/")
		wg.Add(1)
		go func(srv string) {
			defer wg.Done()
			r := rec{"target": t.Name, "server": shortURL(srv), "ok": false, "err": "", "version": "",
				"avail": false, "cpuFree": int64(0), "cpuTotal": int64(0), "ramFree": int64(0),
				"ramTotal": int64(0), "gpuFree": int64(0), "gpuTotal": int64(0), "queue": int64(0),
				"active": int64(0), "images": int64(0), "caps": ""}
			var c wireCapabilities
			if err := getJSON(ctx, hc, t, srv, "/api/capabilities", &c); err != nil {
				r["err"] = shortErr(err)
			} else {
				mu.Lock()
				reachable++
				mu.Unlock()
				r["ok"], r["version"], r["avail"] = true, c.Version, c.IsAvailable
				r["cpuFree"], r["cpuTotal"] = int64(c.FreeCPU), int64(c.TotalCPU)
				r["ramFree"], r["ramTotal"] = int64(c.FreeRAMMB), int64(c.TotalRAMMB)
				r["gpuFree"], r["gpuTotal"] = int64(c.FreeGPU), int64(c.TotalGPU)
				r["queue"], r["active"], r["images"] = int64(c.QueueLength), int64(c.ActiveJobs), int64(c.DeployedImageCount)
				r["caps"] = strings.Join(c.Capabilities, ", ")
				for _, path := range []string{"/api/running", "/api/queue"} {
					var jobs []wireJob
					if getJSON(ctx, hc, t, srv, path, &jobs) != nil {
						continue
					}
					for _, j := range jobs {
						since := j.StartedUnix
						if since == 0 {
							since = j.CreatedUnix
						}
						s.add(&s.jobs, rec{"target": t.Name, "server": shortURL(srv), "id": j.JobID,
							"status": j.Status, "handler": j.Handler, "jtype": j.JobType, "user": j.User,
							"pct": j.Percent, "mem": j.MemCurrentMB, "since": since, "pipeline": j.PipelineID})
					}
				}
			}
			s.add(&s.runhosts, r)
		}(srv)
	}
	wg.Wait()
	if reachable == 0 {
		return fmt.Errorf("no runner of %d reachable", len(fleet.Servers))
	}
	months := make([]any, 0, len(st.MonthlyUsage))
	for _, m := range st.MonthlyUsage {
		months = append(months, []any{m.Month, fmt.Sprint(m.Count)})
	}
	images := make([]any, 0, len(st.PopularImages))
	for _, m := range st.PopularImages {
		images = append(images, []any{m.Name, fmt.Sprint(m.Count)})
	}
	s.add(&s.runstats, rec{"target": t.Name, "total": int64(st.Total), "running": int64(st.Running),
		"queued": int64(st.Queued), "succeeded": int64(st.Succeeded), "failed": int64(st.Failed),
		"cancelled": int64(st.Cancelled), "oom": int64(st.OOMKills), "rate": st.SuccessRate,
		"avg": st.AvgRuntimeSeconds, "missing": int64(len(st.MissingBackends)),
		"months": months, "images": images, "statsErr": errText(statsErr)})
	svc["note"] = fmt.Sprintf("%d of %d runners up", reachable, len(fleet.Servers))
	if v := firstVersion(s, t.Name); v != "" {
		svc["version"] = v
	}
	return nil
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func firstVersion(s *snapshot, target string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.runhosts {
		if r["target"] == target && r["version"] != "" {
			return r["version"].(string)
		}
	}
	return ""
}

func shortURL(u string) string {
	u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
	return strings.TrimRight(u, "/")
}

// sumFileHosts is the "all" row of the Filehosts tab: every filehost added up.
func sumFileHosts(fhs []rec) rec {
	all := rec{"target": "all", "reaper": ""}
	for _, k := range []string{"stores", "branches", "offline", "total", "free", "blobs", "bytes", "quar", "cacheBytes", "cacheMax", "hits", "misses"} {
		var n int64
		for _, f := range fhs {
			n += f[k].(int64)
		}
		all[k] = n
	}
	return all
}

// overview adds up what the Overview tab's cards show.
func overview(s *snapshot) rec {
	o := rec{}
	up := func(kind string) (int64, int64) {
		var ok, n int64
		for _, v := range s.services {
			if v["kind"] == kind {
				n++
				if v["ok"].(bool) {
					ok++
				}
			}
		}
		return ok, n
	}
	sum := func(list []rec, key string) int64 {
		var n int64
		for _, r := range list {
			n += r[key].(int64)
		}
		return n
	}
	o["tsUp"], o["tsTotal"] = up(KindTripleStore)
	o["fhUp"], o["fhTotal"] = up(KindFileHost)
	o["runUp"], o["runTotal"] = up(KindRunner)
	o["smbUp"], o["smbTotal"] = up(KindSMB)
	o["colls"], o["entries"], o["tsFile"] = int64(len(s.colls)), sum(s.colls, "entries"), sum(s.colls, "file")
	var fh []rec
	for _, f := range s.filehosts {
		if f["target"] != "all" {
			fh = append(fh, f)
		}
	}
	o["diskTotal"], o["diskFree"], o["blobs"] = sum(fh, "total"), sum(fh, "free"), sum(fh, "blobs")
	o["blobBytes"], o["quar"], o["offline"] = sum(fh, "bytes"), sum(fh, "quar"), sum(fh, "offline")
	o["running"], o["queued"] = int64(0), int64(0)
	for _, j := range s.jobs {
		if j["status"] == "queued" {
			o["queued"] = o["queued"].(int64) + 1
		} else {
			o["running"] = o["running"].(int64) + 1
		}
	}
	o["hosts"], o["hostsUp"] = int64(len(s.runhosts)), int64(0)
	for _, r := range s.runhosts {
		if r["ok"].(bool) {
			o["hostsUp"] = o["hostsUp"].(int64) + 1
		}
	}
	o["cpuFree"], o["cpuTotal"] = sum(s.runhosts, "cpuFree"), sum(s.runhosts, "cpuTotal")
	o["ramFree"], o["ramTotal"] = sum(s.runhosts, "ramFree"), sum(s.runhosts, "ramTotal")
	var good, done int64
	for _, r := range s.runstats {
		good += r["succeeded"].(int64)
		done += r["succeeded"].(int64) + r["failed"].(int64) + r["cancelled"].(int64)
	}
	o["rate"] = 0.0
	if done > 0 {
		o["rate"] = float64(good) / float64(done)
	}
	o["done"] = done
	o["pending"], o["spooled"] = sum(s.smb, "pending"), sum(s.smb, "spooled")
	var down int64
	for _, v := range s.services {
		if !v["ok"].(bool) {
			down++
		}
	}
	o["down"], o["services"] = down, int64(len(s.services))
	return o
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// shortErr turns a transport error into what an operator needs to read:
// "connection refused", not the whole Get "http://…": dial tcp … chain.
func shortErr(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "connection refused"):
		return "connection refused"
	case strings.Contains(msg, "no such host"):
		return "unknown host"
	case strings.Contains(msg, "Client.Timeout") || strings.Contains(msg, "deadline exceeded") || strings.Contains(msg, "i/o timeout"):
		return "timed out"
	case strings.Contains(msg, "certificate"):
		return "TLS certificate not trusted (set Insecure = true for this target?)"
	}
	return msg
}

// localTime renders an RFC3339 stamp as local "2006-01-02 15:04".
func localTime(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	return t.Local().Format("2006-01-02 15:04")
}
