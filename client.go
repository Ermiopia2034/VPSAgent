package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net/http"
	"os"
	"time"

	"github.com/coder/websocket"
)

const (
	readIdleTimeout = 90 * time.Second // agent pings every 30s
	maxFrame        = 8 << 20
)

type dialErr struct {
	status int
	err    error
}

func (e *dialErr) Error() string { return fmt.Sprintf("handshake %d: %v", e.status, e.err) }

// runAgent keeps one upstream connection for the whole dashboard, whatever the
// number of viewers. It reconnects with jittered backoff, and falls back to the
// REST snapshot while the socket is down.
func runAgent(ctx context.Context, cfg *Config, st *Store) {
	attempt := 0
	for ctx.Err() == nil {
		opened, err := stream(ctx, cfg, st)
		if ctx.Err() != nil {
			return
		}
		if opened {
			attempt = 0
		}
		st.SetDown(errText(err))
		if d, ok := err.(*dialErr); ok && (d.status == 401 || d.status == 403) {
			// A wrong token or a rejected origin never heals by retrying.
			log.Printf("agent: %v - stopped, fix AGENT_TOKEN or ask ops for the origin allowlist", err)
			return
		}
		wait := backoff(attempt)
		attempt++
		log.Printf("agent: %v, retry in %s", errText(err), wait.Round(time.Second))
		fetchSnapshot(ctx, cfg, st)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func stream(ctx context.Context, cfg *Config, st *Store) (bool, error) {
	dctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	h := http.Header{}
	h.Set("Authorization", "Bearer "+cfg.AgentToken)
	c, resp, err := websocket.Dial(dctx, cfg.WSURL, &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		if resp != nil {
			return false, &dialErr{resp.StatusCode, err}
		}
		return false, err
	}
	defer c.CloseNow()
	c.SetReadLimit(maxFrame)
	st.SetUp("ws")
	log.Printf("agent: connected to %s", cfg.WSURL)
	for {
		rctx, rcancel := context.WithTimeout(ctx, readIdleTimeout)
		_, data, err := c.Read(rctx)
		rcancel()
		if err != nil {
			return true, err
		}
		// The source follows the data, not the dial: a late REST fallback
		// must not leave the label on "rest" while the socket is healthy.
		st.SetUp("ws")
		handleFrame(data, st, "ws")
	}
}

// fetchSnapshot is the fallback path for the first paint and for a blocked
// socket. 503 means the agent has no snapshot yet, which is not an error.
func fetchSnapshot(ctx context.Context, cfg *Config, st *Store) {
	rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, cfg.AgentURL+"/snapshot", nil)
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+cfg.AgentToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxFrame))
	if err == nil && handleFrame(b, st, "rest") {
		st.SetUp("rest")
	}
}

// loadFixture fills the store from a saved GET /snapshot response, so the views can be built
// without the agent (redesign-plan.md, fixture before socket).
func loadFixture(path string, st *Store) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var s Snapshot
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	st.PutSnapshot(&s)
	st.SetUp("rest")
	return nil
}

func handleFrame(b []byte, st *Store, src string) bool {
	var probe struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(b, &probe) != nil {
		return false
	}
	switch probe.Type {
	case "snapshot":
		var s Snapshot
		if json.Unmarshal(b, &s) == nil {
			st.PutSnapshot(&s)
			return true
		}
	case "event":
		var e Event
		if json.Unmarshal(b, &e) == nil {
			st.PutEvent(e)
			return true
		}
	case "alert":
		var a Alert
		if json.Unmarshal(b, &a) == nil {
			st.PutAlert(a, src)
			return true
		}
	}
	return false
}

func backoff(attempt int) time.Duration {
	if attempt > 5 {
		attempt = 5
	}
	base := time.Second << attempt
	if base > 30*time.Second {
		base = 30 * time.Second
	}
	return time.Duration(float64(base) * (0.5 + rand.Float64()/2))
}

func errText(err error) string {
	if err == nil {
		return "closed"
	}
	return err.Error()
}
