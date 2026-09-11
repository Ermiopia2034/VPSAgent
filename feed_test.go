package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/coder/websocket"
)

const snapTS = 1789066250850 // the ts of sampleSnapshot and of the fixture

// alertJSON is an alert frame of apidoc.md section 3.3.
func alertJSON(ts int64, key, sev, msg string, firing bool) string {
	rule, _, _ := strings.Cut(key, ":")
	return fmt.Sprintf(`{"type":"alert","ts":%d,"rule":%q,"key":%q,"severity":%q,"msg":%q,"firing":%t}`, ts, rule, key, sev, msg, firing)
}

func getter(t *testing.T, st *Store) func(string) string {
	s, _ := newServer(&Config{Title: "test", Secret: []byte("s"), Version: "t"}, st, assets)
	return func(path string) string {
		w := httptest.NewRecorder()
		s.routes(assets).ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "ZgotmplZ") {
			t.Fatalf("%s: status %d or a blanked value", path, w.Code)
		}
		return w.Body.String()
	}
}

// redesign-plan.md track B: the history survives a restart. A reminder, or a fire of a key that
// fires already (after an agent restart), makes no feed row. A copy from the other path is dropped.
func TestHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	t0 := int64(snapTS - 50*60*1000)
	frames := []string{sampleSnapshot, sampleEvent,
		alertJSON(t0, "disk_high:/", "crit", "disk / at 91%", true),
		alertJSON(t0+60000, "disk_high:/", "crit", "still: disk / at 92%", true),
		alertJSON(t0+120000, "disk_high:/", "crit", "disk / at 92%", true), // the agent restarted
		alertJSON(t0+180000, "mem_low", "crit", "memory low", true),
		alertJSON(t0+240000, "mem_low", "crit", "resolved: memory low", false),
		alertJSON(t0+300000, "container_crash:n8n", "crit", "n8n exited with code 137", true),
	}
	frames = append(frames, frames[len(frames)-1]) // the copy from the webhook
	check := func(st *Store) {
		t.Helper()
		all, _ := st.Entries(0, 100, func(Entry) bool { return true })
		feed, _ := st.Entries(0, 100, func(e Entry) bool { return !e.Repeat })
		rows, keys := st.Alerts(), []string{}
		for _, r := range rows {
			keys = append(keys, r.Key)
		}
		if len(all) != 7 || len(feed) != 5 || !slices.Equal(keys, []string{"container_crash:n8n", "disk_high:/", "mem_low"}) {
			t.Fatalf("%d entries, %d in the feed, rows %v", len(all), len(feed), keys)
		}
		if rows[1].First != t0 || rows[2].Firing {
			t.Errorf("disk_high is not one episode, or mem_low fires: %+v", rows)
		}
	}
	st := NewStore()
	if err := st.Open(path); err != nil {
		t.Fatal(err)
	}
	for _, f := range frames {
		handleFrame([]byte(f), st)
	}
	check(st)
	st = NewStore()
	if err := st.Open(path); err != nil {
		t.Fatal(err)
	}
	handleFrame([]byte(sampleSnapshot), st) // the clock of the agent
	check(st)

	path = filepath.Join(t.TempDir(), "full.jsonl") // a full file keeps its newest three quarters
	st = NewStore()
	st.Open(path)
	for i := range histCap + 1 {
		st.PutEvent(Event{TS: snapTS + int64(i), Kind: "container.start", Container: "n8n"})
	}
	st = NewStore()
	st.Open(path)
	if all, _ := st.Entries(0, histCap, func(Entry) bool { return true }); len(all) != histCap*3/4 {
		t.Errorf("after compaction the file has %d entries", len(all))
	}
}

