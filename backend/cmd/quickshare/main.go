// Command quickshare runs the quick-share server.
//
//	quickshare                  start the server
//	quickshare healthcheck      exit 0 if the server answers /health (Docker health check)
//
// Compose settings come from environment variables; the rest are set on the admin's Settings page
// and stored in the database (see package config). The admin account is created on the setup page.
package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // time zones without the OS's zoneinfo (scratch image)

	"github.com/somik123/quick-share/backend/internal/auth"
	"github.com/somik123/quick-share/backend/internal/cleanup"
	"github.com/somik123/quick-share/backend/internal/config"
	"github.com/somik123/quick-share/backend/internal/db"
	"github.com/somik123/quick-share/backend/internal/guard"
	"github.com/somik123/quick-share/backend/internal/httpapi"
	"github.com/somik123/quick-share/backend/internal/live"
	"github.com/somik123/quick-share/backend/internal/logs"
	"github.com/somik123/quick-share/backend/internal/store"
	"github.com/somik123/quick-share/backend/web"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "healthcheck":
			os.Exit(healthcheck())
		default:
			fmt.Fprintln(os.Stderr, "usage: quickshare [healthcheck]")
			os.Exit(2)
		}
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "quick-share:", err)
		os.Exit(1)
	}
}

func healthcheck() int {
	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://" + addr + "/health")
	if err != nil {
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

// secretKey returns SECRET_KEY, or the key saved in DB_DIR/secret.key (created on first start).
func secretKey(cfg *config.Config, log *slog.Logger) ([]byte, error) {
	if cfg.SecretKey != "" {
		if len(cfg.SecretKey) < 32 {
			log.Warn("SECRET_KEY is shorter than 32 characters; use a long random value")
		}
		return []byte(cfg.SecretKey), nil
	}
	path := filepath.Join(cfg.DBDir, "secret.key")
	data, err := os.ReadFile(path)
	if err == nil {
		key, err := hex.DecodeString(strings.TrimSpace(string(data)))
		if err == nil && len(key) >= 32 {
			return key, nil
		}
		return nil, fmt.Errorf("%s is damaged; delete it to make a new one (everyone will have to open their topics again)", path)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	key := auth.RandomBytes(32)
	if err := os.WriteFile(path, []byte(hex.EncodeToString(key)+"\n"), 0o600); err != nil {
		return nil, fmt.Errorf("save %s: %w", path, err)
	}
	log.Info("created a new secret key", "path", path)
	return key, nil
}

// loadSettings combines the environment with the page settings saved in the database. A saved value
// that no longer passes the checks (e.g. after an upgrade) is dropped with a warning, so the app
// still starts; its default applies until the admin sets it again.
func loadSettings(st *store.Store, log *slog.Logger) (*config.Config, error) {
	saved, err := st.Settings()
	if err != nil {
		return nil, err
	}
	for {
		cfg, err := config.Load(config.Lookup(os.Getenv, saved))
		var bad config.Errors
		if !errors.As(err, &bad) {
			return cfg, err
		}
		dropped := false
		for _, f := range bad {
			if _, ok := saved[f.Name]; ok && config.IsPage(f.Name) {
				log.Warn("saved setting isn't valid any more; using its default", "setting", f.Name, "problem", f.Msg)
				delete(saved, f.Name)
				dropped = true
			}
		}
		if !dropped {
			return nil, fmt.Errorf("settings:\n%w", err)
		}
		if err := st.ReplaceSettings(saved); err != nil {
			return nil, err
		}
	}
}

func run() error {
	// The compose settings first (the page settings are in the database, opened below).
	boot, err := config.Load(config.Lookup(os.Getenv, nil))
	if err != nil {
		return fmt.Errorf("settings in docker-compose.yml:\n%w", err)
	}
	for _, dir := range []string{boot.DBDir, boot.FilesDir, boot.LogDir} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
	}
	logFile, err := logs.NewDailyFile(boot.LogDir, boot.TimeZone, time.Now)
	if err != nil {
		return err
	}
	defer logFile.Close()
	level := new(slog.LevelVar)
	log := logs.New(level, boot.TimeZone, logFile)
	slog.SetDefault(log)

	if boot.DevEnv {
		log.Warn("DEV_ENV is on: cookies work over plain HTTP. Don't use this in production.")
	}
	if names := config.IgnoredEnv(os.Getenv); len(names) > 0 {
		log.Warn("these are set in the environment but are now changed on the admin's Settings page; the environment values are ignored",
			"settings", strings.Join(names, ","))
	}

	key, err := secretKey(boot, log)
	if err != nil {
		return err
	}
	database, err := db.Open(filepath.Join(boot.DBDir, "quickshare.db"))
	if err != nil {
		return err
	}
	defer database.Close()
	st := store.New(database, boot.FilesDir, time.Now)

	if boot.AdminReset {
		had, err := st.DeleteAdminAccount()
		if err != nil {
			return err
		}
		if had {
			log.Warn("ADMIN_RESET is on: the admin account was removed (topics and settings kept). Set it up again at /admin")
		}
		log.Warn("ADMIN_RESET is on: remove it from docker-compose.yml, or the admin account is removed again at every start")
	}
	cfg, err := loadSettings(st, log)
	if err != nil {
		return err
	}
	level.Set(logs.Level(cfg.LogLevel))
	liveCfg := config.NewLive(cfg)

	g, err := guard.New(liveCfg, database, log, time.Now)
	if err != nil {
		return err
	}
	hub := live.NewHub(time.Duration(cfg.SSEPingSeconds)*time.Second, cfg.SSEMaxPerIP)
	app := &httpapi.App{
		Cfg: liveCfg, Env: os.Getenv, Level: level, Store: st, Guard: g, Hub: hub, Signer: auth.NewSigner(key),
		Log: log, Now: time.Now, Static: web.FS(), DiskFree: httpapi.DiskFree,
	}
	if err := app.LoadAccount(); err != nil {
		return err
	}
	switch {
	case app.HasAccount() && cfg.SetupKeyOK():
		log.Info("the admin account exists, so SETUP_KEY isn't used; you can remove it from docker-compose.yml")
	case !app.HasAccount() && cfg.SetupKeyOK():
		log.Info("no admin account yet: open /admin and enter SETUP_KEY to set it up")
	case !app.HasAccount():
		log.Warn("no admin account and no SETUP_KEY: set SETUP_KEY in docker-compose.yml and restart to set up the admin")
	}
	if app.Static == nil {
		log.Warn("no frontend built into this binary: serving the API only")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cleaner := &cleanup.Cleaner{Cfg: liveCfg, Store: st, Guard: g, Hub: hub, Log: log, Now: time.Now}
	go cleaner.Run(ctx)

	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           app.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelDebug),
	}
	srv.RegisterOnShutdown(hub.CloseAll)
	errc := make(chan error, 1)
	go func() {
		log.Info("quick-share listening", "addr", cfg.ListenAddr, "public_url", cfg.PublicURL)
		errc <- srv.ListenAndServe()
	}()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
