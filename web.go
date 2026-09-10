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
	"sort"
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
		Title:        env("DASH_TITLE", "VPS Monitor"),
		AgentURL:     strings.TrimRight(env("AGENT_URL", ""), "/"),
		AgentToken:   env("AGENT_TOKEN", ""),
		Password:     env("DASH_PASSWORD", ""),
		WebhookToken: env("WEBHOOK_TOKEN", ""),
		Version:      env("SOURCE_COMMIT", strconv.FormatInt(time.Now().Unix(), 36)),
	}
	if c.AgentURL == "" || c.AgentToken == "" {
		return nil, errors.New("AGENT_URL and AGENT_TOKEN are required")
	}
	u, err := url.Parse(c.AgentURL)
	if err != nil || u.Host == "" {
		return nil, errors.New("AGENT_URL must be an absolute url, for example https://agent.example.com")
	}
	scheme := "wss"
	if u.Scheme == "http" {
		scheme = "ws"
	}
	c.WSURL = scheme + "://" + u.Host + strings.TrimRight(u.Path, "/") + "/ws"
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

func (s *Server) routes(assets fs.FS) http.Handler {
	static, _ := fs.Sub(assets, "static")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") })
	mux.Handle("GET /static/", http.StripPrefix("/static/", cacheControl(http.FileServer(http.FS(static)))))
	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /login", s.loginPost)
	mux.HandleFunc("POST /logout", s.logout)
	mux.HandleFunc("POST /hooks/{token}/alert", s.webhook)
	mux.HandleFunc("GET /{$}", s.guard(s.index))
	mux.HandleFunc("GET /f/metrics", s.guard(s.metrics))
	mux.HandleFunc("GET /f/containers", s.guard(s.containers))
	mux.HandleFunc("GET /f/procs", s.guard(s.procs))
	mux.HandleFunc("GET /f/alerts", s.guard(s.alerts))
	mux.HandleFunc("GET /f/events", s.guard(s.events))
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
	s.st.PutAlert(a, "webhook")
	log.Printf("webhook: %s %s firing=%v", a.Rule, a.Key, a.Firing)
	w.WriteHeader(http.StatusNoContent)
}

// -- prefs -----------------------------------------------------------------

func prefStr(w http.ResponseWriter, r *http.Request, name, def string) string {
	if r.URL.Query().Has(name) {
		v := sanitize(r.URL.Query().Get(name))
		http.SetCookie(w, &http.Cookie{Name: "p_" + name, Value: url.QueryEscape(v), Path: "/", MaxAge: 86400 * 30, HttpOnly: true, SameSite: http.SameSiteLaxMode})
		return v
	}
	if c, err := r.Cookie("p_" + name); err == nil {
		if v, err := url.QueryUnescape(c.Value); err == nil {
			return sanitize(v)
		}
	}
	return def
}

func prefOne(w http.ResponseWriter, r *http.Request, name, def string, allowed ...string) string {
	v := prefStr(w, r, name, def)
	for _, a := range allowed {
		if v == a {
			return v
		}
	}
	return def
}

func sanitize(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= ' ' && r < 127 && b.Len() < 40 {
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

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

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	s.render(w, "index", map[string]any{"Cfg": s.cfg, "Locked": s.cfg.Password != ""})
}

// -- fragments -------------------------------------------------------------

type diskVM struct {
	Disk
	Level string
}

type metricsVM struct {
	Have       bool
	Conn       ConnState
	Stale      bool
	Age        string
	Frame      string
	Interval   string
	Host       Host
	CPU        CPU
	Mem        Mem
	AvailPct   float64
	SwapPct    float64
	MemLevel   string
	LoadPct    float64
	LoadMax    float64
	LoadLevel  string
	Disks      []diskVM
	Nets       []Net
	RxBps      float64
	TxBps      float64
	Range      string
	Ranges     []string
	CPUHist    []float64
	MemHist    []float64
	LoadHist   []float64
	RxHist     []float64
	TxHist     []float64
	NetMax     float64
	Firing     int
	Crit       int
	Containers int
	Running    int
}

func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	rng := prefOne(w, r, "range", "5m", "5m", "15m", "30m")
	d, _ := time.ParseDuration(rng)
	snap, recvAt, _ := s.st.Snap()
	hist, iv := s.st.Hist(d)
	firing, _, _ := s.st.Alerts()
	vm := metricsVM{Conn: s.st.Conn(), Range: rng, Ranges: []string{"5m", "15m", "30m"}, Interval: iv.Round(100 * time.Millisecond).String()}
	for _, a := range firing {
		vm.Firing++
		if a.Severity == "crit" {
			vm.Crit++
		}
	}
	if snap == nil {
		s.render(w, "metrics", vm)
		return
	}
	stale := 3 * iv
	if stale < 10*time.Second {
		stale = 10 * time.Second
	}
	vm.Have = true
	vm.Stale = time.Since(recvAt) > stale
	vm.Age = fmtAgo(time.Since(recvAt))
	vm.Frame = time.UnixMilli(snap.TS).UTC().Format("15:04:05 MST")
	vm.Host, vm.CPU, vm.Mem = snap.Host, snap.CPU, snap.Mem
	// Memory pressure follows available, not used_pct: cache is reclaimable.
	vm.AvailPct = pct(float64(snap.Mem.Available), float64(snap.Mem.Total))
	vm.MemLevel = level(100-vm.AvailPct, 80, 90)
	vm.SwapPct = pct(float64(snap.Mem.SwapUsed), float64(snap.Mem.SwapTotal))
	vm.LoadMax = float64(snap.Host.Cores) * 1.5
	vm.LoadPct = pct(snap.Host.Load1, vm.LoadMax)
	vm.LoadLevel = level(vm.LoadPct, 75, 100)
	for _, d := range snap.Disks {
		vm.Disks = append(vm.Disks, diskVM{d, level(d.UsedPct, 75, 90)})
	}
	vm.Nets = snap.Net
	for _, n := range snap.Net {
		vm.RxBps += n.RxBps
		vm.TxBps += n.TxBps
	}
	vm.Containers = len(snap.Containers)
	for _, c := range snap.Containers {
		if c.State == "running" {
			vm.Running++
		}
	}
	vm.CPUHist = series(hist, func(p Point) float64 { return p.CPU })
	vm.MemHist = series(hist, func(p Point) float64 { return p.MemPct })
	vm.LoadHist = series(hist, func(p Point) float64 { return p.Load1 })
	vm.RxHist = series(hist, func(p Point) float64 { return p.RxBps })
	vm.TxHist = series(hist, func(p Point) float64 { return p.TxBps })
	for _, v := range append(append([]float64{}, vm.RxHist...), vm.TxHist...) {
		if v > vm.NetMax {
			vm.NetMax = v
		}
	}
	s.render(w, "metrics", vm)
}

