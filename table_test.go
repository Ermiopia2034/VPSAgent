package main

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func fixture(t *testing.T) *Store {
	t.Helper()
	st := NewStore()
	if err := loadFixture("testdata/snapshot.json", st); err != nil {
		t.Fatal(err)
	}
	return st
}

// design.md section 5.2, against the Coolify names in the fixture.
func TestDisplayNames(t *testing.T) {
	snap, _, _ := fixture(t).Snap()
	got := displayNames(snap.Containers)
	for full, want := range map[string]string{
		"n8n": "n8n",
		"core-krvfkyt042xgfnky6r5gyh32-193007933683": "core",       // id and timestamp
		"open-webui-m4k8wsc0o8g4kcoc4w0kgo8s":        "open-webui", // id only
		"worker-2":                                   "worker-2",
		"rolw5vj4pq2v65f3te66kxkj":                   "rolw5vj4pq2v65f3te66kxkj",                  // bare hash
		"ek8w0c4gsk0wwos4c8gk4cks-102233445566":      "ek8w0c4gsk0wwos4c8gk4cks",                  // application: id and timestamp
		"api-ogc4c8wks0wswgkocoo0g4ks-201305114522":  "api-ogc4c8wks0wswgkocoo0g4ks-201305114522", // collision
		"api-ogc4c8wks0wswgkocoo0g4ks-193007933683":  "api-ogc4c8wks0wswgkocoo0g4ks-193007933683",
	} {
		if got[full] != want {
			t.Errorf("%s: shows %q, want %q", full, got[full], want)
		}
	}
	if len(got) != len(snap.Containers) {
		t.Errorf("%d names for %d containers", len(got), len(snap.Containers))
	}
}

func TestContainerTable(t *testing.T) {
	snap, _, _ := fixture(t).Snap()
	tbl, segs, state := containerTable(snap, "", "nope")
	if state != "all" || len(tbl.Rows) != len(snap.Containers) {
		t.Fatalf("unknown state: applied %q with %d rows", state, len(tbl.Rows))
	}
	if want := []seg{{"all", 18}, {"running", 12}, {"stopped", 6}, {"unhealthy", 1}}; !slices.Equal(segs, want) {
		t.Errorf("segment counts %v, want %v", segs, want)
	}
	rows := map[string]Row{}
	for _, r := range tbl.Rows {
		rows[r.Key] = r
	}
	for id, want := range map[string][2]string{ // glyph, then the cpu and memory cells
		"fd8c45435501": {"healthy", "0.4% 429 MiB / 2 GiB"}, // limit below host RAM
		"0b7e2c9d4a11": {"healthy", "14.9% 170 MiB"},        // unlimited: no ratio
		"a93f0e61c2d4": {"running", "0.9% 120 MiB"},
		"6a2d9e4f1b85": {"starting", "0.1% 12 MiB / 1 GiB"},
		"d05f3a8c6e21": {"unhealthy", "0.7% 84 MiB"},
		"8c5a0f3e7d12": {"failed", "code 3 "},
		"3e9d2b6a0c47": {"stopped", "code 0 "},
		"f7a1c3e5b920": {"stopped", " 100 MiB"},
		"2d4f6a8c0e13": {"stopped", " "},
		"b1e4c7a0d396": {"restarting", " "},
	} {
		r := rows[id]
		if got := r.Cells[4].Text + " " + r.Cells[5].Text; r.Glyph != want[0] || got != want[1] {
			t.Errorf("%s: glyph %q, cells %q; want %q, %q", id, r.Glyph, got, want[0], want[1])
		}
	}
	if up := rows["fd8c45435501"].Cells[6].Text; up != "2 w" {
		t.Errorf("up from %q: %q", "Up 2 weeks (healthy)", up)
	}
	if n := rows["7c0e5a9b2d38"].Cells[0]; n.Class != "mono" || rows["fd8c45435501"].Cells[0].Class != "" {
		t.Errorf("an id with a timestamp is not mono, or a plain name is: %+v", n)
	}
	tbl, _, _ = containerTable(snap, "POSTGRES:18", "running") // the filter matches the image, any case
	if len(tbl.Rows) != 1 || tbl.Rows[0].Key != "1f6c8b2d0e93" {
		t.Errorf("filter on image: %d rows", len(tbl.Rows))
	}
}

// keys returns the row keys of a rendered page, in order.
func keys(body string) []string {
	var out []string
	for _, m := range regexp.MustCompile(`data-sel="[a-z]+:([^"]+)"`).FindAllStringSubmatch(body, -1) {
		out = append(out, m[1])
	}
	return out
}

func TestTableViews(t *testing.T) {
	cfg := &Config{Title: "test", Secret: []byte("s"), Version: "t"}
	s, err := newServer(cfg, fixture(t), assets)
	if err != nil {
		t.Fatal(err)
	}
	h := s.routes(assets)
	get := func(path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "ZgotmplZ") {
			t.Fatalf("%s: status %d or a blanked value", path, w.Code)
		}
		return w
	}

	// Default sorts: containers by cpu, processes by memory.
	if k := keys(get("/containers").Body.String()); len(k) != 18 || k[0] != "0b7e2c9d4a11" {
		t.Errorf("containers by cpu: %v", k)
	}
	body := get("/processes").Body.String()
	if k := keys(body); len(k) != 15 || k[0] != "2981" {
		t.Errorf("processes by memory: %v", k)
	}
	if !strings.Contains(body, `<td class="c-user mono">10001</td>`) || !strings.Contains(body, `<td class="c-user">root</td>`) {
		t.Error("a numeric user is not mono, or a named user is")
	}

	// A sort from the URL is kept in a cookie, and a URL without a sort reads it.
	w := get("/containers?sort=name")
	c := w.Result().Cookies()
	if len(c) != 1 || c[0].Value != "name" {
		t.Fatalf("sort cookie: %v", c)
	}
	if k := keys(get("/containers", c[0]).Body.String()); k[0] != "9d3b6f0a2e57" || k[len(k)-1] != "a93f0e61c2d4" {
		t.Errorf("reload with the cookie is not by name: %v", k)
	}
	if k := keys(get("/containers?sort=-bogus", c[0]).Body.String()); k[0] != "0b7e2c9d4a11" {
		t.Errorf("an unknown sort does not fall back to cpu: %v", k)
	}

	// Filter and state come from the URL, and the header asks for the next direction.
	body = get("/containers?q=api&state=stopped&sort=cpu").Body.String()
	if k := keys(body); len(k) != 1 || k[0] != "9d3b6f0a2e57" {
		t.Errorf("filter and state: %v", k)
	}
	for _, want := range []string{`value="api"`, `value="stopped" checked`, `aria-sort="ascending"><button id="sort-cpu" type="submit" form="query" name="sort" value="-cpu"`} {
		if !strings.Contains(body, want) {
			t.Errorf("page lost %s", want)
		}
	}
}
