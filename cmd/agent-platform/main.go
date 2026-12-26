package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"syscall"
	"time"
)

var (
	identifierPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	hexPattern        = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func main() {
	cfg, err := loadCLIConfig()
	if err != nil {
		fmt.Fprintln(os.Stderr, "config error:", err)
		os.Exit(2)
	}
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "working directory error:", err)
		os.Exit(2)
	}
	r := &runner{
		cfg:      cfg,
		client:   &http.Client{Timeout: 2 * time.Minute},
		launcher: newDockerLauncher(),
		stdout:   os.Stdout,
		stderr:   os.Stderr,
		workdir:  wd,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := r.run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
