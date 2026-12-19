package js

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"azaleajs/internal/js/jsonv"
)

// Runs against the fake engine. A bot it starts never logs in (as against a server that takes connections and never
// answers): its join waits out the join timeout. At port 1 the connection is refused at once.

func stringOf(value string) *string { return &value }
func intOf(value int) *int          { return &value }
func floatOf(value float64) *float64 {
	return &value
}

func timedRun(t *testing.T, engine *fakeEngine, address string, settings string, spec RunSpec) (time.Duration, *RunOutcome) {
	t.Helper()
	host := startTestHost(t, engine, 1, nil, "")
	connection := host.Shared.Connection()
	connection.Address = address
	host.Shared.SetConnection(connection)
	host.Shared.SetSettings(mustParse(t, settings))
	started := time.Now()
	outcome, err := Run(host, spec, func(string) {})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return time.Since(started), outcome
}

func gapsOf(times []time.Time) []time.Duration {
	var gaps []time.Duration
	for index := 1; index < len(times); index++ {
		gaps = append(gaps, times[index].Sub(times[index-1]))
	}
	return gaps
}

// Joins: bot n starts the join gap after bot n - 1 started, whatever the joins before it do; with MaxLogins only
// while fewer logins than that are under way. The run ends sooner when nobody is online, joining or rejoining
// (unless a session rejoin is configured).
func TestJoinsArePacedAndARunEndsWhenNobodyIsLeft(t *testing.T) {
	settings := `{"options":{},"joinTimeoutMillis":1200}`
	engine := newFakeEngine()
	took, outcome := timedRun(t, engine, "127.0.0.1:25565", settings, RunSpec{Spec: stringOf("idle:3"),
		Duration: durationOf(time.Minute)})
	times := engine.spawnTimes()
	if len(times) != 3 {
		t.Fatal(times)
	}
	for _, gap := range gapsOf(times) {
		if gap < 80*time.Millisecond || gap >= 600*time.Millisecond {
			t.Error("100 ms apart, the joins not awaited:", gap)
		}
	}
	if took >= 8*time.Second || outcome.Passed {
		t.Error("a run ends when nobody is online:", took, outcome.Passed)
	}

	engine = newFakeEngine()
	timedRun(t, engine, "127.0.0.1:25565", settings, RunSpec{Mix: stringOf("idle:1"), Count: intOf(3),
		JoinRate: floatOf(2), Duration: durationOf(time.Minute)})
	times = engine.spawnTimes()
	if len(times) != 3 {
		t.Fatal(times)
	}
	for _, gap := range gapsOf(times) {
		if gap < 480*time.Millisecond || gap >= 1100*time.Millisecond {
			t.Error("join rate 2:", gap)
		}
	}

	engine = newFakeEngine()
	timedRun(t, engine, "127.0.0.1:25565", settings, RunSpec{Mix: stringOf("idle:1"), Count: intOf(3),
		JoinRate: floatOf(20), Duration: durationOf(time.Minute), MaxLogins: intOf(1)})
	times = engine.spawnTimes()
	if len(times) != 3 {
		t.Fatal(times)
	}
	for _, gap := range gapsOf(times) {
		if gap < 1150*time.Millisecond {
			t.Error("one login at a time:", gap)
		}
	}

	rejoin := `{"options":{},"joinTimeoutMillis":1200,"session":{"seconds":0,"rejoinSeconds":0.3}}`
	took, _ = timedRun(t, newFakeEngine(), "127.0.0.1:1", rejoin, RunSpec{Mix: stringOf("idle:1"), Count: intOf(3),
		JoinRate: floatOf(4), Duration: durationOf(1500 * time.Millisecond)})
	if took < 1950*time.Millisecond || took >= 4500*time.Millisecond {
		t.Error("the duration after the last join started:", took)
	}
}

// A ramp: the bots join in steps on the clock (2 more every 1.5 s), the join gap pacing the logins within a step; the
// report has the ramp and a curve sample per interval, each with its step.
func TestARampJoinsInStepsOnTheClock(t *testing.T) {
	engine := newFakeEngine()
	took, outcome := timedRun(t, engine, "127.0.0.1:25565", `{"options":{},"joinTimeoutMillis":1200}`,
		RunSpec{Mix: stringOf("idle:1"), Count: intOf(5), JoinRate: floatOf(20),
			Ramp: &Ramp{Bots: 2, Every: 1500 * time.Millisecond}, CurveEvery: 500 * time.Millisecond})
	times := engine.spawnTimes()
	if len(times) != 5 {
		t.Fatal(times)
	}
	var at []float64
	for _, time := range times {
		at = append(at, time.Sub(times[0]).Seconds())
	}
	if at[1] < 0.02 || at[1] >= 0.6 || at[2] < 1.45 || at[2] >= 2 || at[3]-at[2] < 0.02 || at[3]-at[2] >= 0.6 ||
		at[4] < 2.95 || at[4] >= 3.6 {
		t.Error("steps on the clock:", at)
	}
	if took >= 10*time.Second {
		t.Error("nobody got in: it ends once the joins gave up:", took)
	}
	ramp := jsonv.Get(outcome.Report, "ramp")
	for key, want := range map[string]string{"bots": "2", "steps": "3", "stepsStarted": "3", "holdSeconds": "1.5"} {
		jsonEqual(t, jsonv.Get(ramp, key), want, key)
	}
	curve, ok := jsonv.AsArray(jsonv.Get(outcome.Report, "curve"))
	if !ok || len(curve) < 6 || len(curve) != len(outcome.Curve) {
		t.Fatal("a sample every 500 ms:", jsonv.Marshal(jsonv.Get(outcome.Report, "curve")))
	}
	var steps, targets []uint64
	for _, sample := range curve {
		step, _ := jsonv.AsU64(jsonv.Get(sample, "step"))
		target, _ := jsonv.AsU64(jsonv.Get(sample, "target"))
		steps = append(steps, step)
		targets = append(targets, target)
	}
	sawTwo := false
	for index, step := range steps {
		if index > 0 && steps[index-1] > step {
			t.Error("steps go up:", steps)
		}
		sawTwo = sawTwo || step == 2
	}
	if !sawTwo || steps[len(steps)-1] != 3 || targets[len(targets)-1] != 5 {
		t.Error(steps, targets)
	}
}

