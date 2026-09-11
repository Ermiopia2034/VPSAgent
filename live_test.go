package main

import (
	"context"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func dial(t *testing.T, h *httptest.Server) (*websocket.Conn, func() string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(h.URL, "http")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.CloseNow() })
	return c, func() string {
		_, b, err := c.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
}

// redesign-plan.md M3: after the browser names its view, a frame sends only the rows that
// changed, in a message without other elements (see diff).
func TestLive(t *testing.T) {
	st := fixture(t)
	s, _ := newServer(&Config{Title: "test", Secret: []byte("s"), Version: "t"}, st, assets)
	h := httptest.NewServer(s.routes(assets))
	defer h.Close()
	c, read := dial(t, h)

	if m := read(); !strings.Contains(m, `"conn":{"auth":false,"retry":0,"up":true}`) || !strings.Contains(m, `"frames":[{"s":{`) {
		t.Fatalf("first message: %.200s", m)
	}
	c.Write(context.Background(), websocket.MessageText, []byte("7 /containers?sort=-cpu"))
	if m := read(); !strings.HasPrefix(m, `<!--7--><a id="nav-alerts"`) || strings.Contains(m, "<t") {
		t.Fatalf("the elements of the view: %.200s", m)
	}
	if m := read(); !strings.HasPrefix(m, `<!--7--><tbody id="rows-containers">`) {
		t.Fatalf("the table of the view: %.200s", m)
	}

	snap, _, _ := st.Snap()
	next := *snap
	next.TS += 2000
	next.Containers = slices.Clone(snap.Containers)
	next.Containers[0].MemUsed += 1 << 20 // n8n: a new memory value, the same place in the cpu order
	next.Host.Uptime += 3600              // and a new host element
	st.PutSnapshot(&next)
	if m := read(); !strings.HasPrefix(m, `{"frames":[`) {
		t.Fatalf("graph frame: %.200s", m)
	}
	if m := read(); !strings.HasPrefix(m, `<!--7--><span id="host"`) || strings.Contains(m, "<t") {
		t.Fatalf("elements alone: %s", m)
	}
	m := read()
	want := `<!--7--><tbody hx-swap-oob="delete:#containers-fd8c45435501"></tbody><tbody hx-swap-oob="beforeend:#rows-containers"><tr id="containers-fd8c45435501"`
	if !strings.HasPrefix(m, want) || strings.Count(m, "<tr ") != 1 || !strings.HasSuffix(m, "</template>") {
		t.Fatalf("one changed row, then the order: %s", m)
	}
}

// design.md section 5.3: a selected process that leaves the top 40 keeps its last values in the
// inspector, and the inspector says so.
func TestLiveGone(t *testing.T) {
	st := fixture(t)
	s, _ := newServer(&Config{Title: "test", Secret: []byte("s"), Version: "t"}, st, assets)
	h := httptest.NewServer(s.routes(assets))
	defer h.Close()
	c, read := dial(t, h)
	read() // the connection and the frames
	c.Write(context.Background(), websocket.MessageText, []byte("1 /processes?sel=process:1938"))
	if m := read(); !strings.Contains(m, `<dl id="insp-facts"`) {
		t.Fatalf("the inspector parts: %.300s", m)
	}
	read() // the table
	snap, _, _ := st.Snap()
	next := *snap
	next.TS += 2000
	next.Procs = snap.Procs[1:] // pid 1938 is the first
	st.PutSnapshot(&next)
	read() // the frame
	if m := read(); !strings.Contains(m, "No longer in the top 14.") || strings.Contains(m, "insp-facts") {
		t.Fatalf("gone: %s", m)
	}
}

func TestDiff(t *testing.T) {
	body := func(ids ...string) part {
		p := part{id: "rows-x", html: "<tbody>" + strings.Join(ids, "") + "</tbody>", rows: []part{}}
		for _, id := range ids {
			p.rows = append(p.rows, part{id: id, html: `<tr id="` + id + `"></tr>`})
		}
		return p
	}
	sh := shown{html: map[string]string{}, order: map[string][]string{}}
	tables := func(ps ...part) string { return sh.diff(ps)[1] }
	if got := tables(body("a", "b")); got != "<tbody>ab</tbody>" {
		t.Fatalf("a new table sends its body: %q", got)
	}
	got := tables(body("b", "c"))
	for _, want := range []string{`<tbody hx-swap-oob="beforeend:#rows-x"><tr id="c"></tr></tbody>`, `<tbody hx-swap-oob="delete:#a"></tbody>`, `<template id="rows-x-order" data-order="b c">`} {
		if !strings.Contains(got, want) {
			t.Errorf("diff lost %s: %s", want, got)
		}
	}
	if strings.Contains(got, `<tr id="b">`) {
		t.Errorf("an unchanged row was sent: %s", got)
	}
	if got := tables(body("b", "c")); got != "" {
		t.Errorf("an unchanged table sends nothing: %q", got)
	}
	if got := tables(body()); got != "<tbody></tbody>" {
		t.Errorf("a table that becomes empty sends its body: %q", got)
	}
}

// design.md section 8: a 401 must not loop. A socket without a session is closed with 4001,
// which the extension does not retry.
func TestLiveSignIn(t *testing.T) {
	h := httptest.NewServer(testServer(t, "pw"))
	defer h.Close()
	c, _ := dial(t, h)
	if _, _, err := c.Read(context.Background()); websocket.CloseStatus(err) != 4001 {
		t.Fatalf("want close 4001, got %v", err)
	}
}
