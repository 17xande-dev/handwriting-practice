package main

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"calligraphy/internal/config"
)

func TestDeployStopTimeoutCoversShutdown(t *testing.T) {
	data, err := os.ReadFile("config/deploy.yml")
	if err != nil {
		t.Fatal(err)
	}
	yml := string(data)
	stopLines := regexp.MustCompile(`(?m)^stop_timeout[ \t]*:[ \t]*(.*)$`).FindAllStringSubmatch(yml, -1)
	if len(stopLines) != 1 {
		t.Fatalf("want exactly one top-level stop_timeout, found %d", len(stopLines))
	}
	field, _, _ := strings.Cut(stopLines[0][1], "#")
	stop, err := strconv.Atoi(strings.TrimSpace(field))
	if err != nil || stop != 20 {
		t.Fatalf("want a 20 s stop_timeout, got %q", field)
	}

	// Only env.clear reaches the app with deploy.yml's literal values.
	env := regexp.MustCompile(`(?m)^env:[ \t]*(?:#.*)?\n((?:[ \t]+.*\n|\n)*)`).FindStringSubmatch(yml)
	if len(env) == 0 {
		t.Fatal("missing env block in deploy.yml")
	}
	clear := regexp.MustCompile(`(?m)^  clear:[ \t]*(?:#.*)?\n((?:    .*\n|\n)*)`).FindStringSubmatch(env[1])
	if len(clear) == 0 {
		t.Fatal("missing env.clear block in deploy.yml")
	}
	timeout := ""
	if override := regexp.MustCompile(`(?m)^    SHUTDOWN_TIMEOUT[ \t]*:[ \t]*(.*)$`).FindStringSubmatch(clear[1]); override != nil {
		field, _, _ := strings.Cut(override[1], "#")
		timeout = strings.Trim(strings.TrimSpace(field), `"'`)
		if _, err := time.ParseDuration(timeout); err != nil {
			t.Fatalf("invalid deploy SHUTDOWN_TIMEOUT: %v", err)
		}
	}
	for _, key := range []string{"HSTS", "COOKIE_SECURE", "BASE_URL", "CLIENT_IP_HEADER", "SESSION_IDLE", "SESSION_ABSOLUTE", "DEVICE_SESSION_IDLE", "DEVICE_SESSION_ABSOLUTE"} {
		t.Setenv(key, "")
	}
	t.Setenv("SHUTDOWN_TIMEOUT", timeout)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	// Allow 1 s for the canceled background work and DB close, plus the
	// required 5 s of margin after the shutdown budget.
	if cfg.ShutdownTimeout > time.Duration(stop)*time.Second-6*time.Second {
		t.Errorf("stop_timeout %ds leaves too little room for a %s HTTP drain, background joins and DB close", stop, cfg.ShutdownTimeout)
	}
}
