package main

import (
	"cmp"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Activity and Alerts, design.md sections 5.4, 5.5 and 9. Both read the history of the store.

const (
	pageSize = 100              // entries on one page of a feed
	linger   = 30 * time.Second // a resolved row stays in the active list, design.md section 5.5
)

// rules are the alert rules of apidoc.md section 3.3, for the rule filter of the history.
var rules = []string{"container_crash", "container_down", "container_oom", "container_unhealthy", "disk_high", "load_high", "mem_low", "restart_loop"}

// feedVM is the Activity view or the Alerts view: a page of entries grouped by day, newest
// first, with the filters. Only the first page is live, see parts in live.go.
type feedVM struct {
	ID, Path, Empty string // the tbody is rows-ID; Path is the view
	Older           string // the URL of the next page, empty on the last
	Before          int64  // the before query value, 0 on the first page
	Rows            []feedRow
	Show            string // activity: events or alerts, empty for both
	Rule, Sev       string // alerts: the filters of the history
	Rules           []string
	Active          []alertLine // alerts: the rows that fire, and the rows that resolved in the last 30 s
}

// feedRow is a day header when Day is set, else an event or an alert.
type feedRow struct {
	ID, Day, Sel, Class                          string
	Time, Dot, Kind, Subject, Title, Detail, Sev string
	Mono                                         bool // the subject is a bare hash, as in the table (design.md section 5.2)
}

// Query is the query of the canonical URL of what the view shows. The live socket renders from it.
func (f *feedVM) Query() url.Values {
	q := url.Values{}
	for k, v := range map[string]string{"show": f.Show, "rule": f.Rule, "sev": f.Sev} {
		if v != "" {
			q.Set(k, v)
		}
	}
	if f.Before > 0 {
		q.Set("before", strconv.FormatInt(f.Before, 10))
	}
	return q
}

// activity is the feed of events and alerts, without reminders. A row opens its container, and
// an alert row without one opens the alert.
func (s *Server) activity(qs url.Values, snap *Snapshot, off time.Duration) *feedVM {
	f := &feedVM{ID: "activity", Path: "/activity", Show: qs.Get("show"), Empty: "No events or alerts in the history."}
	if f.Show != "events" && f.Show != "alerts" {
		f.Show = ""
	}
	s.fill(f, qs, snap, off, func(e Entry) bool { return f.Show == "" || (f.Show == "events") == (e.Event != nil) })
	return f
}

// alertsView lists the active rows, then the alert messages of the history.
func (s *Server) alertsView(qs url.Values, snap *Snapshot, off time.Duration, rows []AlertRow) *feedVM {
	f := &feedVM{ID: "history", Path: "/alerts", Rule: qs.Get("rule"), Sev: qs.Get("sev"), Rules: rules, Empty: "No alerts in the history."}
	if !slices.Contains(rules, f.Rule) {
		f.Rule = ""
	}
	if f.Sev != "warn" && f.Sev != "crit" {
		f.Sev = ""
	}
	if f.Rule+f.Sev != "" {
		f.Empty = "No alerts match this filter."
	}
	for _, r := range rows {
		if l := line(r, off); r.Firing {
			f.Active = append(f.Active, l)
		} else if time.Since(local(r.TS, off)) < linger {
			l.Dot = "ok" // the eye sees it clear
			f.Active = append(f.Active, l)
		}
	}
	s.fill(f, qs, snap, off, func(e Entry) bool {
		a := e.Alert
		return a != nil && cmp.Or(f.Rule, a.Rule) == a.Rule && cmp.Or(f.Sev, a.Severity) == a.Severity
	})
	return f
}

// fill adds the page of entries that pass keep and are older than the before query value.
func (s *Server) fill(f *feedVM, qs url.Values, snap *Snapshot, off time.Duration, keep func(Entry) bool) {
	f.Before, _ = strconv.ParseInt(qs.Get("before"), 10, 64)
	es, more := s.st.Entries(f.Before, pageSize, func(e Entry) bool { return !e.Repeat && keep(e) })
	ids, names := map[string]string{}, map[string]string{}
	if snap != nil {
		names = displayNames(snap.Containers)
		for _, c := range snap.Containers {
			ids[c.Name] = c.ID
		}
	}
	day := ""
	for _, e := range es {
		t := local(e.TS(), off)
		if d := t.Format("20060102"); d != day {
			day = d
			f.Rows = append(f.Rows, feedRow{ID: f.ID + "-d" + d, Day: dayName(t)})
		}
		r, name := feedRow{ID: f.ID + "-" + strconv.FormatInt(e.Seq, 10), Time: t.Format(time.TimeOnly)}, ""
		if a := e.Alert; a != nil {
			name, r.Sel = alertContainer(a.Key), "alert:"+a.Key
			r.Dot, r.Kind, r.Subject, r.Title, r.Sev = alertDot(*a), a.Rule, a.Msg, a.Msg, a.Severity
		} else {
			ev := *e.Event
			name, r.Kind, r.Title = ev.Container, strings.TrimPrefix(ev.Kind, "container."), ev.Container
			r.Subject, r.Detail, r.Class, r.Mono = cmp.Or(names[name], trimName(name)), attrText(ev), eventClass(ev), bareHash.MatchString(name)
		}
		if id := ids[name]; id != "" && f.ID == "activity" {
			r.Sel = "container:" + id
		}
		f.Rows = append(f.Rows, r)
	}
	if more {
		q := f.Query()
		q.Set("before", strconv.FormatInt(es[len(es)-1].TS(), 10))
		if sel := qs.Get("sel"); sel != "" {
			q.Set("sel", sel)
		}
		f.Older = f.Path + "?" + q.Encode()
	}
}

// dayName is the day header of design.md section 5.4.
func dayName(t time.Time) string {
	switch now := time.Now(); t.Format(time.DateOnly) {
	case now.Format(time.DateOnly):
		return "Today"
	case now.AddDate(0, 0, -1).Format(time.DateOnly):
		return "Yesterday"
	}
	return t.Format("Mon Jan 2")
}

// attrText is the detail of an event, as design.md section 5.4 writes it: "exitCode 137".
func attrText(e Event) string {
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
	return strings.Join(attrs, " · ")
}

// eventClass is the status colour of an event that says something failed. A die with exit code
// 0 is plain text. 143 is 128+15, SIGTERM: the container obeyed a stop request (flag 7).
func eventClass(e Event) string {
	switch code := e.Attrs["exitCode"]; {
	case e.Kind == "container.oom", e.Attrs["health"] == "unhealthy":
		return "crit"
	case e.Kind != "container.die", code == "", code == "0":
		return ""
	case code == "143":
		return "warn"
	}
	return "crit"
}

// toastVM is one alert toast, design.md section 9.
type toastVM struct {
	Alert
	Name, Inspect string // the container of the alert, when the snapshot has it
}

// toasts renders a toast for each new alert in es that fires: not a reminder, not a resolve.
func (s *Server) toasts(es []Entry) string {
	snap, _, _ := s.st.Snap()
	if snap == nil {
		snap = &Snapshot{}
	}
	var b strings.Builder
	for _, e := range es {
		if e.Alert == nil || !e.Alert.Firing || e.Repeat {
			continue
		}
		t, name := toastVM{Alert: *e.Alert}, alertContainer(e.Alert.Key)
		if i := slices.IndexFunc(snap.Containers, func(c Container) bool { return c.Name == name }); i >= 0 {
			t.Name, t.Inspect = displayNames(snap.Containers)[name], "container:"+snap.Containers[i].ID
		}
		s.tmpl.ExecuteTemplate(&b, "toast", t)
	}
	return b.String()
}
