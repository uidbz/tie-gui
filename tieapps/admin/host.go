package admin

import (
	"fmt"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	risor3 "github.com/deepnoodle-ai/risor/go/v3"
	"github.com/uidbz/fynerisor/gui/scene3"
	"github.com/uidbz/tie-gui/tieapps"
)

// host is the admin page's host() record.
//
//	refresh() => null              start one collection; answers onSnapshot
//	every(seconds: int) => null    auto-refresh period (0 stops it)
//	period() => int                the configured default period
//	targetCount() => int           how many servers are configured
//	configPath() => string         where admin.toml lives
//	configError() => string        why admin.toml did not load ("" = fine)
//	bytes(n: int) => string        1.4 GiB
//	dur(secs: int) => string       3d 4h
//	num(n: int) => string          12,345
//	pct(f: float) => string        42.0%
//	ago(unix: int) => string       5m ago
//	frac(a: int, b: int) => float  a/b (0 when b is 0), for progress bars
//	fmtTime, copyText, confirm     the generic HostBase methods
type host struct {
	base    *scene3.HostBase
	env     *tieapps.Env
	targets []Target
	cfgPath string
	cfgErr  string
	period  int

	busy   atomic.Bool
	mu     sync.Mutex
	ticker *time.Ticker
	stop   chan struct{}
	now    func() time.Time
}

func newHost(env *tieapps.Env) tieapps.Host {
	cfg, err := LoadConfig(env.ConfigDir)
	h := &host{
		base:    scene3.NewHostBase(env.Window),
		env:     env,
		targets: Targets(env.Config, cfg),
		cfgPath: filepath.Join(env.ConfigDir, ConfigFile),
		period:  cfg.RefreshSeconds,
		now:     time.Now,
	}
	if err != nil {
		h.cfgErr = err.Error()
	}
	if h.period <= 0 {
		h.period = 15
	}
	h.base.Emit = env.Emit
	h.base.JobCtx = env.Ctx
	return h
}

// OpaqueType marks the host as the script's opaque Host receiver.
func (*host) OpaqueType() string { return "Host" }

// HostBase lets the generic HostBase methods reach the base.
func (h *host) HostBase() *scene3.HostBase { return h.base }

func (h *host) Close() { h.setPeriod(0) }

// refresh starts a collection unless one is already running; the answer is
// the onSnapshot event.
func (h *host) refresh() {
	if !h.busy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer h.busy.Store(false)
		ev := collect(h.env.Ctx, h.targets, h.now())
		if h.env.Ctx.Err() == nil {
			h.env.Emit("onSnapshot", ev)
		}
	}()
}

func (h *host) setPeriod(secs int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stop != nil {
		close(h.stop)
		h.ticker.Stop()
		h.stop, h.ticker = nil, nil
	}
	if secs <= 0 {
		return
	}
	h.ticker = time.NewTicker(time.Duration(secs) * time.Second)
	h.stop = make(chan struct{})
	go func(t *time.Ticker, stop chan struct{}) {
		for {
			select {
			case <-t.C:
				h.refresh()
			case <-stop:
				return
			case <-h.env.Ctx.Done():
				return
			}
		}
	}(h.ticker, h.stop)
}

func (h *host) Decls() []risor3.Decl {
	generic := scene3.HostMethods()
	m := map[string]risor3.Function{}
	// Only the harmless generic methods: no file, exec or fetch access.
	for _, name := range []string{"fmtTime", "copyText", "confirm"} {
		m[name] = generic[name]
	}
	fn := func(t string, impl func(a []any) any) risor3.Function {
		return risor3.Function{Type: t, Impl: func(_ *risor3.Call, a []any) (any, error) { return impl(a), nil }}
	}
	m["refresh"] = fn("() => null", func([]any) any { h.refresh(); return nil })
	m["every"] = fn("(seconds: int) => null", func(a []any) any { h.setPeriod(intArg(a, 1)); return nil })
	m["period"] = fn("() => int", func([]any) any { return int64(h.period) })
	m["targetCount"] = fn("() => int", func([]any) any { return int64(len(h.targets)) })
	m["configPath"] = fn("() => string", func([]any) any { return h.cfgPath })
	m["configError"] = fn("() => string", func([]any) any { return h.cfgErr })
	m["bytes"] = fn("(n: int) => string", func(a []any) any { return fmtBytes(intArg(a, 1)) })
	m["dur"] = fn("(secs: int) => string", func(a []any) any { return fmtDur(intArg(a, 1)) })
	m["num"] = fn("(n: int) => string", func(a []any) any { return fmtNum(intArg(a, 1)) })
	m["pct"] = fn("(f: float) => string", func(a []any) any { return fmt.Sprintf("%.1f%%", floatArg(a, 1)*100) })
	m["frac"] = fn("(a: int, b: int) => float", func(a []any) any {
		if d := intArg(a, 2); d != 0 {
			return float64(intArg(a, 1)) / float64(d)
		}
		return 0.0
	})
	m["ago"] = fn("(unix: int) => string", func(a []any) any { return fmtAgo(intArg(a, 1), h.now()) })
	return scene3.HostDecl("Host", "host", func() any { return h }, m)
}

func intArg(a []any, i int) int64 {
	switch v := a[i].(type) {
	case int64:
		return v
	case float64:
		return int64(v)
	case int:
		return int64(v)
	}
	return 0
}

func floatArg(a []any, i int) float64 {
	switch v := a[i].(type) {
	case float64:
		return v
	case int64:
		return float64(v)
	}
	return 0
}

func fmtBytes(n int64) string {
	if n < 1024 {
		return strconv.FormatInt(n, 10) + " B"
	}
	f, units := float64(n), []string{"KiB", "MiB", "GiB", "TiB", "PiB"}
	u := -1
	for f >= 1024 && u < len(units)-1 {
		f /= 1024
		u++
	}
	if f >= 100 {
		return fmt.Sprintf("%.0f %s", f, units[u])
	}
	return fmt.Sprintf("%.1f %s", f, units[u])
}

func fmtDur(secs int64) string {
	d := time.Duration(secs) * time.Second
	switch {
	case secs <= 0:
		return "-"
	case d < time.Minute:
		return fmt.Sprintf("%ds", secs)
	case d < time.Hour:
		return fmt.Sprintf("%dm %ds", secs/60, secs%60)
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh %dm", secs/3600, secs%3600/60)
	}
	return fmt.Sprintf("%dd %dh", secs/86400, secs%86400/3600)
}

func fmtNum(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := n < 0
	if neg {
		s = s[1:]
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	if neg {
		return "-" + s
	}
	return s
}

func fmtAgo(unix int64, now time.Time) string {
	if unix <= 0 {
		return "-"
	}
	return fmtDur(now.Unix()-unix) + " ago"
}