// A scenario's ramp plans like the Ramp of the spec, which wins over it; with a ramp the duration is the run's limit
// (none unless given); Hold without any ramp is an error.
func TestAScenarioRampPlansLikeTheFlag(t *testing.T) {
	skipWithoutPosixPaths(t)
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	host.Shared.SetSettings(mustParse(t, `{"options":{}}`))
	dir := t.TempDir()
	file := filepath.Join(dir, "ramp.scenario.mjs")
	writeFile(t, file, "export default { ramp: { bots: 2, every: '1500ms', hold: '1s' }, bots: [{ archetype: 'idle', count: 4 }] };")
	plan, err := Plan(host, RunSpec{Spec: stringOf(file)})
	if err != nil {
		t.Fatal(err)
	}
	jsonEqual(t, jsonv.Get(plan, "ramp"), `{"bots":2,"everyMillis":1500,"holdMillis":1000}`, "scenario ramp")
	jsonEqual(t, jsonv.Get(plan, "durationMillis"), "null", "no limit")
	plan, err = Plan(host, RunSpec{Spec: stringOf(file), Ramp: &Ramp{Bots: 3, Every: 20 * time.Second},
		Duration: durationOf(600 * time.Second)})
	if err != nil {
		t.Fatal(err)
	}
	jsonEqual(t, jsonv.Get(plan, "ramp"), `{"bots":3,"everyMillis":20000,"holdMillis":1000}`, "the scenario's hold stays")
	jsonEqual(t, jsonv.Get(plan, "durationMillis"), "600000", "duration")
	short := filepath.Join(dir, "short-ramp.scenario.mjs")
	writeFile(t, short, "export default { ramp: '5:2m', bots: [{ archetype: 'idle' }] };")
	plan, err = Plan(host, RunSpec{Spec: stringOf(short)})
	if err != nil {
		t.Fatal(err)
	}
	jsonEqual(t, jsonv.Get(plan, "ramp"), `{"bots":5,"everyMillis":120000,"holdMillis":120000}`, "short ramp")
	plan, err = Plan(host, RunSpec{Spec: stringOf("idle:2")})
	if err != nil {
		t.Fatal(err)
	}
	jsonEqual(t, jsonv.Get(plan, "ramp"), "null", "crowd ramp")
	jsonEqual(t, jsonv.Get(plan, "durationMillis"), "60000", "crowd duration")
	if _, err := Plan(host, RunSpec{Spec: stringOf("idle:2"), Hold: durationOf(5 * time.Second)}); err == nil ||
		!strings.Contains(err.Error(), "a hold needs a ramp") {
		t.Error(err)
	}
}

// With a session rejoin configured a first join that fails is tried again after the jittered rejoin delay until the
// run ends, and only a bot that never got in fails the run; without it the failure is a join-failed at once.
func TestAFailedFirstJoinIsRetriedWithRejoin(t *testing.T) {
	_, outcome := timedRun(t, newFakeEngine(), "127.0.0.1:1",
		`{"options":{},"joinTimeoutMillis":2000,"session":{"seconds":0,"rejoinSeconds":0.3}}`,
		RunSpec{Mix: stringOf("idle:1"), Count: intOf(1), JoinRate: floatOf(20), Duration: durationOf(3 * time.Second)})
	report := jsonv.Marshal(outcome.Report)
	if retries, _ := jsonv.AsF64(jsonv.Path(outcome.Report, "counters", "join-retries")); retries < 2 {
		t.Error("tried again after each failure:", report)
	}
	failed := jsonv.Path(outcome.Report, "problems", "join-failed")
	jsonEqual(t, jsonv.Get(failed, "count"), "1", "one join-failed, at the end")
	if detail, _ := jsonv.AsString(jsonv.Get(jsonv.At(jsonv.Get(failed, "examples"), 0), "detail")); !strings.Contains(detail, "never joined") {
		t.Error(report)
	}
	_, outcome = timedRun(t, newFakeEngine(), "127.0.0.1:1", `{"options":{},"joinTimeoutMillis":2000}`,
		RunSpec{Spec: stringOf("idle:1"), Duration: durationOf(2 * time.Second)})
	report = jsonv.Marshal(outcome.Report)
	if jsonv.Path(outcome.Report, "counters", "join-retries") != nil {
		t.Error(report)
	}
	detail, _ := jsonv.AsString(jsonv.Get(jsonv.At(jsonv.Path(outcome.Report, "problems", "join-failed", "examples"), 0), "detail"))
	if detail == "" || strings.Contains(detail, "never joined") {
		t.Error(report)
	}
}