// design.md section 5.4: the feed groups the history by day, a row with a container opens it, and
// an older page follows a full one.
func TestActivity(t *testing.T) {
	st := fixture(t)
	for _, f := range []string{sampleEvent, sampleCrash} {
		handleFrame([]byte(f), st)
	}
	st.PutEvent(Event{TS: 1789065476200, Kind: "container.start", Container: "rolw5vj4pq2v65f3te66kxkj"}) // a bare hash
	get := getter(t, st)
	body := get("/activity")
	for _, want := range []string{`class="day"><th colspan="6">`, `<tr id="activity-1" data-sel="container:8c5a0f3e7d12" class="crit">`,
		`<td class="c-kind">die</td><td class="c-subject" title="vpsagent-test">vpsagent-test</td><td class="c-detail">exitCode 3</td>`,
		`<tr id="activity-2" data-sel="alert:container_crash:test">`, `<td class="c-subject mono" title="rolw5vj4pq2v65f3te66kxkj">rolw5vj4pq2v65f3te66kxkj</td>`} {
		if !strings.Contains(body, want) {
			t.Errorf("activity: no %s", want)
		}
	}
	for i := range 150 {
		st.PutEvent(Event{TS: snapTS - int64(i+1)*1000, Kind: "container.start", Container: "n8n"})
	}
	body = get("/activity?show=events")
	older := regexp.MustCompile(`href="(/activity\?before=\d+&amp;show=events)"`).FindStringSubmatch(body)
	if strings.Contains(body, "container_crash") || older == nil || strings.Count(body, `data-sel="container:fd8c45435501"`) != 100 {
		t.Fatalf("first page of events: an alert, no older link, or not 100 rows")
	}
	body = get(strings.ReplaceAll(older[1], "&amp;", "&"))
	if n := strings.Count(body, `data-sel="container:fd8c45435501"`); n != 50 || !strings.Contains(body, "exitCode 3") || strings.Contains(body, `href="/activity?before=`) {
		t.Errorf("the older page has %d starts, or no die, or an older page", n)
	}
}

// design.md section 5.5: one active row for each key, a resolve lingers in ok, and the history has
// no reminders and follows its filters.
func TestAlertsView(t *testing.T) {
	st := fixture(t)
	for _, f := range []string{sampleCrash,
		alertJSON(snapTS-600000, "disk_high:/", "crit", "disk / at 91%", true),
		alertJSON(snapTS-60000, "disk_high:/", "crit", "still: disk / at 92%", true),
		alertJSON(snapTS-30000, "mem_low", "warn", "memory low", true),
		alertJSON(snapTS-10000, "mem_low", "warn", "resolved: memory low", false),
	} {
		handleFrame([]byte(f), st)
	}
	get := getter(t, st)
	parts := func(path string) (active, history string) {
		body := get(path)
		_, history, _ = strings.Cut(body, `<div id="feed"`)
		return regexp.MustCompile(`(?s)<ul id="alerts-active".*?</ul>`).FindString(body), history
	}
	active, history := parts("/alerts")
	want := `<span class="dot crit"></span><span class="rule">disk_high</span><span class="msg" title="disk / at 92%">disk / at 92%</span><span class="dim">firing 10 min</span>`
	if i, j := strings.Index(active, want), strings.Index(active, `<span class="dot ok"></span><span class="rule">mem_low</span>`); i < 0 || j < i || !strings.Contains(active, "container_crash") {
		t.Errorf("active rows: %s", active)
	}
	if strings.Contains(history, "still:") || !strings.Contains(history, "disk / at 91%") {
		t.Errorf("history: %s", history)
	}
	if _, history = parts("/alerts?sev=warn"); strings.Contains(history, "disk_high") || !strings.Contains(history, "test exited with code 3") {
		t.Error("the warn filter")
	}
	if _, history = parts("/alerts?rule=mem_low"); strings.Contains(history, "container_crash") || !strings.Contains(history, "resolved: memory low") {
		t.Error("the rule filter")
	}
}

// design.md sections 5.4 and 9: a new alert sends a toast, and a new entry is one row patch for the
// first page of Activity.
func TestLiveAlert(t *testing.T) {
	st := fixture(t)
	handleFrame([]byte(sampleEvent), st)
	s, _ := newServer(&Config{Title: "test", Secret: []byte("s"), Version: "t"}, st, assets)
	h := httptest.NewServer(s.routes(assets))
	defer h.Close()
	c, read := dial(t, h)
	read() // the connection and the frames
	c.Write(context.Background(), websocket.MessageText, []byte("3 /activity"))
	read() // the elements
	read() // the table
	handleFrame([]byte(alertJSON(1789065476200, "container_crash:vpsagent-test", "crit", "vpsagent-test exited with code 3", true)), st)
	if m := read(); !strings.Contains(m, `<div hx-swap-oob="beforeend:#toasts"><div class="toast crit"><p class="rule">container_crash</p>`) ||
		!strings.Contains(m, `data-inspect="container:8c5a0f3e7d12">vpsagent-test</button>`) {
		t.Fatalf("toast: %s", m)
	}
	if m := read(); !strings.Contains(m, `<tbody hx-swap-oob="beforeend:#rows-activity"><tr id="activity-2" data-sel="container:8c5a0f3e7d12">`) || strings.Count(m, "<tr ") != 1 {
		t.Fatalf("one new row: %s", m)
	}
}
