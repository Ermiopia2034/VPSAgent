package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	sessionCookie = "vpsdash"
	sessionTTL    = 12 * time.Hour
	maxLoginFails = 10
	lockoutFor    = 5 * time.Minute
)

type Config struct {
	Addr         string
	Title        string
	AgentURL     string
	WSURL        string
	AgentToken   string
	Password     string
	WebhookToken string
	Fixture      string // a saved GET /snapshot response that replaces the agent
	DataDir      string // holds history.jsonl, the events and alerts
	Secret       []byte
	Version      string
}

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func loadConfig() (*Config, error) {
	c := &Config{
		Addr:         ":" + env("PORT", "8080"),
		Title:        env("DASH_TITLE", "Gafat"),
		AgentURL:     strings.TrimRight(env("AGENT_URL", ""), "/"),
		AgentToken:   env("AGENT_TOKEN", ""),
		Password:     env("DASH_PASSWORD", ""),
		WebhookToken: env("WEBHOOK_TOKEN", ""),
		Fixture:      env("FIXTURE", ""),
		DataDir:      env("DATA_DIR", "data"),
		Version:      env("SOURCE_COMMIT", strconv.FormatInt(time.Now().Unix(), 36)),
	}
	switch u, err := url.Parse(c.AgentURL); {
	case c.Fixture != "":
		log.Printf("config: FIXTURE is set, the views show %s and the agent is not used", c.Fixture)
	case c.AgentURL == "" || c.AgentToken == "":
		return nil, errors.New("AGENT_URL and AGENT_TOKEN are required, or FIXTURE")
	case err != nil || u.Host == "":
		return nil, errors.New("AGENT_URL must be an absolute url, for example https://agent.example.com")
	default:
		scheme := "wss"
		if u.Scheme == "http" {
			scheme = "ws"
		}
		c.WSURL = scheme + "://" + u.Host + strings.TrimRight(u.Path, "/") + "/ws"
	}
	if s := env("SESSION_SECRET", ""); s != "" {
		c.Secret = []byte(s)
	} else {
		c.Secret = make([]byte, 32)
		if _, err := rand.Read(c.Secret); err != nil {
			return nil, err
		}
		log.Print("config: SESSION_SECRET is not set, sessions end at each restart")
	}
	if c.Password == "" {
		log.Print("config: DASH_PASSWORD is empty, the dashboard is OPEN to anyone who can reach it")
	}
	return c, nil
}

type Server struct {
	cfg   *Config
	st    *Store
	tmpl  *template.Template
	mu    sync.Mutex
	fails map[string]*attempt
}

type attempt struct {
	n     int
	until time.Time
}

func newServer(cfg *Config, st *Store, assets fs.FS) (*Server, error) {
	t, err := template.New("").Funcs(funcs).ParseFS(assets, "templates/*.html")
	if err != nil {
		return nil, err
	}
	return &Server{cfg: cfg, st: st, tmpl: t, fails: map[string]*attempt{}}, nil
}

// view is one page, design.md section 5. Every view is a real path, because the URL is
// the state (design.md section 14). Alerts is last: the sidebar shows it as the alerts row.
type view struct{ Key, Title, Path string }

var views = []view{
	{"overview", "Overview", "/"},
	{"containers", "Containers", "/containers"},
	{"processes", "Processes", "/processes"},
	{"activity", "Activity", "/activity"},
	{"alerts", "Alerts", "/alerts"},
}

func (s *Server) routes(assets fs.FS) http.Handler {
	static, _ := fs.Sub(assets, "static")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") })
	mux.Handle("GET /static/", http.StripPrefix("/static/", cacheControl(http.FileServer(http.FS(static)))))
	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /login", s.loginPost)
	mux.HandleFunc("POST /logout", s.logout)
	mux.HandleFunc("POST /hooks/{token}/alert", s.webhook)
	mux.HandleFunc("GET /ws", s.live) // it checks the session itself, see live.go
	mux.HandleFunc("POST /reconnect", s.guard(s.reconnect))
	mux.HandleFunc("GET /palette", s.guard(s.palette))
	mux.HandleFunc("GET /snapshot", s.guard(s.snapshot))
	mux.HandleFunc("GET /docs/api", s.guard(func(w http.ResponseWriter, r *http.Request) {
		b, _ := fs.ReadFile(assets, "apidoc.md") // the "open API docs" command
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write(b)
	}))
	mux.HandleFunc("GET /dev/graphs", s.guard(func(w http.ResponseWriter, r *http.Request) {
		s.render(w, "dev", map[string]any{"Cfg": s.cfg}) // the dot graph dev page, redesign-plan.md M2
	}))
	for _, v := range views {
		pattern := "GET " + v.Path
		if v.Path == "/" {
			pattern += "{$}"
		}
		mux.HandleFunc(pattern, s.guard(s.page(v)))
	}
	return mux
}

