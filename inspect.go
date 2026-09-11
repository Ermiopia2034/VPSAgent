package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// inspVM is the inspector of design.md section 6. The query value sel, "<kind>:<key>", names a
// container by id, a process by pid, or an alert by key.
type inspVM struct {
	Sel, Title, Sub, Note string
	Mono                  bool // the title is a bare hash
	Gone                  bool // not in the store any more: the live facts keep their last values
	Facts                 []fact
	Graphs                []graphVM
	Cmd                   string // the command line of a process
	List                  string // the title of Items
	Items                 []entry
}

// fact is one row of the definition list.
type fact struct {
	Label, Text, Class string
	Glyph, Dot         string // a status glyph or a dot before the text
	Copy               string // the text of a copy control
	Inspect            string // the sel that the text opens
}

type graphVM struct {
	Label, Series string
	Max           float64
}

// entry is one event or alert of a list.
type entry struct {
	TS                             int64
	Time, Dot, Kind, Text, Inspect string
}

func (s *Server) inspector(snap *Snapshot, sel string, off time.Duration) *inspVM {
	kind, key, _ := strings.Cut(sel, ":")
	if snap == nil || key == "" {
		return nil
	}
	in := &inspVM{Sel: sel, Title: key}
	switch kind {
	case "container":
		s.inspectContainer(in, snap, key, off)
	case "process":
		inspectProcess(in, snap, key)
	case "alert":
		s.inspectAlert(in, snap, key, off)
	default:
		return nil
	}
	return in
}

func (s *Server) inspectContainer(in *inspVM, snap *Snapshot, id string, off time.Duration) {
	in.Graphs = []graphVM{{"cpu", "c-" + id, 100}, {"memory", "m-" + id, 0}}
	i := slices.IndexFunc(snap.Containers, func(c Container) bool { return c.ID == id })
	if i < 0 {
		in.Gone, in.Note = true, "The agent no longer reports this container."
		return
	}
	c := snap.Containers[i]
	in.Title, in.Sub, in.Mono = displayNames(snap.Containers)[c.Name], c.Name, bareHash.MatchString(c.Name)
	if c.MemLimit > 0 && c.MemLimit < snap.Mem.Total {
		in.Graphs[1].Max = float64(c.MemLimit) // an unlimited container scales to its peak
	}
	state, cpu := c.State, ""
	if c.Health != "" {
		state += " · " + c.Health
	}
	if c.State == "running" {
		cpu = fmt.Sprintf("%.1f%%", c.CPUPct)
	}
	in.Facts = []fact{{Label: "id", Text: c.ID, Class: "mono", Copy: c.ID}, {Label: "image", Text: c.Image, Class: "mono"},
		{Label: "state", Text: state, Glyph: glyph(c, exitCode(c.Status))}, {Label: "status", Text: c.Status},
		{Label: "cpu", Text: cpu}, {Label: "memory", Text: memText(c, snap.Mem.Total)}}

	// Recent activity comes from memory until the alert store of redesign-plan.md M5.
	in.List = "Recent activity"
	for _, e := range s.st.Events(eventCap) {
		if e.Container == c.Name {
			in.Items = append(in.Items, eventEntry(e, off))
		}
	}
	for _, a := range s.alerts(func(key string) bool { return alertContainer(key) == c.Name }) {
		in.Items = append(in.Items, alertEntry(a, off, true))
	}
	slices.SortStableFunc(in.Items, func(a, b entry) int { return cmp.Compare(b.TS, a.TS) })
	in.Items = in.Items[:min(10, len(in.Items))]
}

func inspectProcess(in *inspVM, snap *Snapshot, pid string) {
	in.Graphs = []graphVM{{"cpu", "p-" + pid, 100}}
	i := slices.IndexFunc(snap.Procs, func(p Proc) bool { return strconv.Itoa(p.PID) == pid })
	if i < 0 {
		in.Gone, in.Note = true, fmt.Sprintf("No longer in the top %d.", len(snap.Procs))
		return
	}
	p := snap.Procs[i]
	user := fact{Label: "user", Text: p.User}
	if digits.MatchString(p.User) {
		user.Class = "mono"
	}
	in.Title, in.Cmd = p.Name, p.Cmd
	in.Facts = []fact{{Label: "pid", Text: pid, Copy: pid}, user, {Label: "threads", Text: strconv.Itoa(p.Threads)},
		{Label: "rss", Text: fmtBytes(p.RSS)}, {Label: "cpu", Text: fmt.Sprintf("%.1f%%", p.CPUPct)}}
}

// inspectAlert shows the history of one key. The header shows the rule and the key.
func (s *Server) inspectAlert(in *inspVM, snap *Snapshot, key string, off time.Duration) {
	hist := s.alerts(func(k string) bool { return k == key })
	if len(hist) == 0 {
		in.Gone, in.Note = true, "This alert is no longer in memory."
		return
	}
	a, first := hist[0], hist[len(hist)-1]
	for _, h := range hist {
		if h.Firing {
			first = h // the oldest fire
		}
	}
	sev := a.Severity
	switch {
	case !a.Firing:
		sev += " · resolved"
	case !oneShot[a.Rule]: // a one-shot alert is a moment, not a state
		sev += " · firing"
	}
	in.Title, in.Sub = a.Rule, a.Key
	in.Facts = []fact{{Label: "severity", Text: sev, Dot: alertDot(a)},
		{Label: "first fired", Text: ago(local(first.TS, off))}, {Label: "last seen", Text: ago(local(a.TS, off))}}
	if name := alertContainer(key); name != "" {
		f := fact{Label: "container", Text: name}
		if i := slices.IndexFunc(snap.Containers, func(c Container) bool { return c.Name == name }); i >= 0 {
			f.Text, f.Inspect = displayNames(snap.Containers)[name], "container:"+snap.Containers[i].ID
		}
		in.Facts = append(in.Facts, f)
	}
	in.List = "History"
	for _, h := range hist[:min(historyCap, len(hist))] {
		in.Items = append(in.Items, alertEntry(h, off, false))
	}
}