// series flattens history into at most 120 buckets, which keeps the fragment
// small whatever the selected range.
func series(pts []Point, f func(Point) float64) []float64 {
	const maxPts = 120
	n := len(pts)
	if n == 0 {
		return nil
	}
	if n <= maxPts {
		out := make([]float64, n)
		for i, p := range pts {
			out[i] = f(p)
		}
		return out
	}
	out := make([]float64, maxPts)
	for i := range out {
		lo, hi := i*n/maxPts, (i+1)*n/maxPts
		var sum float64
		for _, p := range pts[lo:hi] {
			sum += f(p)
		}
		out[i] = sum / float64(hi-lo)
	}
	return out
}

type containerVM struct {
	Container
	Short     string
	MemPct    float64
	ShowLimit bool
	Bad       bool
}

type containersVM struct {
	Rows       []containerVM
	Total      int
	Running    int
	Stopped    int
	Unhealthy  int
	Shown      int
	Filter     string
	Q          string
	NoSnapshot bool
	NoDocker   bool
}

func (s *Server) containers(w http.ResponseWriter, r *http.Request) {
	f := prefOne(w, r, "cf", "all", "all", "running", "stopped", "problem")
	q := strings.ToLower(prefStr(w, r, "cq", ""))
	snap, _, _ := s.st.Snap()
	vm := containersVM{Filter: f, Q: q}
	if snap == nil {
		vm.NoSnapshot = true
		s.render(w, "containers", vm)
		return
	}
	vm.Total = len(snap.Containers)
	vm.NoDocker = vm.Total == 0
	for _, c := range snap.Containers {
		bad := c.Health == "unhealthy" || (c.State != "running" && !strings.Contains(c.Status, "(0)"))
		switch c.State {
		case "running":
			vm.Running++
		default:
			vm.Stopped++
		}
		if c.Health == "unhealthy" {
			vm.Unhealthy++
		}
		if q != "" && !strings.Contains(strings.ToLower(c.Name+" "+c.Image+" "+c.State), q) {
			continue
		}
		switch f {
		case "running":
			if c.State != "running" {
				continue
			}
		case "stopped":
			if c.State == "running" {
				continue
			}
		case "problem":
			if !bad {
				continue
			}
		}
		show := c.MemLimit > 0 && c.MemLimit < snap.Mem.Total
		mp := 0.0
		if show {
			mp = pct(float64(c.MemUsed), float64(c.MemLimit))
		}
		vm.Rows = append(vm.Rows, containerVM{c, trimName(c.Name), mp, show, bad})
	}
	sort.SliceStable(vm.Rows, func(i, j int) bool {
		a, b := vm.Rows[i], vm.Rows[j]
		if (a.State == "running") != (b.State == "running") {
			return a.State == "running"
		}
		return a.CPUPct > b.CPUPct
	})
	vm.Shown = len(vm.Rows)
	s.render(w, "containers", vm)
}

type procsVM struct {
	Rows  []Proc
	Sort  string
	Dir   string
	Q     string
	Cores int
	Shown int
	Total int
	Empty bool
}

var procKeys = map[string]func(a, b Proc) bool{
	"cpu":     func(a, b Proc) bool { return a.CPUPct < b.CPUPct },
	"rss":     func(a, b Proc) bool { return a.RSS < b.RSS },
	"threads": func(a, b Proc) bool { return a.Threads < b.Threads },
	"pid":     func(a, b Proc) bool { return a.PID < b.PID },
	"name":    func(a, b Proc) bool { return a.Name > b.Name },
	"user":    func(a, b Proc) bool { return a.User > b.User },
}

