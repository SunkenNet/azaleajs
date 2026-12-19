package js

import (
	"strings"
	"testing"
	"time"

	"azaleajs/internal/js/jsonv"
)

func curveSchedule() Schedule {
	return Schedule{Count: 30, Ramp: &Ramp{Bots: 10, Every: 20 * time.Second}, Hold: 20 * time.Second}
}

// Each sample holds its own interval: kicks, logins and rtt of the second interval are not the first's.
func TestSamplesArePerInterval(t *testing.T) {
	stats := newFakeStats()
	curve := NewCurve(stats, 5*time.Second, WallRunClock())
	stats.store("online", 10)
	stats.disconnected("timeout")
	stats.recordLogin(900)
	for range 20 {
		stats.recordRTT(50)
	}
	curve.Sample(stats, curveSchedule(), 10)
	stats.store("online", 20)
	stats.disconnected("refused")
	stats.recordLogin(30)
	stats.recordRTT(1)
	curve.Sample(stats, curveSchedule(), 20)
	if len(curve.Samples) != 2 {
		t.Fatal(curve.Samples)
	}
	first, second := curve.Samples[0], curve.Samples[1]
	if first.Online != 10 || first.KicksTimeout != 1 || first.KicksRefused != 0 || first.Logins != 1 {
		t.Errorf("%+v", first)
	}
	if first.LoginP99Ms == nil || *first.LoginP99Ms != 900 {
		t.Errorf("%+v", first)
	}
	if second.Online != 20 || second.KicksTimeout != 0 || second.KicksRefused != 1 || second.Logins != 1 {
		t.Errorf("%+v", second)
	}
	if second.LoginP99Ms == nil || *second.LoginP99Ms != 30 {
		t.Errorf("%+v", second)
	}
	if *first.RTTP99Ms <= 50 || *second.RTTP99Ms >= 2 {
		t.Errorf("%v %v", *first.RTTP99Ms, *second.RTTP99Ms)
	}
	if first.AckP99Ms != nil || first.TPS != nil {
		t.Error("nothing measured")
	}
	if first.Step != 1 || first.Target != 10 || first.Started != 10 || first.ClientBehind {
		t.Errorf("%+v", first)
	}
}

func floatPtr(value float64) *float64 { return &value }

func TestTheCSVHasAColumnPerField(t *testing.T) {
	loginP99 := uint64(410)
	sample := Sample{T: 25, Step: 2, Target: 20, Started: 18, Online: 17, TPS: floatPtr(19.95), RTTP50Ms: floatPtr(1.25),
		RTTP99Ms: floatPtr(3.5), Logins: 8, LoginP99Ms: &loginP99, KicksTimeout: 1, ClientBehind: true, CPUPercent: 230,
		RSSMB: 512}
	lines := strings.Split(strings.TrimSuffix(CurveCSV([]Sample{sample}), "\n"), "\n")
	if lines[0] != strings.Join(CurveColumns, ",") {
		t.Error(lines[0])
	}
	if lines[1] != "25,2,20,18,17,19.95,1.25,3.5,,,8,410,1,0,0,0,0,0,,0,1,230,512" {
		t.Error(lines[1])
	}
	if len(strings.Split(lines[1], ",")) != len(CurveColumns) {
		t.Error("columns")
	}
	json := sample.JSON()
	if json.Len() != len(CurveColumns) {
		t.Error(json.Keys())
	}
	for _, column := range CurveColumns {
		if _, ok := json.Get(column); !ok {
			t.Error(column)
		}
	}
	if jsonv.Get(json, "ack_p50_ms") != nil {
		t.Error("ack_p50_ms")
	}
	want := `{"t":25.0,"step":2,"target":20,"started":18,"online":17,"tps":19.95,"rtt_p50_ms":1.25,"rtt_p99_ms":3.5,` +
		`"ack_p50_ms":null,"ack_p99_ms":null,"logins":8,"login_p99_ms":410,"kicks_timeout":1,"kicks_refused":0,` +
		`"kicks_other":0,"failed_connects":0,"disconnects":0,"deaths":0,"client_tick_p99_ms":null,"ticks_given_up":0,` +
		`"client_behind":true,"cpu_percent":230.0,"rss_mb":512}`
	if got := jsonv.Marshal(json); got != want {
		t.Errorf("serde's JSON:\n got %s\nwant %s", got, want)
	}
	if CurveCSV(nil) != strings.Join(CurveColumns, ",")+"\n" {
		t.Error(CurveCSV(nil))
	}
}

// A sprinted run's curve: `t` virtual, the wall time beside it as the last column and in the JSON.
func TestASprintedCurveHasTheWallTime(t *testing.T) {
	sample := Sample{T: 60, WallS: floatPtr(9.5)}
	lines := strings.Split(CurveCSV([]Sample{sample}), "\n")
	if lines[0] != strings.Join(CurveColumns, ",")+",wall_s" {
		t.Error(lines[0])
	}
	if !strings.HasPrefix(lines[1], "60,") || !strings.HasSuffix(lines[1], ",9.5") {
		t.Error(lines[1])
	}
	jsonEqual(t, jsonv.Get(sample.JSON(), "wall_s"), "9.5", "wall_s")
}
