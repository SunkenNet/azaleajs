package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"azaleajs/internal/cli/clap"
	"azaleajs/internal/cli/common"
	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
)

func parseRun(t *testing.T, argv ...string) common.RunArgs {
	t.Helper()
	matches, err := clap.Parse(Spec(), append([]string{"run"}, argv...))
	if err != nil {
		t.Fatalf("%v: %s", argv, err.Text(false))
	}
	return runArgs(matches.Sub)
}

func TestDurations(t *testing.T) {
	for text, want := range map[string]time.Duration{"90s": 90 * time.Second, "2m": 2 * time.Minute, "1h": time.Hour,
		"500ms": 500 * time.Millisecond, "30": 30 * time.Second, "1.5s": 1500 * time.Millisecond} {
		if got, err := common.ParseDuration(text); err != nil || got != want {
			t.Errorf("%s: %v %v", text, got, err)
		}
	}
	for _, bad := range []string{"soon", "5 days", "-3s", "PT5M", ""} {
		if _, err := common.ParseDuration(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestDefaults(t *testing.T) {
	args := parseRun(t, "smoke")
	if args.Threads != 4 || args.ProgressEvery != 5*time.Second || args.PingEvery != 5*time.Second ||
		args.Connect.ViewDistance != 4 {
		t.Fatalf("%+v", args)
	}
	spec := common.RunSpecOf(&args)
	if spec.Spec == nil || *spec.Spec != "smoke" || spec.Count != nil || spec.Duration != nil || spec.JoinRate != nil ||
		spec.MaxLogins != nil {
		t.Fatalf("%+v", spec)
	}
	mix := parseRun(t, "--mix", "wanderer:3,miner:1")
	spec = common.RunSpecOf(&mix)
	if spec.Mix == nil || *spec.Mix != "wanderer:3,miner:1" || spec.Count == nil || *spec.Count != 1 {
		t.Fatal("a mix is one bot unless --count says")
	}
}

func TestTheServerDefaultsToLocalhostAndAScenarioMayReplaceIt(t *testing.T) {
	made, err := common.Connection(common.DefaultConnectArgs())
	if err != nil || made.Address != common.DefaultServer || !made.DefaultAddress {
		t.Fatalf("%+v %v", made, err)
	}
	server := "play.example.net"
	given := common.DefaultConnectArgs()
	given.Server = &server
	made, err = common.Connection(given)
	if err != nil || made.Address != server || made.DefaultAddress {
		t.Fatalf("%+v %v", made, err)
	}
}

func TestSettingsCarryTheOptionsSeedAndSessions(t *testing.T) {
	args := parseRun(t, "idle", "-o", "radius=8", "-o", `blocks=["stone"]`, "-o", "name=plain text", "--seed", "7",
		"--session", "5m", "--rejoin", "10s")
	if err := common.CheckUsage(&args); err != nil {
		t.Fatal(err)
	}
	value := common.Settings(&args, false)
	if got := jsonv.Marshal(jsonv.Get(value, "options")); got != `{"seed":7,"radius":8,"blocks":["stone"],"name":"plain text"}` {
		t.Fatal(got)
	}
	if got := jsonv.Marshal(jsonv.Get(value, "session")); got != `{"seconds":300.0,"rejoinSeconds":10.0}` {
		t.Fatal(got)
	}
	if got := jsonv.Marshal(jsonv.Get(value, "joinTimeoutMillis")); got != "30000" {
		t.Fatal(got)
	}
	if jsonv.Get(common.Settings(nil, true), "session") != nil {
		t.Fatal("no session without args")
	}
}

func TestUsageChecks(t *testing.T) {
	for _, argv := range [][]string{{"wanderer:3"}, {"--mix", "wanderer:3,miner", "--count", "20000"},
		{"--mix", "wanderer:0,miner:2"}} {
		args := parseRun(t, argv...)
		if err := common.CheckUsage(&args); err != nil {
			t.Errorf("%v: %v", argv, err)
		}
	}
	for _, argv := range [][]string{{}, {"--mix", "wanderer:0"}, {"--mix", "wanderer:-1"}, {"idle", "--count", "0"},
		{"idle", "--join-rate", "0"}, {"idle", "--max-logins", "0"}, {"idle", "--name", "no spaces"},
		{"idle", "--rejoin", "5s", "--session", "1m", "--name", "abcdefghijkl"}} {
		args := parseRun(t, argv...)
		err := common.CheckUsage(&args)
		if err == nil || common.ExitCodeOf(err) != 2 {
			t.Errorf("%v: %v", argv, err)
		}
	}
}

func TestRampHoldAndCurve(t *testing.T) {
	args := parseRun(t, "--mix", "idle:9,wanderer:1", "-n", "30", "--ramp", "10:20s", "--hold", "1m")
	spec := common.RunSpecOf(&args)
	if spec.Ramp == nil || *spec.Ramp != (js.Ramp{Bots: 10, Every: 20 * time.Second}) {
		t.Fatalf("%+v", spec.Ramp)
	}
	if spec.Hold == nil || *spec.Hold != time.Minute || spec.CurveEvery != 5*time.Second || spec.Limit != nil {
		t.Fatalf("%+v", spec)
	}
	zero := parseRun(t, "idle", "--curve-every", "0")
	if common.RunSpecOf(&zero).CurveEvery != 0 {
		t.Fatal("--curve-every 0")
	}
	plain := parseRun(t, "idle")
	if common.RunSpecOf(&plain).Ramp != nil {
		t.Fatal("no ramp")
	}
	for _, bad := range []string{"10", "0:20s", "10:0s", "x:2m", "10:soon"} {
		_, err := clap.Parse(Spec(), []string{"run", "idle", "--ramp", bad})
		if err == nil || err.ExitCode() != 2 {
			t.Errorf("%s parsed", bad)
		}
	}
}

func TestSprintFlag(t *testing.T) {
	on := parseRun(t, "wanderer:3", "--sprint")
	if spec := common.RunSpecOf(&on); spec.Sprint == nil || !*spec.Sprint {
		t.Fatal("--sprint")
	}
	off := parseRun(t, "wanderer:3")
	if common.RunSpecOf(&off).Sprint != nil {
		t.Fatal("no --sprint")
	}
	if _, err := clap.Parse(Spec(), []string{"run", "idle", "--sprint=yes"}); err == nil || err.ExitCode() != 2 {
		t.Fatal("--sprint takes no value")
	}
}

func TestTheCurveGoesBesideTheReport(t *testing.T) {
	if got := common.CurvePath(filepath.Join("out", "r.json")); got != filepath.Join("out", "r.csv") {
		t.Fatal(got)
	}
	folder := t.TempDir()
	report := filepath.Join(folder, "run.json")
	if err := os.WriteFile(report, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	sample := js.Sample{T: 5, Step: 1, Target: 10}
	if _, written, err := common.WriteCurve(report, nil); written || err != nil {
		t.Fatal("no samples, no file")
	}
	path, written, err := common.WriteCurve(report, []js.Sample{sample})
	if !written || err != nil || path != filepath.Join(folder, "run.csv") {
		t.Fatal(path, written, err)
	}
	text, _ := os.ReadFile(path)
	if lines := strings.Count(strings.TrimSuffix(string(text), "\n"), "\n") + 1; lines != 2 {
		t.Fatalf("%q", text)
	}
	if runtime.GOOS != "windows" {
		if _, written, _ := common.WriteCurve("/dev/null", []js.Sample{sample}); written {
			t.Fatal("a device gets no curve")
		}
	}
}

func TestTheDefaultReportGoesUnderDotAzaleajs(t *testing.T) {
	args := parseRun(t, "smoke")
	path := common.ReportPath(args.Report, "wanderer:3")
	if filepath.Dir(path) != filepath.Join(".azaleajs", "reports") {
		t.Fatal(path)
	}
	file := filepath.Base(path)
	if !strings.HasPrefix(file, "wanderer-3-") || !strings.HasSuffix(file, ".json") || strings.Contains(file, ":") {
		t.Fatal(file)
	}
	given := parseRun(t, "smoke", "--report", "out/r.json")
	if got := common.ReportPath(given.Report, "smoke"); got != "out/r.json" {
		t.Fatal(got)
	}
}

func TestTheCatalogueText(t *testing.T) {
	catalog := jsonv.ParseOrNull(`{"archetypes":[{"id":"idle","description":"stands"},{"id":"wanderer","description":"walks about"}],
		"scenarios":[{"name":"smoke","description":"a quick check","bots":3},{"name":"bare","description":"","bots":1}]}`)
	want := "archetypes:\n  idle           stands\n  wanderer       walks about\n\nscenarios:\n  smoke          3 bot(s): a quick check\n  bare           1 bot(s)\n"
	if got := common.CatalogText(catalog); got != want {
		t.Fatalf("%q", got)
	}
	empty := jsonv.ParseOrNull(`{"archetypes":[],"scenarios":[]}`)
	if !strings.HasSuffix(common.CatalogText(empty), "scenarios:\n  none\n") {
		t.Fatal(common.CatalogText(empty))
	}
}
