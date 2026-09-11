package main

import (
	"context"
	"embed"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

//go:embed templates static apidoc.md
var assets embed.FS

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)
	cfg, err := loadConfig()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	st := NewStore()
	// Without the file the dashboard still runs, and events and alerts stay in memory.
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		log.Printf("history: %v", err)
	} else if err := st.Open(filepath.Join(cfg.DataDir, "history.jsonl")); err != nil {
		log.Printf("history: %v", err)
	}
	srv, err := newServer(cfg, st, assets)
	if err != nil {
		log.Fatalf("templates: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if cfg.Fixture != "" {
		if err := loadFixture(cfg.Fixture, st); err != nil {
			log.Fatalf("fixture: %v", err)
		}
	} else {
		go fetchSnapshot(ctx, cfg, st) // first paint without waiting for the socket
		go runAgent(ctx, cfg, st)
	}

	hs := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.routes(assets),
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go func() {
		<-ctx.Done()
		sh, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = hs.Shutdown(sh)
	}()

	log.Printf("vpsdash on %s, agent %s", cfg.Addr, cfg.AgentURL)
	if err := hs.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
	log.Print("stopped")
}
