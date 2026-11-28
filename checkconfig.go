package main

import (
	"fmt"
	"io"
	"log/slog"
	"os"

	"calligraphy/internal/account"
	"calligraphy/internal/config"
	"calligraphy/internal/history"
)

// checkConfig runs every startup check that needs neither the database nor
// the network, so a deploy rehearsal can refuse a bad environment before any
// container swap. It reports every problem, one per line, by setting name and
// never by value (the env module words them that way), and returns the exit
// status. Nothing is opened, listened on or written: the handler is built over
// stores with no database behind them, which is enough to run its own startup
// validation (fonts, templates, assets, the trusted origin).
func checkConfig(stdout, stderr io.Writer) int {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(stderr, err)
		// Load stopped before DB_PATH was known to be set: still say so.
		if os.Getenv("DB_PATH") == "" {
			fmt.Fprintln(stderr, errNoDBPath)
		}
		return 1
	}
	bad := false
	if cfg.DBPath == "" {
		fmt.Fprintln(stderr, errNoDBPath)
		bad = true
	}
	// nil databases: the stores only keep the pointer until a query runs.
	if _, err := newSiteHandler(cfg, slog.New(slog.DiscardHandler), account.NewStore(nil, cfg.Lifetimes), history.NewStore(nil)); err != nil {
		fmt.Fprintln(stderr, err)
		bad = true
	}
	if bad {
		return 1
	}
	fmt.Fprintln(stdout, "config: ok")
	return 0
}
