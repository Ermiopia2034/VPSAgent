package main

import (
	"cmp"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Table is the one table grammar of design.md section 5.2. A view turns its data into rows
// of cells, so the template and the sort do not know containers from processes.
type Table struct {
	ID    string // the tbody is rows-ID, and each row ID-key: the swap targets of design.md section 14
	Kind  string // what a row opens in the inspector: container or process
	Cols  []Col
	Rows  []Row
	Sort  string // key of the sorted column
	Desc  bool
	Empty string // the sentence in place of rows
}

type Col struct {
	Key string // also the label, and the c-key class that sets width and alignment
	Num bool   // sorts on Cell.Num, and the first click sorts descending
}

type Row struct {
	ID    string // set by key
	Sel   string // set by key: the sel query value that opens the row in the inspector
	Key   string // container id or pid
	Glyph string // status glyph, empty for none
	Cells []Cell
}

type Cell struct {
	Col, Text, Title, Class string
	Series                  string // a graph series drawn in the cell, see live.js
	Num                     float64
}

// key gives each row its element id and each cell its column, after the table has its ID.
func (t *Table) key() {
	for i, r := range t.Rows {
		t.Rows[i].ID, t.Rows[i].Sel = t.ID+"-"+r.Key, t.Kind+":"+r.Key
		for j := range r.Cells {
			r.Cells[j].Col = t.Cols[j].Key
		}
	}
}

// By is the applied sort, as in the URL.
func (t Table) By() string {
	if t.Desc {
		return "-" + t.Sort
	}
	return t.Sort
}

// order sorts the rows on a value such as "-cpu" (descending) or "name". A value that names
// no column falls back to def. It returns the value it applied.
func (t *Table) order(v, def string) string {
	key := strings.TrimPrefix(v, "-")
	i := slices.IndexFunc(t.Cols, func(c Col) bool { return c.Key == key })
	if i < 0 {
		return t.order(def, def)
	}
	t.Sort, t.Desc = key, key != v
	slices.SortStableFunc(t.Rows, func(a, b Row) int {
		x, y := a.Cells[i], b.Cells[i]
		c := cmp.Compare(x.Num, y.Num)
		if !t.Cols[i].Num {
			c = strings.Compare(strings.ToLower(x.Text), strings.ToLower(y.Text))
		}
		if t.Desc {
			return -c
		}
		return c
	})
	return v
}

// Next is the sort value that a click on the header of c asks for.
func (t Table) Next(c Col) string {
	desc := c.Num
	if c.Key == t.Sort {
		desc = !t.Desc
	}
	if desc {
		return "-" + c.Key
	}
	return c.Key
}

// listVM is a view built on the table grammar: Containers and Processes.
type listVM struct {
	Table
	Q, State string
	Segs     []seg  // the state control, containers only
	Note     string // one line under the title
}

type seg struct {
	Key string
	N   int
}

// list builds a table view from the query of its URL: the filter, the state and the sort
// (design.md section 14). The page and the live socket both build it, see pageData.
func list(v view, snap *Snapshot, qs url.Values) *listVM {
	l := &listVM{Q: strings.TrimSpace(qs.Get("q"))}
	def := "-cpu"
	if v.Key == "processes" {
		l.Table, def = processTable(snap, l.Q), "-memory"
		if n := len(snap.Procs); n > 0 {
			l.Note = fmt.Sprintf("Top %d by CPU from the agent, shown by memory. Sort by cpu to see the live view.", n)
		}
	} else {
		l.Table, l.Segs, l.State = containerTable(snap, l.Q, qs.Get("state"))
	}
	l.order(qs.Get("sort"), def)
	l.key()
	return l
}

// Query is the query of the canonical URL of what the view shows. The live socket renders from it.
func (l *listVM) Query() url.Values {
	q := url.Values{"q": {l.Q}, "sort": {l.By()}}
	if l.State != "" {
		q.Set("state", l.State)
	}
	return q
}

// match reports whether a field contains q, ignoring case.
func match(q string, fields ...string) bool {
	q = strings.ToLower(q)
	return slices.ContainsFunc(fields, func(f string) bool { return strings.Contains(strings.ToLower(f), q) })
}

// -- containers, design.md section 5.2 --------------------------------------------

var stateFilters = []struct {
	Key string
	In  func(Container) bool
}{
	{"all", func(Container) bool { return true }},
	{"running", func(c Container) bool { return c.State == "running" }},
	{"stopped", func(c Container) bool { return c.State != "running" }},
	{"unhealthy", func(c Container) bool { return c.Health == "unhealthy" }},
}

// containerTable returns the rows that match q and state, the counts for the state control,
// which ignore q, and the state it applied.
func containerTable(snap *Snapshot, q, state string) (Table, []seg, string) {
	t := Table{ID: "containers", Kind: "container", Empty: "No containers match this filter.", Cols: []Col{{"name", false}, {"image", false},
		{"state", false}, {"health", false}, {"cpu", true}, {"memory", true}, {"up", true}}}
	if len(snap.Containers) == 0 {
		t.Empty = "No containers reported. The agent may not have access to the Docker socket."
	}
	in, segs := stateFilters[0], make([]seg, len(stateFilters))
	for i, f := range stateFilters {
		segs[i].Key = f.Key
		for _, c := range snap.Containers {
			if f.In(c) {
				segs[i].N++
			}
		}
		if f.Key == state {
			in = f
		}
	}
	names := displayNames(snap.Containers)
	cs := slices.Clone(snap.Containers)
	slices.SortFunc(cs, func(a, b Container) int { return strings.Compare(names[a.Name], names[b.Name]) })
	for _, c := range cs {
		if !in.In(c) || !match(q, c.Name, c.Image) {
			continue
		}
		code := exitCode(c.Status)
		cpu := Cell{Text: fmt.Sprintf("%.1f%%", c.CPUPct), Num: c.CPUPct, Series: "c-" + c.ID}
		if c.State == "exited" {
			cpu = Cell{Text: fmt.Sprintf("code %d", code)}
		} else if c.State != "running" {
			cpu = Cell{}
		}
		name := Cell{Text: names[c.Name], Title: c.Name}
		if bareHash.MatchString(c.Name) {
			name.Class = "mono"
		}
		up, sec := age(c.Status)
		t.Rows = append(t.Rows, Row{Key: c.ID, Glyph: glyph(c, code), Cells: []Cell{name,
			{Text: c.Image, Title: c.Image}, {Text: c.State}, {Text: c.Health},
			cpu, {Text: memText(c, snap.Mem.Total), Num: float64(c.MemUsed)}, {Text: up, Num: sec}}})
	}
	return t, segs, in.Key
}

func exitCode(status string) (code int) {
	fmt.Sscanf(status, "Exited (%d)", &code)
	return code
}

// memText is the memory of a container: used, and the limit only when it is below host RAM,
// because an unlimited container reports host RAM as its limit.
func memText(c Container, host uint64) string {
	if c.MemUsed == 0 {
		return ""
	}
	if c.MemLimit > 0 && c.MemLimit < host {
		return fmtBytes(c.MemUsed) + " / " + fmtBytes(c.MemLimit)
	}
	return fmtBytes(c.MemUsed)
}

// Coolify appends a 24 character id, and often a 12 digit timestamp, to container names.
// An application container has no service name before the id, so it keeps the id.
var (
	coolifySuffix = regexp.MustCompile(`-[a-z0-9]{24}(-\d{12})?$`)
	bareHash      = regexp.MustCompile(`^[a-z0-9]{24}(-\d{12})?$`)
)

func trimName(s string) string {
	if bareHash.MatchString(s) {
		return s[:24]
	}
	if t := coolifySuffix.ReplaceAllString(s, ""); t != "" {
		return t
	}
	return s
}

// displayNames maps each container name to the name its row shows. Names that strip to the
// same display name keep their suffix.
func displayNames(cs []Container) map[string]string {
	out, n := map[string]string{}, map[string]int{}
	for _, c := range cs {
		out[c.Name] = trimName(c.Name)
		n[out[c.Name]]++
	}
	for full, short := range out {
		if n[short] > 1 {
			out[full] = full
		}
	}
	return out
}

// glyph names the status glyph for the state, health and exit code of a container.
func glyph(c Container, code int) string {
	switch {
	case c.State == "running" && slices.Contains([]string{"healthy", "unhealthy", "starting"}, c.Health):
		return c.Health
	case c.State == "running", c.State == "restarting":
		return c.State
	case c.State == "dead", code != 0:
		return "failed"
	}
	return "stopped" // exited zero, paused, created
}

// Docker's status says how long a container is in its state, for example "Up 2 weeks
// (healthy)" or "Exited (3) 3 hours ago". The agent sends no timestamp, so the up column
// reads it from there.
var ageRe = regexp.MustCompile(`\b(\d+|an?) (second|minute|hour|day|week|month|year)`)

var ageUnits = map[string]struct {
	label string
	sec   float64
}{
	"second": {"s", 1}, "minute": {"min", 60}, "hour": {"h", 3600}, "day": {"d", 86400},
	"week": {"w", 604800}, "month": {"mo", 2629800}, "year": {"y", 31557600},
}

func age(status string) (string, float64) {
	m := ageRe.FindStringSubmatch(status)
	if m == nil {
		return "", 0
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		n = 1 // "About a minute", "Less than a second"
	}
	u := ageUnits[m[2]]
	return fmt.Sprintf("%d %s", n, u.label), float64(n) * u.sec
}

// -- processes, design.md section 5.3 ---------------------------------------------

var digits = regexp.MustCompile(`^\d+$`)

func processTable(snap *Snapshot, q string) Table {
	t := Table{ID: "processes", Kind: "process", Empty: "No processes match this filter.", Cols: []Col{{"pid", true}, {"name", false},
		{"user", false}, {"cpu", true}, {"memory", true}, {"threads", true}, {"command", false}}}
	ps := slices.Clone(snap.Procs)
	slices.SortFunc(ps, func(a, b Proc) int { return cmp.Or(strings.Compare(a.Name, b.Name), cmp.Compare(a.PID, b.PID)) })
	for _, p := range ps {
		pid := strconv.Itoa(p.PID)
		if !match(q, p.Name, p.User, p.Cmd, pid) {
			continue
		}
		user := Cell{Text: p.User}
		if digits.MatchString(p.User) {
			user.Class = "mono" // a UID with no passwd entry on the host: a process in a container
		}
		t.Rows = append(t.Rows, Row{Key: pid, Cells: []Cell{{Text: pid, Num: float64(p.PID)}, {Text: p.Name}, user,
			{Text: fmt.Sprintf("%.1f%%", p.CPUPct), Num: p.CPUPct}, {Text: fmtBytes(p.RSS), Num: float64(p.RSS)},
			{Text: strconv.Itoa(p.Threads), Num: float64(p.Threads)}, {Text: p.Cmd, Title: p.Cmd}}})
	}
	return t
}
