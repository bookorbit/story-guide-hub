// Command guidehub runs the BookOrbit story guide hub: `serve` for the website, `admin` for moderators
// and `healthcheck` for Docker.
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/bookorbit/story-guide-hub/internal/admin"
	"github.com/bookorbit/story-guide-hub/internal/blobs"
	"github.com/bookorbit/story-guide-hub/internal/config"
	"github.com/bookorbit/story-guide-hub/internal/hub"
	"github.com/bookorbit/story-guide-hub/internal/store"
	"github.com/bookorbit/story-guide-hub/internal/web"
)

var version = "dev"

func main() {
	command := "serve"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	var err error
	switch command {
	case "serve":
		err = serve()
	case "admin":
		err = runAdmin(os.Args[2:])
	case "healthcheck":
		err = healthcheck()
	case "version":
		fmt.Println(version)
	default:
		err = fmt.Errorf("unknown command %q: use serve, admin, healthcheck or version", command)
	}
	if err != nil {
		if !errors.Is(err, admin.ErrUsage) {
			fmt.Fprintln(os.Stderr, "guidehub:", err)
		}
		os.Exit(1)
	}
}

// loadSecret reads the hub's own key, made once on first start and never shown.
func loadSecret(dir string) ([]byte, error) {
	path := filepath.Join(dir, "secret.key")
	secret, err := os.ReadFile(path)
	if err == nil {
		if len(secret) < 32 {
			return nil, fmt.Errorf("%s is too short", path)
		}
		return secret, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	secret = make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if _, err := file.Write(secret); err != nil {
		return nil, err
	}
	return secret, file.Sync()
}

func open(dir string) (*store.Store, *blobs.Store, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, nil, err
	}
	st, err := store.Open(filepath.Join(dir, "hub.db"))
	if err != nil {
		return nil, nil, err
	}
	bl, err := blobs.Open(filepath.Join(dir, "guides"))
	if err != nil {
		st.Close()
		return nil, nil, err
	}
	return st, bl, nil
}

func serve() error {
	cfg, err := config.FromEnv()
	if err != nil {
		return fmt.Errorf("settings:\n%w", err)
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	st, bl, err := open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	secret, err := loadSecret(cfg.DataDir)
	if err != nil {
		return err
	}
	service := hub.New(st, bl, hub.Config{
		Languages: cfg.Languages, MaxGuidesPerBook: cfg.MaxGuidesPerBook, MaxStorageBytes: cfg.MaxStorageBytes,
		MinFreeDiskBytes: cfg.MinFreeDiskBytes, ReportsToHide: cfg.ReportsToHide,
	}, log)
	server, err := web.New(web.Deps{
		Config:  cfg,
		Store:   st,
		Hub:     service,
		Log:     log,
		Captcha: web.NewTurnstile(cfg.TurnstileSecret, cfg.TurnstileVerifyURL, cfg.PublicURL.Hostname(), cfg.Dev),
		GitHub:  web.NewGitHub(cfg.GitHubClientID, cfg.GitHubClientSecret, cfg.GitHubOAuthURL, cfg.GitHubAPIURL),
		Secret:  secret,
	})
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	background := make(chan struct{})
	go func() {
		server.Run(ctx)
		close(background)
	}()
	httpServer := server.HTTPServer()
	listenErr := make(chan error, 1)
	go func() {
		log.Info("[hub.serve] [start] - serving", "addr", cfg.Addr, "publicUrl", cfg.PublicURL.String(), "version", version, "dev", cfg.Dev)
		listenErr <- httpServer.ListenAndServe()
	}()
	select {
	case err := <-listenErr:
		stop()
		<-background
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	err = httpServer.Shutdown(shutdown)
	if err != nil {
		httpServer.Close()
	}
	<-background
	flushCtx, cancelFlush := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelFlush()
	err = errors.Join(err, server.FlushDownloads(flushCtx))
	log.Info("[hub.serve] [end] - stopped")
	return err
}

func runAdmin(args []string) error {
	dir := os.Getenv("HUB_DATA_DIR")
	if dir == "" {
		dir = "/data"
	}
	st, bl, err := open(dir)
	if err != nil {
		return err
	}
	defer st.Close()
	return admin.New(st, bl, os.Stdout).Run(context.Background(), args)
}

func healthcheck() error {
	addr := os.Getenv("HUB_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return nil
}
