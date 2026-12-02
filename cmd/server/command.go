// Package server is the `serversnag server` command.
package server

import (
	"context"

	"github.com/urfave/cli/v3"
)

// Command runs the API, poller, dispatcher and bot.
func Command(version string) *cli.Command {
	return &cli.Command{
		Name:  "server",
		Usage: "Run the ServerSnag service",
		Action: func(ctx context.Context, _ *cli.Command) error {
			return run(ctx, version)
		},
	}
}
