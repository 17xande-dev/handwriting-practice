package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestCheckConfigHelperProcess is the child the tests below start, so that
// -check-config runs through the real main (flag parsing, precedence, exit
// status) rather than a copy of it.
func TestCheckConfigHelperProcess(t *testing.T) {
	// Returns instead of skipping so the gate's zero-skip count stays honest.
	if os.Getenv("CALLIGRAPHY_CHECK_CONFIG_CHILD") != "1" {
		return
	}
	os.Args = append([]string{"calligraphy"}, strings.Fields(os.Getenv("CALLIGRAPHY_CHECK_CONFIG_ARGS"))...)
	main()
	os.Exit(0)
}

// checkConfigRun starts the child with exactly the given settings and returns
// stdout, stderr and the exit code.
func checkConfigRun(t *testing.T, args string, env ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestCheckConfigHelperProcess$")
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "CALLIGRAPHY_CHECK_CONFIG_CHILD=1", "CALLIGRAPHY_CHECK_CONFIG_ARGS=" + args}, env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatal(err)
		}
		code = ee.ExitCode()
	}
	return stdout.String(), stderr.String(), code
}

func TestCheckConfigOK(t *testing.T) {
	dir := t.TempDir()
	// A mode flag alongside it must not win: -migrate-status would create the database.
	for _, args := range []string{"-check-config", "-migrate-status -check-config"} {
		stdout, stderr, code := checkConfigRun(t, args, "DB_PATH="+filepath.Join(dir, "handwriting.db"))
		if code != 0 || strings.TrimSpace(stdout) != "config: ok" || stderr != "" {
			t.Fatalf("%q: exit %d, stdout %q, stderr %q", args, code, stdout, stderr)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("-check-config touched the database directory: %d entries", len(entries))
	}
}

func TestCheckConfigReportsAllProblems(t *testing.T) {
	const secret = "supersecretvalue"
	stdout, stderr, code := checkConfigRun(t, "-check-config",
		"SHUTDOWN_TIMEOUT="+secret, "CLIENT_IP_HEADER=bad header "+secret)
	if code != 1 || stdout != "" {
		t.Fatalf("exit %d, stdout %q", code, stdout)
	}
	for _, name := range []string{"SHUTDOWN_TIMEOUT", "CLIENT_IP_HEADER", "DB_PATH"} {
		if !strings.Contains(stderr, name) {
			t.Errorf("problem for %s is not reported:\n%s", name, stderr)
		}
	}
	if strings.Contains(stderr, secret) {
		t.Errorf("a setting's value reached the output:\n%s", stderr)
	}
}

// The server refuses a missing DB_PATH only after Load, so the check must too.
func TestCheckConfigMatchesServer(t *testing.T) {
	t.Setenv("DB_PATH", "")
	_, stderr, code := checkConfigRun(t, "-check-config")
	if code != 1 || !strings.Contains(stderr, "DB_PATH") {
		t.Fatalf("exit %d, stderr %q; want a refusal naming DB_PATH", code, stderr)
	}
	if err := run(quietLog()); err == nil || !strings.Contains(err.Error(), "DB_PATH") {
		t.Fatalf("the server itself does not refuse it: %v", err)
	}
}