// alerts returns the alerts in memory whose key passes in, newest first: the history of each
// state row, and the one-shot feed.
func (s *Server) alerts(in func(key string) bool) []Alert {
	firing, resolved, feed := s.st.Alerts()
	var out []Alert
	for _, r := range append(firing, resolved...) {
		if in(r.Key) {
			out = append(out, r.History...)
		}
	}
	for _, a := range feed {
		if in(a.Key) {
			out = append(out, a)
		}
	}
	slices.SortStableFunc(out, func(a, b Alert) int { return cmp.Compare(b.TS, a.TS) })
	return out
}

// alertContainer is the container name in the key of a container rule, apidoc.md section 3.3.
func alertContainer(key string) string {
	rule, name, _ := strings.Cut(key, ":")
	if strings.HasPrefix(rule, "container_") || rule == "restart_loop" {
		return name
	}
	return ""
}

func alertDot(a Alert) string {
	if !a.Firing {
		return "ring faint"
	}
	return a.Severity
}

// alertEntry is an alert in a list. In the activity of a container it names its rule and opens
// the alert.
func alertEntry(a Alert, off time.Duration, link bool) entry {
	e := entry{TS: a.TS, Time: ago(local(a.TS, off)), Dot: alertDot(a), Text: a.Msg}
	if link {
		e.Kind, e.Inspect = a.Rule, "alert:"+a.Key
	}
	return e
}

// eventEntry is a Docker event in a list, as design.md section 5.4 writes it: "die", "exitCode 137".
func eventEntry(e Event, off time.Duration) entry {
	var attrs []string
	for _, k := range []string{"exitCode", "signal", "health"} {
		switch v := e.Attrs[k]; {
		case v == "":
		case k == "health":
			attrs = append(attrs, v)
		default:
			attrs = append(attrs, k+" "+v)
		}
	}
	return entry{TS: e.TS, Time: ago(local(e.TS, off)), Kind: strings.TrimPrefix(e.Kind, "container."), Text: strings.Join(attrs, " · ")}
}

// local is an agent timestamp on the clock of this host, see Store.Snap.
func local(ts int64, off time.Duration) time.Time { return time.UnixMilli(ts).Add(off) }

// -- command palette, design.md section 7 ----------------------------------------------

// paletteItem is one result of the command palette. Go loads a view; an item without Go opens
// Sel in the inspector of the current view.
type paletteItem struct {
	Group  string   `json:"group"`
	Sel    string   `json:"sel"`
	Go     string   `json:"go,omitempty"`
	Title  string   `json:"title"`
	Detail string   `json:"detail"`
	Mono   bool     `json:"mono,omitempty"`
	Keys   []string `json:"keys"` // matched as text; the title also matches as letters in order
}

// palette lists the containers, processes and alerts for the palette. The browser keeps the
// list and matches it locally, so a key press does not wait for a round trip.
func (s *Server) palette(w http.ResponseWriter, r *http.Request) {
	items := []paletteItem{}
	at := func(path, sel string) string { return path + "?" + url.Values{"sel": {sel}}.Encode() }
	if snap, _, _ := s.st.Snap(); snap != nil {
		names := displayNames(snap.Containers)
		for _, c := range snap.Containers {
			sel := "container:" + c.ID
			items = append(items, paletteItem{"containers", sel, at("/containers", sel), names[c.Name], c.Image,
				bareHash.MatchString(c.Name), []string{c.Name, c.Image}})
		}
		for _, p := range snap.Procs {
			pid := strconv.Itoa(p.PID)
			items = append(items, paletteItem{"processes", "process:" + pid, at("/processes", "process:"+pid), p.Name, p.Cmd,
				false, []string{pid, p.Cmd}})
		}
	}
	seen := map[string]bool{}
	for _, a := range s.alerts(func(string) bool { return true }) {
		if !seen[a.Key] {
			seen[a.Key] = true
			items = append(items, paletteItem{Group: "alerts", Sel: "alert:" + a.Key, Title: a.Rule, Detail: a.Msg, Keys: []string{a.Key, a.Msg}})
		}
	}
	// A stable order, so the browser can tell that nothing changed.
	slices.SortFunc(items, func(a, b paletteItem) int {
		return cmp.Or(strings.Compare(a.Group, b.Group), strings.Compare(a.Title, b.Title), strings.Compare(a.Sel, b.Sel))
	})
	writeJSON(w, items)
}

// snapshot is the last snapshot, for the "copy snapshot as JSON" command.
func (s *Server) snapshot(w http.ResponseWriter, r *http.Request) {
	snap, _, _ := s.st.Snap()
	if snap == nil {
		http.Error(w, "no snapshot yet", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, snap)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}
