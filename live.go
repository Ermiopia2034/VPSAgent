package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// part is one live region of a view: an element with an id, or a tbody whose rows are
// patched one by one.
type part struct {
	id, html string
	rows     []part // nil for an element
}

// shown is what one browser shows, so that a change sends only the parts that changed.
type shown struct {
	seq   string // the tag of the view the browser asked for last
	view  *view
	qs    url.Values
	html  map[string]string   // element id: the html last sent
	order map[string][]string // tbody id: the row ids last sent
}

// live serves the socket of design.md section 14. The browser says which view it shows, and
// the server sends the regions of that view that changed, as hx-swap-oob fragments tagged
// with the view, so live.js drops a late fragment for an older view. Graph frames and the
// agent connection go as JSON on the same socket.
func (s *Server) live(w http.ResponseWriter, r *http.Request) {
	http.NewResponseController(w).SetWriteDeadline(time.Time{}) // the server WriteTimeout would cut the socket
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{CompressionMode: websocket.CompressionContextTakeover})
	if err != nil {
		return
	}
	defer c.CloseNow()
	if !s.authed(r) {
		// A 401 on the handshake reads as a network error in the browser, which then retries forever.
		c.Close(4001, "sign in")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	asks := make(chan string, 1)
	go func() {
		defer cancel()
		for {
			_, b, err := c.Read(ctx)
			if err != nil {
				return
			}
			select { // only the newest ask matters
			case <-asks:
			default:
			}
			asks <- string(b)
		}
	}()
	ping := time.NewTicker(30 * time.Second)
	defer ping.Stop()
	var (
		sh    shown
		conn  *ConnState
		frame int64
	)
	_, hist := s.st.Since(math.MaxInt64) // a toast is for an alert that comes while the page is open
	for {
		changed := s.st.Changed()
		var js []string
		if st := s.st.Conn(); conn == nil || st != *conn {
			conn = &st
			b, _ := json.Marshal(map[string]any{"up": st.Up, "auth": st.Auth, "retry": max(0, time.Until(st.RetryAt).Milliseconds())})
			js = append(js, `"conn":`+string(b))
		}
		if fs, n := s.st.Frames(frame); len(fs) > 0 {
			frame = n
			js = append(js, `"frames":[`+string(bytes.Join(fs, []byte(",")))+`]`)
		}
		if js != nil && write(ctx, c, "{"+strings.Join(js, ",")+"}") != nil {
			return
		}
		if sh.view != nil {
			ms := sh.diff(s.parts(s.pageData(*sh.view, sh.qs)))
			var es []Entry
			es, hist = s.st.Since(hist)
			ms[0] += s.toasts(es)
			for _, d := range ms {
				if d != "" && write(ctx, c, "<!--"+sh.seq+"-->"+d) != nil {
					return
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-changed:
		case a := <-asks:
			sh.ask(a)
		case <-ping.C: // also finds a browser that went away without a close
			pctx, pcancel := context.WithTimeout(ctx, 10*time.Second)
			err := c.Ping(pctx)
			pcancel()
			if err != nil {
				return
			}
		}
	}
}

func write(ctx context.Context, c *websocket.Conn, msg string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return c.Write(ctx, websocket.MessageText, []byte(msg))
}

// ask reads "seq url" from the browser: a new view, or the same view after a pause. The
// server does not know what that page holds, so it sends every part again.
func (sh *shown) ask(msg string) {
	seq, raw, _ := strings.Cut(msg, " ")
	u, err := url.Parse(raw)
	if err != nil || !digits.MatchString(seq) {
		return
	}
	sh.seq, sh.view, sh.html, sh.order = seq, nil, map[string]string{}, map[string][]string{}
	if i := slices.IndexFunc(views, func(v view) bool { return v.Path == u.Path }); i >= 0 {
		sh.view, sh.qs = &views[i], u.Query()
	}
}

// parts renders the live regions of a view: the sidebar alerts row, the host, and in main
// the overview blocks or the table rows.
func (s *Server) parts(vm pageVM) []part {
	ps := []part{s.part("nav-alerts", "nav-alerts", vm)}
	if vm.Wait != "" {
		return ps // no snapshot, as after a restart of this server: the page keeps what it shows
	}
	ps = append(ps, s.part("host", "host", vm))
	if in := vm.Insp; in != nil {
		ps = append(ps, s.part("insp-note", "insp-note", in))
		if !in.Gone { // gone, the facts keep their last values (design.md section 5.3)
			ps = append(ps, s.part("insp-facts", "insp-facts", in), s.part("insp-list", "insp-list", in))
		}
	}
	switch o, l, f := vm.Overview, vm.List, vm.Feed; {
	case vm.Auth: // main waits for Retry
	case o != nil:
		for _, st := range []stat{o.CPU, o.Mem, o.Disk, o.Load} {
			ps = append(ps, s.part("stat-"+st.Key, "stat", st))
		}
		for _, id := range []string{"net-rates", "swap-use", "top-counts", "top-more", "ov-alerts"} {
			ps = append(ps, s.part(id, id, o))
		}
		ps = append(ps, s.rows(o.Top))
	case l != nil:
		for _, sg := range l.Segs {
			ps = append(ps, s.part("seg-"+sg.Key, "seg", sg))
		}
		ps = append(ps, s.part("note", "note", l), s.rows(l.Table))
	case f != nil && f.Before == 0: // an older page does not change
		if f.ID == "history" {
			ps = append(ps, s.part("alerts-active", "active", f))
		}
		ps = append(ps, s.part("older", "older", f), s.feedRows(f))
	}
	return ps
}

func (s *Server) part(id, tmpl string, data any) part {
	var b strings.Builder
	if err := s.tmpl.ExecuteTemplate(&b, tmpl, data); err != nil {
		log.Printf("live %s: %v", tmpl, err)
	}
	return part{id: id, html: b.String()}
}

func (s *Server) rows(t Table) part {
	p := s.part("rows-"+t.ID, "tbody", t)
	p.rows = []part{}
	for _, r := range t.Rows {
		p.rows = append(p.rows, s.part(r.ID, "row", r))
	}
	return p
}

// feedRows is the tbody of a feed. A new entry is a new row, and a day header is a row too.
func (s *Server) feedRows(f *feedVM) part {
	p := s.part("rows-"+f.ID, "feed-body", f)
	p.rows = []part{}
	for _, r := range f.Rows {
		p.rows = append(p.rows, s.part(r.ID, "feed-row", r))
	}
	return p
}

// diff returns the fragments for the parts that changed since the last call, as two messages:
// the elements, then the tables. htmx parses a message inside one template, and there a
// table tag after any other element is dropped, so rows never share a message with elements.
// Rows are tbody wrappers for the same reason: a changed row is deleted and appended again, a
// new row is appended, a gone row is deleted, and a template carries the order that live.js
// applies. A table that was or becomes empty swaps its whole body.
func (sh *shown) diff(ps []part) []string {
	var els, b strings.Builder
	for _, p := range ps {
		if p.rows == nil {
			if sh.html[p.id] != p.html {
				els.WriteString(p.html)
				sh.html[p.id] = p.html
			}
			continue
		}
		ids := make([]string, len(p.rows))
		for i, r := range p.rows {
			ids[i] = r.id
		}
		old, ok := sh.order[p.id]
		sh.order[p.id] = ids
		if !ok || len(old) == 0 || len(ids) == 0 {
			for _, id := range old {
				delete(sh.html, id)
			}
			for _, r := range p.rows {
				sh.html[r.id] = r.html
			}
			if sh.html[p.id] != p.html {
				b.WriteString(p.html)
				sh.html[p.id] = p.html
			}
			continue
		}
		n := b.Len()
		for _, r := range p.rows {
			if prev, had := sh.html[r.id]; prev != r.html {
				if had {
					b.WriteString(`<tbody hx-swap-oob="delete:#` + r.id + `"></tbody>`)
				}
				b.WriteString(`<tbody hx-swap-oob="beforeend:#` + p.id + `">` + r.html + `</tbody>`)
			}
			sh.html[r.id] = r.html
		}
		for _, id := range old {
			if !slices.Contains(ids, id) {
				b.WriteString(`<tbody hx-swap-oob="delete:#` + id + `"></tbody>`)
				delete(sh.html, id)
			}
		}
		if b.Len() > n || !slices.Equal(old, ids) {
			b.WriteString(`<template id="` + p.id + `-order" data-order="` + strings.Join(ids, " ") + `"></template>`)
		}
	}
	return []string{els.String(), b.String()}
}