func cacheControl(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=86400")
		h.ServeHTTP(w, r)
	})
}

// -- session ---------------------------------------------------------------

func (s *Server) sign(msg string) string {
	m := hmac.New(sha256.New, s.cfg.Secret)
	m.Write([]byte(msg))
	return hex.EncodeToString(m.Sum(nil))
}

func (s *Server) authed(r *http.Request) bool {
	if s.cfg.Password == "" {
		return true
	}
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return false
	}
	msg, sig, ok := strings.Cut(c.Value, ".")
	if !ok || !hmac.Equal([]byte(sig), []byte(s.sign(msg))) {
		return false
	}
	exp, err := strconv.ParseInt(msg, 10, 64)
	return err == nil && time.Now().Unix() < exp
}

func (s *Server) guard(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.authed(r) {
			if r.Header.Get("HX-Request") == "true" {
				w.Header().Set("HX-Redirect", "/login")
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		h(w, r)
	}
}

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	if s.authed(r) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.render(w, "login", map[string]any{"Cfg": s.cfg, "Err": r.URL.Query().Get("e")})
}

func (s *Server) loginPost(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if s.locked(ip) {
		http.Redirect(w, r, "/login?e=Too+many+tries.+Wait+5+minutes.", http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	if !hmac.Equal([]byte(r.PostFormValue("password")), []byte(s.cfg.Password)) || s.cfg.Password == "" {
		s.failed(ip)
		log.Printf("login: wrong password from %s", ip)
		http.Redirect(w, r, "/login?e=Wrong+password", http.StatusSeeOther)
		return
	}
	s.clear(ip)
	exp := strconv.FormatInt(time.Now().Add(sessionTTL).Unix(), 10)
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: exp + "." + s.sign(exp), Path: "/",
		HttpOnly: true, Secure: isTLS(r), SameSite: http.SameSiteLaxMode, MaxAge: int(sessionTTL.Seconds()),
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *Server) locked(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.fails[ip]
	return a != nil && a.n >= maxLoginFails && time.Now().Before(a.until)
}

func (s *Server) failed(ip string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, v := range s.fails {
		if now.After(v.until) {
			delete(s.fails, k)
		}
	}
	a := s.fails[ip]
	if a == nil {
		a = &attempt{}
		s.fails[ip] = a
	}
	a.n++
	a.until = now.Add(lockoutFor)
}

func (s *Server) clear(ip string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.fails, ip)
}

func clientIP(r *http.Request) string {
	if f := r.Header.Get("X-Forwarded-For"); f != "" {
		return strings.TrimSpace(strings.Split(f, ",")[0])
	}
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

func isTLS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// -- webhook ---------------------------------------------------------------

// The socket drops frames for slow clients, so the webhook is the reliable
// alert path. The agent posts the same payload here.
func (s *Server) webhook(w http.ResponseWriter, r *http.Request) {
	if s.cfg.WebhookToken == "" || !hmac.Equal([]byte(r.PathValue("token")), []byte(s.cfg.WebhookToken)) {
		http.NotFound(w, r)
		return
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	// This path carries alerts only, so a payload without a "type" field is
	// still an alert. Decoding it directly removes that dependency.
	var a Alert
	if json.Unmarshal(b, &a) != nil || a.Rule == "" {
		log.Printf("webhook: payload is not an alert (%d bytes)", len(b))
		http.Error(w, "not an alert", http.StatusBadRequest)
		return
	}
	s.st.PutAlert(a)
	log.Printf("webhook: %s %s firing=%v", a.Rule, a.Key, a.Firing)
	w.WriteHeader(http.StatusNoContent)
}

// -- pages -----------------------------------------------------------------

func (s *Server) render(w http.ResponseWriter, name string, data any) {
	var buf bytes.Buffer
	if err := s.tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		log.Printf("render %s: %v", name, err)
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	buf.WriteTo(w)
}

type pageVM struct {
	Cfg      *Config
	View     view
	Views    []view
	Locked   bool
	Mac      bool
	Now      time.Time
	URL      string // what main shows, for the live socket
	Live     bool
	Auth     bool   // the agent refused the token: main says so, design.md section 8
	Wait     string // no snapshot yet: main says why and polls
	Err      string
	Host     Host
	Alerts   int
	Crit     bool
	List     *listVM // Containers and Processes
	Feed     *feedVM // Activity and Alerts
	Overview *overviewVM
	Insp     *inspVM // the sel query value, design.md section 6
}

// Wall is the server wall clock in milliseconds. The header clock ticks from it, so it
// shows the server timezone whatever the timezone of the browser.
func (p pageVM) Wall() int64 {
	_, off := p.Now.Zone()
	return p.Now.UnixMilli() + int64(off)*1000
}

// page renders the whole shell for one view. htmx keeps only main and the nav from it.
// A sort in the URL is saved in a cookie, and a URL without one uses the cookie, so the
// choice survives a reload.
func (s *Server) page(v view) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		qs := r.URL.Query()
		if c, err := r.Cookie("sort-" + v.Key); !qs.Has("sort") && err == nil {
			qs.Set("sort", c.Value)
		}
		vm := s.pageData(v, qs)
		if l := vm.List; l != nil && r.URL.Query().Has("sort") {
			http.SetCookie(w, &http.Cookie{Name: "sort-" + v.Key, Value: l.By(), Path: "/", MaxAge: 365 * 86400,
				HttpOnly: true, SameSite: http.SameSiteLaxMode})
		}
		vm.Cfg, vm.Views, vm.Locked, vm.Mac, vm.Now = s.cfg, views, s.cfg.Password != "", strings.Contains(r.UserAgent(), "Mac"), time.Now()
		s.render(w, "layout", vm)
	}
}

// pageData is what one view shows, from the store. The page and the live socket share it.
func (s *Server) pageData(v view, qs url.Values) pageVM {
	snap, _, off := s.st.Snap()
	conn := s.st.Conn()
	rows := s.st.Alerts()
	vm := pageVM{View: v, URL: v.Path, Live: conn.Up, Auth: conn.Auth}
	for _, a := range rows {
		if a.Firing {
			vm.Alerts++
			vm.Crit = vm.Crit || a.Severity == "crit"
		}
	}
	if snap != nil {
		vm.Host = snap.Host
	}
	switch {
	case conn.Auth: // main shows the message and Retry, and does not poll
	case v.Key == "activity": // the history needs no snapshot
		vm.Feed = s.activity(qs, snap, off)
	case v.Key == "alerts":
		vm.Feed = s.alertsView(qs, snap, off, rows)
	case snap == nil && conn.Up:
		vm.Wait = "Agent is starting."
	case snap == nil:
		vm.Wait, vm.Err = "Connecting to the agent.", conn.Err
	case v.Key == "overview":
		vm.Overview = overview(snap, rows, off)
	case v.Key == "containers" || v.Key == "processes":
		vm.List = list(v, snap, qs)
	}
	q := url.Values{}
	switch {
	case vm.List != nil:
		q = vm.List.Query()
	case vm.Feed != nil:
		q = vm.Feed.Query()
	}
	if vm.Insp = s.inspector(snap, qs.Get("sel"), off); vm.Insp != nil {
		q.Set("sel", vm.Insp.Sel)
	}
	if len(q) > 0 {
		vm.URL += "?" + q.Encode()
	}
	return vm
}

// reconnect is the Retry control of design.md section 8. It dials the agent once more and
// renders the view again. If the agent refuses again, live.js brings the message back.
func (s *Server) reconnect(w http.ResponseWriter, r *http.Request) {
	s.st.Retry()
	to := "/"
	if u, err := url.Parse(r.Header.Get("HX-Current-URL")); err == nil && slices.ContainsFunc(views, func(v view) bool { return v.Path == u.Path }) {
		to = u.Path + "?" + u.RawQuery // a known view only, never another host
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}
