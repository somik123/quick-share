// Command quickshare runs the quick-share server.
//
//	quickshare                  start the server (settings from env vars)
//	quickshare healthcheck      exit 0 if the server answers /health (Docker health check)
//	quickshare hash-password    read a password on stdin, print an argon2id hash for ADMIN_PASSWORD
//	quickshare totp-setup       print a new ADMIN_TOTP_SECRET and the link for an authenticator app
package main

import (
	"bufio"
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
		case "hash-password":
			os.Exit(hashPassword())
		case "totp-setup":
			secret := auth.NewTOTPSecret()
			account := os.Getenv("ADMIN_USERNAME")
			if account == "" {
				account = "admin"
			}
			fmt.Println("ADMIN_TOTP_SECRET=" + secret)
			fmt.Println("Add it to your authenticator app, or open this link / turn it into a QR code:")
			fmt.Println(auth.TOTPURL(secret, account, "quick-share"))
			return
		default:
			fmt.Fprintln(os.Stderr, "usage: quickshare [healthcheck | hash-password | totp-setup]")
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

func hashPassword() int {
	fmt.Fprint(os.Stderr, "Password: ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		fmt.Fprintln(os.Stderr, "no password given")
		return 1
	}
	pw := strings.TrimRight(line, "\r\n")
	if pw == "" {
		fmt.Fprintln(os.Stderr, "no password given")
		return 1
	}
	fmt.Println(auth.HashPassword(pw))
	fmt.Fprintln(os.Stderr, "In docker-compose.yml, write each $ as $$ (Docker Compose treats $ as a variable).")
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

func run() error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return fmt.Errorf("settings:\n%w", err)
	}
	for _, dir := range []string{cfg.DBDir, cfg.FilesDir, cfg.LogDir} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
	}
	logFile, err := logs.NewDailyFile(cfg.LogDir, cfg.TimeZone, time.Now)
	if err != nil {
		return err
	}
	defer logFile.Close()
	log := logs.New(cfg.LogLevel, cfg.TimeZone, logFile)
	slog.SetDefault(log)

	if cfg.DevEnv {
		log.Warn("DEV_ENV is on: cookies work over plain HTTP. Don't use this in production.")
	}
	if !cfg.AdminEnabled() {
		log.Info("admin is off (set ADMIN_USERNAME and ADMIN_PASSWORD to turn it on)")
	} else if !auth.IsHash(cfg.AdminPassword) {
		log.Warn("ADMIN_PASSWORD is plain text; consider a hash from `quickshare hash-password`")
	}

	key, err := secretKey(cfg, log)
	if err != nil {
		return err
	}
	database, err := db.Open(filepath.Join(cfg.DBDir, "quickshare.db"))
	if err != nil {
		return err
	}
	defer database.Close()

	st := store.New(database, cfg.FilesDir, time.Now)
	g, err := guard.New(cfg, database, log, time.Now)
	if err != nil {
		return err
	}
	hub := live.NewHub(time.Duration(cfg.SSEPingSeconds)*time.Second, cfg.SSEMaxPerIP)
	app := &httpapi.App{
		Cfg: cfg, Store: st, Guard: g, Hub: hub, Signer: auth.NewSigner(key), Log: log, Now: time.Now,
		Static: web.FS(), DiskFree: httpapi.DiskFree,
	}
	if app.Static == nil {
		log.Warn("no frontend built into this binary: serving the API only")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cleaner := &cleanup.Cleaner{Cfg: cfg, Store: st, Guard: g, Hub: hub, Log: log, Now: time.Now}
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
