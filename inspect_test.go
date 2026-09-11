package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// redesign-plan.md M4: the three inspectors, from the sel query value.
func TestInspector(t *testing.T) {
	st := fixture(t)
	crash := `{"type":"alert","ts":1789065476150,"rule":"container_crash","key":"container_crash:vpsagent-test","severity":"warn","msg":"vpsagent-test exited with code 3","firing":true}`
	for _, f := range []string{sampleEvent, sampleAlert, crash} {
		handleFrame([]byte(f), st, "ws")
	}
	handleFrame([]byte(sampleAlert), st, "webhook") // the same alert from the other path
	if firing, _, _ := st.Alerts(); len(firing[0].History) != 1 {
		t.Fatalf("a duplicate from the webhook is in the history: %d entries", len(firing[0].History))
	}
	s, _ := newServer(&Config{Title: "test", Secret: []byte("s"), Version: "t"}, st, assets)
	h := s.routes(assets)
	get := func(path string) string {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if b := w.Body.String(); w.Code != http.StatusOK || strings.Contains(b, "ZgotmplZ") {
			t.Fatalf("%s: status %d or a blanked value", path, w.Code)
		}
		return w.Body.String()
	}
	for path, want := range map[string][]string{
		"/containers?sel=container:8c5a0f3e7d12": {`name="sel" value="container:8c5a0f3e7d12"`, `sel=container%3A8c5a0f3e7d12&amp;sort=-cpu&amp;state=all"`,
			`data-series="m-8c5a0f3e7d12" data-max="0"`, `<span>die</span>`, "exitCode 3", `data-inspect="alert:container_crash:vpsagent-test">container_crash`},
		"/?sel=container:fd8c45435501":              {`data-max="2147483648"`, `<span title="429 MiB / 2 GiB">`}, // the limit is below host RAM
		"/processes?sel=process:1938":               {`<pre>python -m uvicorn`, `data-series="p-1938"`, `<p id="insp-note" class="note"></p>`},
		"/processes?sel=process:4242":               {"No longer in the top 15."},
		"/?sel=alert:container_crash:vpsagent-test": {`data-inspect="container:8c5a0f3e7d12">vpsagent-test`, "History", "warn"},
	} {
		body := get(path)
		if strings.Contains(body, `<aside id="inspector" class="inspector" aria-label="Inspector" hx-sync="this:replace" data-view="/"`) {
			t.Errorf("%s: the inspector renders for the view without sel", path)
		}
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s: no %s", path, w)
			}
		}
	}
	if body := get("/?sel=nope:1"); !strings.Contains(body, `data-view="/" hidden></aside>`) {
		t.Error("an unknown kind opens the inspector")
	}
}

// design.md section 7: the palette finds a container by its name, its full Coolify name and its image.
func TestPalette(t *testing.T) {
	s, _ := newServer(&Config{Title: "test", Secret: []byte("s"), Version: "t"}, fixture(t), assets)
	for path, want := range map[string]string{"/snapshot": `"hostname":"mail.gafattechnologies.com"`, "/docs/api": "# vpsagent"} {
		w := httptest.NewRecorder()
		s.routes(assets).ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: status %d, no %s", path, w.Code, want)
		}
	}
	w := httptest.NewRecorder()
	s.routes(assets).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/palette", nil))
	var items []paletteItem
	if err := json.Unmarshal(w.Body.Bytes(), &items); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(items, func(p paletteItem) bool { return p.Sel == "container:0b7e2c9d4a11" })
	if i < 0 || len(items) != 18+15 {
		t.Fatalf("%d items, core at %d", len(items), i)
	}
	core := items[i]
	if core.Title != "core" || core.Go != "/containers?sel=container%3A0b7e2c9d4a11" ||
		!slices.Equal(core.Keys, []string{"core-krvfkyt042xgfnky6r5gyh32-193007933683", "core:local"}) {
		t.Errorf("core: %+v", core)
	}
}
