package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"calligraphy/internal/account"
	"calligraphy/internal/dbtest"
)

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// The wiring is what the operator relies on: name layout, retention and
// location of the backups. The copying itself is sqlitekit's to test.
func TestBackupsConfig(t *testing.T) {
	b := backups("/data/handwriting.db")
	if b.Dir != "/data/backups" || b.Prefix != "handwriting-" || b.Layout != "20060102" || b.Keep != 7 || b.Location != nil {
		t.Fatalf("backups = %+v", b)
	}
}

// The scheduled loop must make a backup at startup and retain the old cleanup.
func TestBackupsRunAtStartupAndRemoveOldPartials(t *testing.T) {
	d := dbtest.New(t)
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "handwriting.db")
	bdir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(bdir, 0o700); err != nil {
		t.Fatal(err)
	}
	partial := filepath.Join(bdir, "handwriting-20261004.db.partial")
	other := filepath.Join(bdir, "notes.txt")
	// A widened glob (*.partial) would delete this one.
	foreign := filepath.Join(bdir, "notes.partial")
	for _, f := range []string{partial, other, foreign} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	loop, err := startBackups(t.Context(), quietLog(), d, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer loop.Stop()
	b := backups(dbPath)
	for deadline := time.Now().Add(10 * time.Second); ; {
		files, err := b.List()
		if err != nil {
			t.Fatal(err)
		}
		if len(files) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("startup backup was not written")
		}
		time.Sleep(10 * time.Millisecond)
	}
	loop.Stop()
	if info, err := os.Stat(dbPath + ".backup-lock"); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("want a private backup lock: %v, %v", info, err)
	}
	if _, err := os.Stat(partial); !os.IsNotExist(err) {
		t.Error("old .partial file was not removed")
	}
	if _, err := os.Stat(other); err != nil {
		t.Error("an unrelated file was removed")
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Error("notes.partial was removed: the glob is too wide")
	}
}

func TestMaintainSweepsExpiredDevicesAtStartup(t *testing.T) {
	d := dbtest.New(t)
	store := account.NewStore(d, account.DefaultLifetimes())
	user, err := store.Create(t.Context(), "suite@example.test", "unused hash", false)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	created := now.Add(-366 * 24 * time.Hour).Format(time.RFC3339)
	// Seed a legacy device without a stored expiry; the real maintenance
	// loop must delete it before waiting for the next daily tick.
	if _, err := d.Exec(`INSERT INTO auth_sessions (token_hash, user_id, kind, created_at, last_used_at)
		VALUES (?, ?, 'device', ?, ?)`, "fixture hash", user.ID, created, now.Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	defer startMaintenance(t.Context(), quietLog(), store.DeleteExpired)()
	for deadline := time.Now().Add(10 * time.Second); ; {
		var n int
		if err := d.QueryRow(`SELECT count(*) FROM auth_sessions`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("startup maintenance did not remove the expired device")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestShutdownJoinsMaintenanceBeforeClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sweepDone := make(chan struct{})
		stop := startMaintenance(t.Context(), quietLog(), func(ctx context.Context) (int64, error) {
			<-ctx.Done()
			// Pretend the database call still needs time to unwind.
			time.Sleep(time.Second)
			close(sweepDone)
			return 0, ctx.Err()
		})
		synctest.Wait()
		stop()
		// run defers stop after deferring the database close.
		select {
		case <-sweepDone:
		default:
			t.Error("maintenance was still using the database when shutdown would close it")
		}
	})
}
