package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/developer-friendly/serversnag/internal/app"
	"github.com/developer-friendly/serversnag/internal/config"
	"github.com/developer-friendly/serversnag/internal/logger"
)

func run(ctx context.Context, version string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if errs := cfg.Validate(); len(errs) > 0 {
		fmt.Fprintln(os.Stderr, "invalid configuration:\n  "+strings.Join(errs, "\n  "))
		return errors.New("invalid configuration")
	}
	log := logger.New(cfg.LogLevel, os.Getenv("NO_COLOR") != "")
	a, err := app.New(ctx, cfg, log, version)
	if err != nil {
		return err
	}
	return a.Run(ctx)
}
