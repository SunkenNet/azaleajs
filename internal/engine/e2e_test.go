package engine

import (
	"io"
	"os"
	"strconv"
	"testing"
	"time"

	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
)

// TestE2EArchetypeOnARealServer runs `<archetype>:<count>` against a real server through js.Run, as
// `azaleajs run <archetype>:2 --server <address> --duration 60s --join-rate 2 --quiet --report <file>` does, and
// writes the report for scripts/e2e-check.py. It runs only with AZALEAJS_E2E_ADDRESS set.
func TestE2EArchetypeOnARealServer(t *testing.T) {
	address := os.Getenv("AZALEAJS_E2E_ADDRESS")
	if address == "" {
		t.Skip("AZALEAJS_E2E_ADDRESS is not set")
	}
	archetype := envOr("AZALEAJS_E2E_ARCHETYPE", "idle")
	count := envOr("AZALEAJS_E2E_COUNT", "2")
	seconds, err := strconv.Atoi(envOr("AZALEAJS_E2E_SECONDS", "60"))
	if err != nil {
		t.Fatal(err)
	}
	reportPath := envOr("AZALEAJS_E2E_REPORT", t.TempDir()+"/report.json")

	e := Start()
	defer e.Close()
	var stderr io.Writer = io.Discard
	if os.Getenv("AZALEAJS_TEST_STDERR") != "" {
		stderr = os.Stderr
	}
	host, err := js.StartHost(e, js.HostConfig{Threads: 1, Cwd: t.TempDir(), Scenario: archetype, Game: HostGameData{},
		Stdout: io.Discard, Stderr: stderr})
	if err != nil {
		t.Fatal(err)
	}
	defer host.Stop()
	connection := host.Shared.Connection()
	connection.Address = address
	host.Shared.SetConnection(connection)

	spec := js.DefaultRunSpec()
	plan := archetype + ":" + count
	duration := time.Duration(seconds) * time.Second
	joinRate := 2.0
	spec.Spec = &plan
	spec.Duration = &duration
	spec.JoinRate = &joinRate
	spec.Progress = false
	outcome, err := js.Run(host, spec, func(line string) { t.Log(line) })
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if err := os.WriteFile(reportPath, []byte(jsonv.Marshal(outcome.Report)), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("%s; passed %v; report %s", outcome.Summary, outcome.Passed, reportPath)
}

func envOr(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
