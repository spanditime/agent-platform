package main

import (
	"log/slog"
	"os"
)

func main() {
	slog.New(slog.NewJSONHandler(os.Stderr, nil)).Error("environment worker unavailable", "reason", "M5 provisioning protocol not implemented")
	os.Exit(78)
}
