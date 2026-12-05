package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/uidbz/fynerisor/scene"
)

// tie-browser hosts every scene sidecar on Risor v3 (fynerisor's gui/scene3).
// There is deliberately no v2 fallback: a sidecar that does not compile as a
// v3 page renders data-only, exactly like a page without a script.
const (
	// sceneSpecVersion is the Risor v3 spec version page programs compile
	// against.
	sceneSpecVersion = "3.0"

	// sceneStateText is the browser-wide state contract. Scene documents are
	// arbitrary data, so the host cannot derive a page's state record from the
	// document. An open record lets a page keep whatever keys it needs between
	// events; the entry points still receive it as the named State type.
	sceneStateText = "map<any>"

	// sceneDataOnlyScript is the smallest valid v3 program. A scene without a
	// sidecar (or with one that fails to compile) still gets a render view and
	// a page lifecycle; no entry point runs.
	sceneDataOnlyScript = "export const _noop = (): int => 1;\n"
)

// shortError is the one-line form of an error for the status bar.
func shortError(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	const max = 180
	if len(s) > max {
		s = s[:max] + "…"
	}
	return s
}

// v3HandlerStub returns a standalone v3 entry point for a node event. The
// designer's call actions reach it through the document's `call` verb.
func v3HandlerStub(name string) string {
	return "export const " + name + ` = (doc: Doc, state: State, ev: Event): Outcome => ({
    state: state,
    actions: []
});
`
}

// v3ExportRE matches the declaration forms a page program can use for an
// exported entry point. The name is appended by hasV3Export.
var v3ExportRE = regexp.MustCompile(`(?m)^[ \t]*export[ \t]+(?:const|let|var|function)[ \t]+`)

// hasV3Export reports whether source exports name as an entry point.
func hasV3Export(source, name string) bool {
	if name == "" {
		return false
	}
	for _, loc := range v3ExportRE.FindAllStringIndex(source, -1) {
		rest := source[loc[1]:]
		if !strings.HasPrefix(rest, name) {
			continue
		}
		if len(rest) == len(name) || !isV3IdentRune(rune(rest[len(name)])) {
			return true
		}
	}
	return false
}

func isV3IdentRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

// isV3Sidecar recognizes a v3 page program. A script carrying v2 page API
// calls (page.Bind/page.Node/require) is legacy and is left alone rather than
// mixed with v3 stubs; an empty or comment-only scratch file counts as v3 so
// the first handler can be added.
func isV3Sidecar(source string) bool {
	s := strings.TrimSpace(source)
	if s == "" {
		return true
	}
	for _, v2 := range []string{"page.Bind(", "page.Node(", "require([", "page.Values("} {
		if strings.Contains(s, v2) {
			return false
		}
	}
	if !hasSidecarCode(s) {
		return true // comments and blank lines only: a scratch file
	}
	return strings.Contains(s, "export ")
}

// hasSidecarCode reports whether source has any line that is not blank or a
// line comment.
func hasSidecarCode(source string) bool {
	for _, line := range strings.Split(source, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "//") {
			continue
		}
		return true
	}
	return false
}

// ensureV3Stubs appends a stub for every handler the program does not export
// yet. It returns the new source and whether anything was added.
func ensureV3Stubs(source string, handlers []string) (string, bool) {
	var missing []string
	seen := map[string]bool{}
	for _, h := range handlers {
		if h == "" || seen[h] || hasV3Export(source, h) {
			continue
		}
		seen[h] = true
		missing = append(missing, h)
	}
	if len(missing) == 0 {
		return source, false
	}
	out := strings.TrimRight(source, "\n")
	if out != "" {
		out += "\n\n"
	}
	for i, h := range missing {
		if i > 0 {
			out += "\n"
		}
		out += v3HandlerStub(h)
	}
	return out, true
}

// fillV3Handlers gives every unnamed `call` action a conventional
// on_<node>_<event> handler name (collision-free) and returns every call
// handler in document order. changed reports whether names were assigned.
func fillV3Handlers(doc *scene.Document) (names []string, changed bool) {
	if doc == nil {
		return nil, false
	}
	taken := map[string]bool{}
	doc.Walk(func(n *scene.Node) bool {
		for _, actions := range n.On {
			for _, a := range actions {
				if a.Do == "call" && a.Handler != "" {
					taken[a.Handler] = true
				}
			}
		}
		return true
	})

	seen := map[string]bool{}
	doc.Walk(func(n *scene.Node) bool {
		events := make([]string, 0, len(n.On))
		for ev := range n.On {
			events = append(events, ev)
		}
		sort.Strings(events)
		for _, ev := range events {
			actions := n.On[ev]
			for i := range actions {
				if actions[i].Do != "call" {
					continue
				}
				if actions[i].Handler == "" {
					base := v3HandlerName(n.ID, ev)
					name := base
					for suffix := 2; taken[name]; suffix++ {
						name = fmt.Sprintf("%s_%d", base, suffix)
					}
					actions[i].Handler = name
					taken[name] = true
					changed = true
				}
				name := actions[i].Handler
				if name != "" && !seen[name] {
					seen[name] = true
					names = append(names, name)
				}
			}
			n.On[ev] = actions
		}
		return true
	})
	return names, changed
}

// v3HandlerName is the conventional standalone entry point for one node
// event: on_<node>_<event>, with the node reduced to an identifier and the
// event converted to snake_case.
func v3HandlerName(nodeID, event string) string {
	return "on_" + v3IdentPart(nodeID) + "_" + v3SnakeCase(event)
}

// v3IdentPart lowercases a node ID into a Risor identifier fragment.
func v3IdentPart(s string) string {
	var b strings.Builder
	lastUnderscore := false
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(unicode.ToLower(r))
			lastUnderscore = false
		default:
			if !lastUnderscore && b.Len() > 0 {
				b.WriteByte('_')
				lastUnderscore = true
			}
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		return "node"
	}
	if unicode.IsDigit(rune(out[0])) {
		return "n" + out
	}
	return out
}

// v3SnakeCase converts a camelCase event name (cellTapped) to snake_case.
func v3SnakeCase(s string) string {
	var b strings.Builder
	for i, r := range s {
		if unicode.IsUpper(r) {
			if i > 0 && b.Len() > 0 {
				b.WriteByte('_')
			}
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		if r == '-' || r == ' ' || r == '.' {
			if b.Len() > 0 {
				b.WriteByte('_')
			}
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}
