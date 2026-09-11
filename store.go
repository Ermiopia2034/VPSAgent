package main

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"log"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The agent keeps no history, so this process is the only history there is. Graph frames stay
// in memory. Events and alerts also go to the history file, so they survive a restart of this
// server (redesign-plan.md, track B). All buffers are bounded.
const (
	frameCap = 150       // graph frames, 5 min at a 2s cadence: more than the widest graph shows
	histCap  = 20000     // events and alerts, in memory and in the history file
	alertTTL = time.Hour // an alert row leaves one hour after its newest message
	tailScan = 500       // the newest entries that a duplicate or a new entry can hide in
)

// oneShot rules never send a resolve. Their rows leave after alertTTL.
var oneShot = map[string]bool{"container_crash": true, "container_oom": true, "restart_loop": true}

// Entry is one event or one alert of the history, and one line of the history file.
type Entry struct {
	Seq    int64  `json:"-"` // order of arrival since start
	Repeat bool   `json:"-"` // a reminder, or a fire of a key that is already firing: only the alert inspector shows it
	Event  *Event `json:"event,omitempty"`
	Alert  *Alert `json:"alert,omitempty"`
}

func (e Entry) TS() int64 {
	if e.Alert != nil {
		return e.Alert.TS
	}
	return e.Event.TS
}

// AlertRow is the newest message of one alert key.
type AlertRow struct {
	Alert
	First int64 // ts of the first fire of this episode
}

// ConnState is the upstream connection to the agent, design.md section 8.
type ConnState struct {
	Up      bool
	Since   time.Time
	Err     string
	RetryAt time.Time // the next dial while down
	Auth    bool      // 401 or 403: a retry cannot help, so only Retry dials again
}

type Store struct {
	mu      sync.RWMutex
	snap    *Snapshot
	recvAt  time.Time
	frames  [][]byte // graph frames as JSON, oldest first
	seq     int64    // frames put since start
	hist    []Entry  // events and alerts, oldest first, in ts order
	hseq    int64    // entries put since start
	active  map[string]*AlertRow
	file    *os.File // the history file, nil without one
	path    string
	conn    ConnState
	changed chan struct{} // closed at each change, so every live socket wakes
	retry   chan struct{}
}

func NewStore() *Store {
	return &Store{active: map[string]*AlertRow{}, changed: make(chan struct{}), retry: make(chan struct{}, 1)}
}

// notify wakes the live sockets. The caller holds mu.
func (s *Store) notify() {
	close(s.changed)
	s.changed = make(chan struct{})
}

// Changed returns a channel that is closed at the next change.
func (s *Store) Changed() <-chan struct{} {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.changed
}

func (s *Store) PutSnapshot(sn *Snapshot) {
	f := graphFrame(sn)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snap, s.recvAt = sn, time.Now()
	s.frames = append(s.frames, f)
	if len(s.frames) > frameCap {
		s.frames = s.frames[len(s.frames)-frameCap:]
	}
	s.seq++
	s.notify()
}

// graphFrame is one column of every graph: the series of design.md section 3, named as the
// data-series of their canvases.
func graphFrame(sn *Snapshot) []byte {
	r := func(v float64) float64 { return math.Round(v*100) / 100 }
	m := sn.Mem
	v := map[string]any{"cpu": r(sn.CPU.Total), "load": r(sn.Host.Load1),
		"mem":  []float64{r(pct(float64(m.Used), float64(m.Total))), r(pct(float64(m.Cached), float64(m.Total)))},
		"swap": []float64{r(pct(float64(m.SwapUsed), float64(m.SwapTotal)))}}
	var rx, tx float64
	for _, n := range sn.Net {
		rx, tx = rx+n.RxBps, tx+n.TxBps
	}
	v["rx"], v["tx"] = r(rx), r(tx)
	if d := rootDisk(sn); d != nil {
		v["disk"] = []float64{r(d.UsedPct)}
	}
	for i, c := range sn.CPU.PerCore {
		v["core"+strconv.Itoa(i)] = r(c)
	}
	for _, c := range sn.Containers {
		v["c-"+c.ID], v["m-"+c.ID] = r(c.CPUPct), c.MemUsed
	}
	for _, p := range sn.Procs {
		v["p-"+strconv.Itoa(p.PID)] = r(p.CPUPct)
	}
	b, _ := json.Marshal(map[string]any{"ts": sn.TS, "s": v})
	return b
}

// Frames returns the graph frames put after seq, and the seq of the newest. A socket that
// asks with 0 gets the whole history.
func (s *Store) Frames(after int64) ([][]byte, int64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	i := max(0, int(after-(s.seq-int64(len(s.frames)))))
	return s.frames[min(i, len(s.frames)):], s.seq
}

// Open reads the history file, and appends each new entry to it. A line that does not decode,
// such as a line cut by a crash, is skipped.
func (s *Store) Open(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) == nil && (e.Event == nil) != (e.Alert == nil) {
			s.add(e)
		}
	}
	s.file, s.path = f, path
	if len(s.hist) > histCap {
		s.compact()
	}
	return sc.Err()
}

func (s *Store) PutEvent(e Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.put(Entry{Event: &e})
}

// PutAlert accepts an alert from the socket or from the webhook. Both paths carry the same
// message, so the second copy is dropped.
func (s *Store) PutAlert(a Alert) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.hist[max(0, len(s.hist)-tailScan):] {
		if e.Alert != nil && e.Alert.Key == a.Key && e.Alert.TS == a.TS {
			return
		}
	}
	s.put(Entry{Alert: &a})
}

