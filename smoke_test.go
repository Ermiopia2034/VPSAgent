package main

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The payload from apidoc.md section 3.1, unchanged.
const sampleSnapshot = `{
  "type": "snapshot", "ts": 1789066250850,
  "host": {"hostname":"mail.gafattechnologies.com","uptime":4074552,"cores":6,"load1":0.47,"load5":0.84,"load15":0.97},
  "cpu": {"total":16.87,"per_core":[16.24,18.27,16.75,13.78,20.81,15.38]},
  "mem": {"total":12541456384,"used":6155759616,"available":6385696768,"cached":4028911616,
          "free":3083137024,"used_pct":49.08,"swap_total":8589930496,"swap_used":8126464},
  "disks": [{"mount":"/","device":"/dev/sda1","total":206900281344,"used":46831345664,
             "used_pct":22.64,"read_bps":0,"write_bps":2047}],
  "net": [{"iface":"eth0","rx_bps":36,"tx_bps":26,"rx_total":52000035851,"tx_total":21028173459}],
  "procs": [{"pid":2770180,"name":"dockerd","cmd":"/usr/bin/dockerd -H fd:// --containerd=/run/containerd/containerd.sock",
             "user":"root","threads":33,"rss":347688960,"cpu_pct":4.15}],
  "containers": [{"id":"fd8c45435501","name":"core-krvfkyt042xgfnky6r5gyh32-193007933683","image":"n8nio/n8n:latest",
                  "state":"running","status":"Up 2 weeks (healthy)","health":"healthy",
                  "cpu_pct":0.41,"mem_used":449941504,"mem_limit":2147483648}]
}`

const sampleEvent = `{"type":"event","ts":1789065476100,"kind":"container.die","container":"vpsagent-test",
                      "attrs":{"image":"alpine","exitCode":"3"}}`
const sampleAlert = `{"type":"alert","ts":1789065476150,"rule":"disk_high","key":"disk_high:/","severity":"crit",
                      "msg":"disk / at 91%","value":91.2,"firing":true}`
const sampleCrash = `{"type":"alert","ts":1789065476150,"rule":"container_crash","key":"container_crash:test",
                      "severity":"warn","msg":"test exited with code 3","firing":true}`

func loaded(t *testing.T) *Store {
	t.Helper()
	st := NewStore()
	for _, f := range []string{sampleSnapshot, sampleEvent, sampleAlert, sampleCrash} {
		if !handleFrame([]byte(f), st) {
			t.Fatalf("frame not accepted: %.40s", f)
		}
	}
	st.SetUp()
	return st
}

func TestSchema(t *testing.T) {
	st := loaded(t)
	snap, _, _ := st.Snap()
	if snap.Host.Cores != 6 || snap.CPU.Total != 16.87 || len(snap.CPU.PerCore) != 6 {
		t.Fatalf("host or cpu did not decode: %+v", snap.Host)
	}
	if snap.Mem.UsedPct != 49.08 || snap.Disks[0].Mount != "/" || snap.Net[0].Iface != "eth0" {
		t.Fatal("mem, disk or net did not decode")
	}
	if snap.Procs[0].PID != 2770180 || snap.Containers[0].ID != "fd8c45435501" {
		t.Fatal("procs or containers did not decode")
	}
	if got := trimName(snap.Containers[0].Name); got != "core" {
		t.Fatalf("coolify suffix not trimmed: %q", got)
	}
	if rows := st.Alerts(); len(rows) != 2 || !rows[0].Firing || rows[0].Severity != "crit" {
		t.Fatalf("alert rows: %+v", rows)
	}
	if es, _ := st.Entries(0, 10, func(Entry) bool { return true }); len(es) != 3 {
		t.Fatalf("%d entries in the history, want the event and the two alerts", len(es))
	}
}

func testServer(t *testing.T, password string) http.Handler {
	t.Helper()
	cfg := &Config{Title: "test", AgentURL: "https://a", AgentToken: "x", Password: password,
		Secret: []byte("secret"), Version: "test", WebhookToken: "hook"}
	s, err := newServer(cfg, loaded(t), assets)
	if err != nil {
		t.Fatal(err)
	}
	return s.routes(assets)
}

func TestPages(t *testing.T) {
	h := testServer(t, "")
	for _, v := range views {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, v.Path, nil))
		body := w.Body.String()
		switch {
		case w.Code != http.StatusOK:
			t.Fatalf("%s: status %d", v.Path, w.Code)
		case strings.Contains(body, "ZgotmplZ"):
			t.Fatalf("%s: html/template blanked a value", v.Path)
		case !strings.Contains(body, `href="`+v.Path+`" aria-current="page"`):
			t.Fatalf("%s: nav does not mark the view as current", v.Path)
		case !strings.Contains(body, "mail.gafattechnologies.com") || !strings.Contains(body, "2 alerts"):
			t.Fatalf("%s: header or alerts row lost the store data", v.Path)
		}
	}
}

func TestEmptyStore(t *testing.T) {
	cfg := &Config{Title: "test", AgentURL: "https://a", AgentToken: "x", Secret: []byte("s"), Version: "t"}
	s, err := newServer(cfg, NewStore(), assets)
	if err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]int{"/": 200, "/containers": 200, "/nope": 404} {
		w := httptest.NewRecorder()
		s.routes(assets).ServeHTTP(w, httptest.NewRequest(http.MethodGet, p, nil))
		if w.Code != want {
			t.Fatalf("%s with no snapshot: status %d, want %d", p, w.Code, want)
		}
	}
}