func (s *Server) procs(w http.ResponseWriter, r *http.Request) {
	// RSS is the default because it moves far less than CPU, so rows stay put.
	cur := prefStr(w, r, "ps", "rss:desc")
	key, dir, _ := strings.Cut(cur, ":")
	if _, ok := procKeys[key]; !ok {
		key, dir = "rss", "desc"
	}
	if v := r.URL.Query().Get("sort"); v != "" {
		if _, ok := procKeys[v]; ok {
			if v == key {
				if dir == "desc" {
					dir = "asc"
				} else {
					dir = "desc"
				}
			} else {
				key, dir = v, "desc"
			}
		}
		http.SetCookie(w, &http.Cookie{Name: "p_ps", Value: url.QueryEscape(key + ":" + dir), Path: "/", MaxAge: 86400 * 30, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	}
	q := strings.ToLower(prefStr(w, r, "pq", ""))
	snap, _, _ := s.st.Snap()
	vm := procsVM{Sort: key, Dir: dir, Q: q}
	if snap == nil {
		vm.Empty = true
		s.render(w, "procs", vm)
		return
	}
	vm.Cores, vm.Total = snap.Host.Cores, len(snap.Procs)
	for _, p := range snap.Procs {
		if q != "" && !strings.Contains(strings.ToLower(p.Name+" "+p.Cmd+" "+p.User+" "+strconv.Itoa(p.PID)), q) {
			continue
		}
		vm.Rows = append(vm.Rows, p)
	}
	less := procKeys[key]
	sort.SliceStable(vm.Rows, func(i, j int) bool {
		if dir == "desc" {
			return less(vm.Rows[j], vm.Rows[i])
		}
		return less(vm.Rows[i], vm.Rows[j])
	})
	vm.Shown = len(vm.Rows)
	s.render(w, "procs", vm)
}

type alertVM struct {
	AlertRow
	Ago  string
	Time string
	Val  string
}

type alertsVM struct {
	Firing   []alertVM
	Resolved []alertVM
	Feed     []alertVM
	Count    int
	Crit     int
	Webhook  bool
}

func (s *Server) alerts(w http.ResponseWriter, r *http.Request) {
	_, _, off := s.st.Snap()
	firing, resolved, feed := s.st.Alerts()
	vm := alertsVM{Webhook: s.cfg.WebhookToken != ""}
	conv := func(a AlertRow) alertVM {
		v := alertVM{AlertRow: a, Ago: agoOf(a.TS, off), Time: tsOf(a.TS)}
		if a.Value != nil {
			v.Val = strconv.FormatFloat(*a.Value, 'f', 1, 64)
		}
		return v
	}
	for _, a := range firing {
		vm.Firing = append(vm.Firing, conv(a))
		vm.Count++
		if a.Severity == "crit" {
			vm.Crit++
		}
	}
	for _, a := range resolved {
		vm.Resolved = append(vm.Resolved, conv(a))
	}
	for _, a := range feed {
		vm.Feed = append(vm.Feed, conv(AlertRow{Alert: a}))
	}
	s.render(w, "alerts", vm)
}

type eventVM struct {
	Event
	Ago   string
	Time  string
	Name  string
	Class string
	Note  string
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	_, _, off := s.st.Snap()
	evs := s.st.Events(60)
	out := make([]eventVM, 0, len(evs))
	for _, e := range evs {
		v := eventVM{Event: e, Ago: agoOf(e.TS, off), Time: tsOf(e.TS), Name: trimName(e.Container), Class: "info"}
		code := e.Attrs["exitCode"]
		switch e.Kind {
		case "container.start":
			v.Class = "ok"
		case "container.die":
			// Exit code 0 is a clean stop. 143 is 128+15, which is SIGTERM:
			// the container obeyed a stop request, so it is not a crash.
			switch code {
			case "", "0":
				v.Note = "clean stop"
			case "143":
				v.Class, v.Note = "warn", "stopped, SIGTERM"
			default:
				v.Class, v.Note = "crit", "exit "+code
			}
		case "container.kill":
			v.Class, v.Note = "warn", "signal "+e.Attrs["signal"]
		case "container.oom":
			v.Class, v.Note = "crit", "out of memory"
		case "container.restart":
			v.Class = "warn"
		case "container.health":
			v.Note = e.Attrs["health"]
			if v.Note == "unhealthy" {
				v.Class = "crit"
			} else if v.Note == "healthy" {
				v.Class = "ok"
			}
		}
		out = append(out, v)
	}
	s.render(w, "events", map[string]any{"Rows": out})
}

// agoOf uses the offset between the agent clock and this clock, so a clock
// difference between the two hosts does not show up as a wrong age.
func agoOf(ts int64, off time.Duration) string {
	return fmtAgo(time.Since(time.UnixMilli(ts).Add(off)))
}

func tsOf(ts int64) string { return time.UnixMilli(ts).UTC().Format("2006-01-02 15:04:05 MST") }