// put adds e, appends it to the history file and wakes the live sockets. The caller holds mu.
func (s *Store) put(e Entry) {
	s.add(e)
	if s.file != nil {
		b, _ := json.Marshal(e)
		if _, err := s.file.Write(append(b, '\n')); err != nil {
			log.Printf("history: %v", err)
		}
	}
	if len(s.hist) > histCap {
		s.compact()
	}
	s.notify()
}

// add puts e in ts order and keeps the alert row of its key. A row goes alertTTL after its newest
// message. A state alert that fires sends a reminder each 30 minutes (ALERT_REPEAT), so a firing
// row that goes silent lost its resolve, for example to a restart of the agent (apidoc.md
// section 8). The caller holds mu.
func (s *Store) add(e Entry) {
	s.hseq++
	e.Seq = s.hseq
	if a := e.Alert; a != nil {
		for k, r := range s.active {
			if a.TS-r.TS >= alertTTL.Milliseconds() {
				delete(s.active, k)
			}
		}
		r := s.active[a.Key]
		e.Repeat = a.Firing && !oneShot[a.Rule] && (r != nil && r.Firing || strings.HasPrefix(a.Msg, "still: "))
		if r == nil || a.Firing && !r.Firing {
			r = &AlertRow{First: a.TS}
			s.active[a.Key] = r
		}
		r.Alert = *a
	}
	i := len(s.hist)
	for i > 0 && s.hist[i-1].TS() > e.TS() {
		i--
	}
	s.hist = slices.Insert(s.hist, i, e)
}

// compact drops the oldest quarter of the history and writes the file again. The caller holds mu.
func (s *Store) compact() {
	s.hist = slices.Clone(s.hist[len(s.hist)-histCap*3/4:])
	if s.file == nil {
		return
	}
	var b bytes.Buffer
	for _, e := range s.hist {
		j, _ := json.Marshal(e)
		b.Write(append(j, '\n'))
	}
	f, err := os.OpenFile(s.path+".tmp", os.O_WRONLY|os.O_CREATE|os.O_TRUNC|os.O_APPEND, 0o600)
	if err == nil {
		if _, err = b.WriteTo(f); err == nil {
			err = os.Rename(s.path+".tmp", s.path)
		}
	}
	if err != nil {
		log.Printf("history: compact: %v", err)
		if f != nil {
			f.Close()
		}
		return
	}
	s.file.Close()
	s.file = f
}

func (s *Store) SetUp() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.conn.Up {
		s.conn = ConnState{Up: true, Since: time.Now()}
		s.notify()
	}
}

func (s *Store) SetDown(err string, retryAt time.Time, auth bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conn = ConnState{Err: err, Since: time.Now(), RetryAt: retryAt, Auth: auth}
	s.notify()
}

// Retry asks runAgent to dial now, also after a 401 or 403 stopped it.
func (s *Store) Retry() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conn.Auth, s.conn.Err = false, ""
	s.notify()
	select {
	case s.retry <- struct{}{}:
	default:
	}
}

func (s *Store) Conn() ConnState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.conn
}

// Snap returns the last snapshot, the local time it arrived and the clock
// offset between this host and the agent host.
func (s *Store) Snap() (*Snapshot, time.Time, time.Duration) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.snap == nil {
		return nil, time.Time{}, 0
	}
	return s.snap, s.recvAt, s.recvAt.Sub(time.UnixMilli(s.snap.TS))
}

// Entries returns up to n entries older than before (a ts, 0 for the newest) that pass keep,
// newest first, and whether an older one passes too. Entries with the ts of the last one come
// along, so a page never splits them.
func (s *Store) Entries(before int64, n int, keep func(Entry) bool) (out []Entry, more bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, e := range slices.Backward(s.hist) {
		switch {
		case before > 0 && e.TS() >= before, !keep(e):
		case len(out) < n || e.TS() == out[len(out)-1].TS():
			out = append(out, e)
		default:
			return out, true
		}
	}
	return out, false
}

// Since returns the entries put after seq, in the order they came, and the newest seq.
func (s *Store) Since(seq int64) ([]Entry, int64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Entry
	for _, e := range s.hist[max(0, len(s.hist)-tailScan):] {
		if e.Seq > seq {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b Entry) int { return cmp.Compare(a.Seq, b.Seq) })
	return out, s.hseq
}

// Alerts returns the alert rows with a message in the last hour: firing rows first, crit before
// warn, then newest first.
func (s *Store) Alerts() []AlertRow {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now().UnixMilli() // on the agent clock, see Snap
	if s.snap != nil {
		now -= s.recvAt.Sub(time.UnixMilli(s.snap.TS)).Milliseconds()
	}
	var out []AlertRow
	for _, r := range s.active {
		if now-r.TS < alertTTL.Milliseconds() {
			out = append(out, *r)
		}
	}
	weight := func(r AlertRow) int {
		if !r.Firing {
			return 0
		}
		return 1 + strings.Count(r.Severity, "crit")
	}
	slices.SortFunc(out, func(a, b AlertRow) int { return cmp.Or(cmp.Compare(weight(b), weight(a)), cmp.Compare(b.TS, a.TS)) })
	return out
}
