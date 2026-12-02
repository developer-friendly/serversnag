//go:generate go tool sqlc generate

// Command serversnag alerts subscribers within seconds when Hetzner Cloud
// reports a sold-out server type orderable again.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	_ "time/tzdata"

	"github.com/urfave/cli/v3"

	"github.com/developer-friendly/serversnag/cmd/export"
	"github.com/developer-friendly/serversnag/cmd/server"
)

// Set by ldflags.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	if err := runApp(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func runApp() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	app := &cli.Command{
		Name:           "serversnag",
		Usage:          "Hetzner Cloud availability alerts",
		Version:        fmt.Sprintf("%s (%s, %s)", version, commit, date),
		DefaultCommand: "server",
		Commands:       []*cli.Command{server.Command(version), export.Command()},
	}
	return app.Run(ctx, os.Args)
}
