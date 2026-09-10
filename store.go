package main

import (
	"sort"
	"sync"
	"time"
)

// The agent keeps no history, so this process is the only history there is.
// All buffers are bounded; nothing is written to disk.
const (
	histCap    = 900 // ~30 min at a 2s cadence
	eventCap   = 200
	feedCap    = 100
	resolveTTL = 30 * time.Minute
)

// oneShot rules never send a resolve. They are feed entries, not state rows.
var oneShot = map[string]bool{"container_crash": true, "container_oom": true, "restart_loop": true}

type Point struct {
	TS     int64
	CPU    float64
	MemPct float64
	Load1  float64
	RxBps  float64
	TxBps  float64
}

type AlertRow struct {
	Alert
	First time.Time
	Last  time.Time
	Src   string // ws or webhook
}

type ConnState struct {
	Up     bool
	Source string // ws or rest
	Since  time.Time
	Err    string
}

type Store struct {
	mu     sync.RWMutex
	snap   *Snapshot
	recvAt time.Time
	hist   []Point
	events []Event // newest first
	feed   []Alert // one-shot alerts, newest first
	active map[string]*AlertRow
	conn   ConnState
}

func NewStore() *Store { return &Store{active: map[string]*AlertRow{}} }

func (s *Store) PutSnapshot(sn *Snapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snap = sn
	s.recvAt = time.Now()
	var rx, tx float64
	for _, n := range sn.Net {
		rx += n.RxBps
		tx += n.TxBps
	}
	s.hist = append(s.hist, Point{sn.TS, sn.CPU.Total, sn.Mem.UsedPct, sn.Host.Load1, rx, tx})
	if len(s.hist) > histCap {
		s.hist = append(s.hist[:0], s.hist[len(s.hist)-histCap:]...)
	}
}

func (s *Store) PutEvent(e Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append([]Event{e}, s.events...)
	if len(s.events) > eventCap {
		s.events = s.events[:eventCap]
	}
}

// PutAlert accepts frames from the socket and from the webhook. Both paths
// carry the same payload, so duplicates are merged on key.
func (s *Store) PutAlert(a Alert, src string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if oneShot[a.Rule] {
		for i, f := range s.feed {
			if i > 20 {
				break
			}
			if f.Key == a.Key && f.TS == a.TS {
				return
			}
		}
		s.feed = append([]Alert{a}, s.feed...)
		if len(s.feed) > feedCap {
			s.feed = s.feed[:feedCap]
		}
		return
	}
	now := time.Now()
	r, ok := s.active[a.Key]
	if !ok {
		r = &AlertRow{First: now}
		s.active[a.Key] = r
	}
	r.Alert, r.Last, r.Src = a, now, src
	for k, v := range s.active {
		if !v.Firing && now.Sub(v.Last) > resolveTTL {
			delete(s.active, k)
		}
	}
}

func (s *Store) SetUp(source string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.conn.Up || s.conn.Source != source {
		s.conn = ConnState{Up: true, Source: source, Since: time.Now()}
	}
}

func (s *Store) SetDown(err string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conn = ConnState{Up: false, Err: err, Since: time.Now()}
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

// Hist returns the last d of history plus the measured frame interval.
// The interval is measured, never assumed: the agent cadence is a server setting.
func (s *Store) Hist(d time.Duration) ([]Point, time.Duration) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	iv := 2 * time.Second
	n := len(s.hist)
	if n >= 2 {
		if gap := (s.hist[n-1].TS - s.hist[0].TS) / int64(n-1); gap > 0 {
			iv = time.Duration(gap) * time.Millisecond
		}
	}
	if n == 0 {
		return nil, iv
	}
	cut := s.hist[n-1].TS - d.Milliseconds()
	i := sort.Search(n, func(j int) bool { return s.hist[j].TS >= cut })
	out := make([]Point, n-i)
	copy(out, s.hist[i:])
	return out, iv
}

func (s *Store) Events(n int) []Event {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if n > len(s.events) {
		n = len(s.events)
	}
	out := make([]Event, n)
	copy(out, s.events[:n])
	return out
}

// Alerts returns firing rows (worst first), rows that cleared recently, and
// the one-shot feed.
func (s *Store) Alerts() (firing, resolved []AlertRow, feed []Alert) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, r := range s.active {
		if r.Firing {
			firing = append(firing, *r)
		} else {
			resolved = append(resolved, *r)
		}
	}
	sort.Slice(firing, func(i, j int) bool {
		if (firing[i].Severity == "crit") != (firing[j].Severity == "crit") {
			return firing[i].Severity == "crit"
		}
		return firing[i].TS > firing[j].TS
	})
	sort.Slice(resolved, func(i, j int) bool { return resolved[i].TS > resolved[j].TS })
	feed = make([]Alert, len(s.feed))
	copy(feed, s.feed)
	return
}