// design.md section 8: a 401 from the agent replaces main with the message and Retry, and
// main does not poll.
func TestAuthFailed(t *testing.T) {
	st := NewStore()
	st.SetDown("handshake 401", time.Time{}, true)
	s, _ := newServer(&Config{Title: "test", Secret: []byte("s"), Version: "t"}, st, assets)
	w := httptest.NewRecorder()
	s.routes(assets).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/containers", nil))
	if b := w.Body.String(); !strings.Contains(b, "could not authenticate") || !strings.Contains(b, "/reconnect") || strings.Contains(b, "every 3s") {
		t.Fatalf("auth page, status %d: %s", w.Code, b)
	}
}

// redesign-plan.md M2: the dev page renders, and the import map gives graphs.js the version.
// M8 keeps the page, so it has to keep working. No eye looks at it between redesigns, and a
// renamed export of graphs.js would break it in silence, so the imports are checked here.
func TestDevGraphs(t *testing.T) {
	w := httptest.NewRecorder()
	testServer(t, "").ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/dev/graphs", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `{"/static/graphs.js": "/static/graphs.js?v=test"}`) {
		t.Fatalf("dev page: status %d, or graphs.js has no version in the import map", w.Code)
	}
	dev, _ := fs.ReadFile(assets, "static/graphs-dev.js")
	graphs, _ := fs.ReadFile(assets, "static/graphs.js")
	m := regexp.MustCompile(`import \{([^}]*)\} from "\./graphs\.js"`).FindSubmatch(dev)
	if m == nil {
		t.Fatal("graphs-dev.js does not import from graphs.js")
	}
	for _, name := range strings.Split(string(m[1]), ",") {
		name = strings.TrimSpace(name)
		if !regexp.MustCompile(`export (class|function|const) ` + name + `\b`).Match(graphs) {
			t.Errorf("graphs-dev.js imports %s, which graphs.js does not export", name)
		}
	}
}

// redesign-plan.md M6: the phone layout needs markup where CSS cannot do it alone. The count
// badge of the alerts tab, the header controls that replace the sidebar foot, and the pause hint,
// which belongs to the Containers list only.
func TestResponsive(t *testing.T) {
	h := testServer(t, "")
	get := func(path string) string {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status %d", path, w.Code)
		}
		return w.Body.String()
	}
	body := get("/containers")
	for _, want := range []string{`<span class="badge crit">2</span>`, `<div class="phone">`, `id="hint"`} {
		if !strings.Contains(body, want) {
			t.Errorf("containers: no %s", want)
		}
	}
	if strings.Contains(get("/processes"), `id="hint"`) {
		t.Error("the pause hint is on Processes too")
	}
}

// design.md section 2: tokens.css is the only file that names a colour or a font size.
func TestTokensOnly(t *testing.T) {
	hard := regexp.MustCompile(`#|rgba?\(|hsla?\(|(font-size|line-height):\s*[^v\s]`)
	css, _ := fs.Glob(assets, "static/*.css")
	for _, f := range css {
		b, _ := fs.ReadFile(assets, f)
		if m := hard.Find(b); f != "static/tokens.css" && m != nil {
			t.Errorf("%s: %q is hardcoded, use a token from tokens.css", f, m)
		}
	}
}

func TestAuthAndWebhook(t *testing.T) {
	h := testServer(t, "pw")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusSeeOther {
		t.Fatalf("unauthenticated page: want redirect, got %d", w.Code)
	}
	w = httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/containers", nil)
	r.Header.Set("HX-Request", "true")
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized || w.Header().Get("HX-Redirect") != "/login" {
		t.Fatalf("unauthenticated fragment: got %d %q", w.Code, w.Header().Get("HX-Redirect"))
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hooks/wrong/alert", strings.NewReader(sampleAlert)))
	if w.Code != http.StatusNotFound {
		t.Fatalf("webhook with wrong token: got %d", w.Code)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hooks/hook/alert", strings.NewReader(sampleAlert)))
	if w.Code != http.StatusNoContent {
		t.Fatalf("webhook: got %d", w.Code)
	}
	// The agent may post the alert without the "type" field.
	noType := `{"ts":1789065476150,"rule":"mem_low","key":"mem_low","severity":"warn","msg":"memory low","firing":true}`
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hooks/hook/alert", strings.NewReader(noType)))
	if w.Code != http.StatusNoContent {
		t.Fatalf("webhook without type: got %d", w.Code)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hooks/hook/alert", strings.NewReader(`{"hello":1}`)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("webhook with junk: got %d", w.Code)
	}
}

// design.md section 10: motion is spent on four things, and redesign-plan.md M7 asks for
// nothing outside it. So the stylesheet may name motion only for the inspector, a new feed
// row and a toast, and it must answer prefers-reduced-motion.
func TestMotionBudget(t *testing.T) {
	b, err := fs.ReadFile(assets, "static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	budget := regexp.MustCompile(`^\s*(\.inspector\.(in|out)|\.feed tr\.new|\.toast(\.out)?)[\s,{]`)
	for _, line := range strings.Split(css, "\n") {
		if !strings.Contains(line, "animation") && !strings.Contains(line, "transition") {
			continue
		}
		if !budget.MatchString(line) {
			t.Errorf("motion outside the budget of design.md section 10: %s", strings.TrimSpace(line))
		}
	}
	if !strings.Contains(css, "@media (prefers-reduced-motion: reduce)") {
		t.Error("the stylesheet does not answer prefers-reduced-motion")
	}
}
