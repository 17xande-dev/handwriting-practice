package main

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/17xande-dev/sqlitekit"
)

// keepBackups is a week of daily backups.
const keepBackups = 7

// backups describes the daily backups: dated VACUUM INTO copies beside the
// database, so in the container they land on the same data volume. That
// guards against a bad migration or a mistaken delete, not against losing the
// volume: an off-box copy is a separate, still-open decision (README).
func backups(dbPath string) sqlitekit.Backups {
	return sqlitekit.Backups{
		Dir:    filepath.Join(filepath.Dir(dbPath), "backups"),
		Prefix: "handwriting-",
		Layout: "20060102",
		Keep:   keepBackups,
	}
}

// removeOldPartials deletes handwriting-*.partial files, the temporaries an
// earlier version left when it crashed mid-backup. sqlitekit names and sweeps
// its own temporaries, so nothing makes these any more and nothing else would
// ever remove them.
func removeOldPartials(log *slog.Logger, dir string) {
	matches, err := filepath.Glob(filepath.Join(dir, "handwriting-*.partial"))
	if err != nil {
		return
	}
	for _, m := range matches {
		if err := os.Remove(m); err != nil {
			log.Error("remove old partial backup", "path", m, "err", err)
			continue
		}
		log.Info("removed old partial backup", "path", m)
	}
}

func startBackups(ctx context.Context, log *slog.Logger, database *sql.DB, dbPath string) (*sqlitekit.BackupLoop, error) {
	b := backups(dbPath)
	removeOldPartials(log, b.Dir)
	return b.Start(ctx, database, sqlitekit.BackupSchedule{
		// A rolling deploy can briefly run two processes on the same volume.
		LockPath: dbPath + ".backup-lock",
		Report: func(result sqlitekit.BackupResult) {
			if result.Err != nil {
				log.Error("backup", "err", result.Err)
			} else if result.Made {
				log.Info("backup", "path", result.Path)
			}
		},
	})
}

// startMaintenance returns a stop function that joins the sweep before its
// caller closes the database, even if the listener fails before a signal.
func startMaintenance(ctx context.Context, log *slog.Logger, deleteExpired func(context.Context) (int64, error)) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		maintain(ctx, log, deleteExpired)
	}()
	return func() {
		cancel()
		<-done
	}
}

// maintain sweeps at startup and daily so abandoned sessions expire even if
// their owners never use the credentials again.
func maintain(ctx context.Context, log *slog.Logger, deleteExpired func(context.Context) (int64, error)) {
	tick := time.NewTicker(24 * time.Hour)
	defer tick.Stop()
	for {
		n, err := deleteExpired(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Error("expire sessions", "err", err)
		} else if n > 0 {
			log.Info("expired sessions", "deleted", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
