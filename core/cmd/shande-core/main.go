package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/shande/shande-switch/core/internal/config"
	"github.com/shande/shande-switch/core/internal/server"
	"github.com/shande/shande-switch/core/internal/storage"
)

func main() {
	var (
		flagHost    = flag.String("host", "", "Bind host (default from config or 127.0.0.1)")
		flagPort    = flag.Int("port", 0, "Bind port (default from config or 18765)")
		flagDataDir = flag.String("data-dir", "", "Data directory (default ~/.shande-switch)")
	)
	flag.Parse()

	cfgMgr, err := config.NewManager(*flagDataDir)
	if err != nil {
		log.Fatalf("init config failed: %v", err)
	}
	cfg := cfgMgr.Get()
	host := cfg.Host
	port := cfg.Port
	if *flagHost != "" {
		host = *flagHost
	}
	if *flagPort > 0 {
		port = *flagPort
	}

	addr := fmt.Sprintf("%s:%d", host, port)

	// Single-instance check: if another shande-core is already healthy on this port, exit cleanly
	if isHealthy(addr) {
		log.Printf("shande-core already running on http://%s", addr)
		return
	}

	store, err := storage.Open(cfgMgr.DataDir())
	if err != nil {
		log.Fatalf("open sqlite failed: %v", err)
	}
	defer store.Close()

	srv := server.New(cfgMgr, store)
	srv.SetListenAddr(host, port)
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 30 * time.Second,
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("listen %s failed: %v", addr, err)
	}

	daemonFile := filepath.Join(cfgMgr.DataDir(), "daemon.json")
	myPID := os.Getpid()
	writeDaemonInfo(daemonFile, host, port)
	defer func() {
		if raw, err := os.ReadFile(daemonFile); err == nil {
			var di config.DaemonInfo
			if json.Unmarshal(raw, &di) == nil && di.PID == myPID {
				_ = os.Remove(daemonFile)
			}
		}
	}()

	// Background payload retention janitor + local Codex/Claude session watcher
	janitorCtx, janitorCancel := context.WithCancel(context.Background())
	defer janitorCancel()
	srv.StartBackground(janitorCtx)
	go func() {
		// Run an initial retention check shortly after startup so oversized DBs are pruned promptly
		select {
		case <-janitorCtx.Done():
			return
		case <-time.After(15 * time.Second):
			c := cfgMgr.Get()
			_, _ = store.PruneOldPayloads(c.RetentionDays, c.MaxPayloadMB)
		}
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-janitorCtx.Done():
				return
			case <-ticker.C:
				c := cfgMgr.Get()
				_, _ = store.PruneOldPayloads(c.RetentionDays, c.MaxPayloadMB)
			}
		}
	}()

	stopCh := make(chan struct{}, 1)
	srv.SetShutdownHook(func() {
		select {
		case stopCh <- struct{}{}:
		default:
		}
	})

	go func() {
		log.Printf("Shande Switch Core v%s listening on http://%s (data: %s)", server.CoreVersion, addr, cfgMgr.DataDir())
		if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Fatalf("http server error: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	select {
	case <-sigCh:
	case <-stopCh:
	}

	log.Println("Shutting down shande-core...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
}

func isHealthy(addr string) bool {
	client := &http.Client{Timeout: 800 * time.Millisecond}
	resp, err := client.Get("http://" + addr + "/healthz")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var payload struct {
		Service string `json:"service"`
	}
	if json.NewDecoder(resp.Body).Decode(&payload) != nil {
		return false
	}
	return payload.Service == "shande-core"
}

func writeDaemonInfo(path, host string, port int) {
	info := config.DaemonInfo{
		PID:       os.Getpid(),
		Host:      host,
		Port:      port,
		AuthToken: uuid.NewString(),
		Version:   server.CoreVersion,
		StartedAt: time.Now().UTC().Format(time.RFC3339),
	}
	b, _ := json.MarshalIndent(info, "", "  ")
	_ = os.WriteFile(path, b, 0o600)
}
