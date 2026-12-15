package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spanditime/agent-platform/internal/config"
	"github.com/spanditime/agent-platform/internal/store/postgres"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "recover-admin" {
		os.Exit(runRecoverAdmin(os.Args[2:]))
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	slog.SetDefault(logger)
	settings, err := config.LoadControlPlane()
	if err != nil {
		logger.Error("invalid control-plane configuration", "error", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pool, err := postgres.Open(ctx, settings.DatabaseURL)
	if err != nil {
		logger.Error("database unavailable", "error", err)
		os.Exit(1)
	}
	defer pool.Close()
	created, err := provisionDefaultAdministrator(ctx, pool, settings, os.Stdout)
	if err != nil {
		logger.Error("administrator provisioning failed", "error", err)
		os.Exit(1)
	}
	if created {
		logger.Info("first administrator provisioned from environment", "username", settings.AdminUser)
	}
	settings, err = prepareBootstrapSecret(ctx, pool, settings, logger)
	if err != nil {
		logger.Error("bootstrap secret preparation failed", "error", err)
		os.Exit(1)
	}
	server := &http.Server{
		Addr:              settings.ListenAddr,
		Handler:           newAPI(pool, settings),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			logger.Error("shutdown failed", "error", err)
		}
	}()
	logger.Info("control-plane listening", "address", settings.ListenAddr)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Error("server failed", "error", err)
		os.Exit(1)
	}
}

func loopbackListener(listen string) bool {
	if listen == "" {
		listen = "127.0.0.1:8080"
	}
	host, _, err := net.SplitHostPort(listen)
	return err == nil && host == "127.0.0.1"
}

func prepareBootstrapSecret(ctx context.Context, db *pgxpool.Pool, cfg config.ControlPlane, logger *slog.Logger) (config.ControlPlane, error) {
	if loopbackListener(cfg.ListenAddr) || cfg.BootstrapSecret != "" {
		return cfg, nil
	}
	var admins int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM admin_users`).Scan(&admins); err != nil {
		return cfg, err
	}
	if admins > 0 {
		return cfg, nil
	}
	if cfg.BootstrapSecretFile == "" {
		return cfg, errors.New("non-loopback first boot requires AP_BOOTSTRAP_SECRET or AP_BOOTSTRAP_SECRET_FILE")
	}
	if data, err := os.ReadFile(cfg.BootstrapSecretFile); err == nil {
		secret := strings.TrimSpace(string(data))
		if secret == "" {
			return cfg, errors.New("AP_BOOTSTRAP_SECRET_FILE: empty secret file")
		}
		cfg.BootstrapSecret = secret
		return cfg, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return cfg, err
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return cfg, err
	}
	secret := base64.RawURLEncoding.EncodeToString(raw[:])
	if err := writeCredentialKeyFile(cfg.BootstrapSecretFile, secret); err != nil {
		return cfg, err
	}
	cfg.BootstrapSecret = secret
	logger.Info("one-time bootstrap secret written", "path", cfg.BootstrapSecretFile)
	return cfg, nil
}

func runRecoverAdmin(args []string) int {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	fs := flag.NewFlagSet("recover-admin", flag.ContinueOnError)
	username := fs.String("username", os.Getenv("AP_ADMIN_USER"), "administrator username to recover")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *username == "" {
		logger.Error("recover-admin requires -username or AP_ADMIN_USER")
		return 2
	}
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		logger.Error("recover-admin requires the new password on standard input")
		return 2
	}
	password := strings.TrimRight(line, "\r\n")
	if !validAdminPassword(password) {
		logger.Error("recover-admin password must contain at least 8 characters")
		return 2
	}
	cfg, err := config.LoadControlPlane()
	if err != nil {
		logger.Error("invalid control-plane configuration", "error", err)
		return 2
	}
	if credentialCollision(cfg, password) {
		logger.Error("recover-admin password must be distinct from other credentials")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("database unavailable", "error", err)
		return 1
	}
	defer pool.Close()
	if err := recoverAdministrator(ctx, pool, *username, password); err != nil {
		logger.Error("administrator recovery failed", "error", err)
		return 1
	}
	fmt.Fprintf(os.Stdout, "Administrator password recovered for %s; active sessions were revoked.\n", *username)
	return 0
}
