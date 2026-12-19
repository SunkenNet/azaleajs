package js

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"azaleajs/internal/js/jsonv"
)

func seconds(value float64) time.Duration {
	return time.Duration(math.Round(value * float64(time.Second)))
}

func parseSeconds(text string) (time.Duration, error) {
	value, err := strconv.ParseFloat(strings.TrimSuffix(text, "s"), 64)
	if err != nil {
		return 0, err
	}
	return seconds(value), nil
}

func rampSchedule(bots int, every float64, count int, hold float64, limit *float64) Schedule {
	schedule := Schedule{Count: count, Ramp: &Ramp{Bots: bots, Every: seconds(every)}, Hold: seconds(hold)}
	if limit != nil {
		duration := seconds(*limit)
		schedule.Duration = &duration
	}
	return schedule
}

func durations(values ...float64) []time.Duration {
	out := make([]time.Duration, len(values))
	for index, value := range values {
		out[index] = seconds(value)
	}
	return out
}

func TestARampIsBotsAndADuration(t *testing.T) {
	if ramp, err := ParseRamp("25:120s", parseSeconds); err != nil || ramp != (Ramp{Bots: 25, Every: seconds(120)}) {
		t.Error(ramp, err)
	}
	if ramp, err := ParseRamp(" 3 : 2 ", parseSeconds); err != nil || ramp != (Ramp{Bots: 3, Every: seconds(2)}) {
		t.Error(ramp, err)
	}
	for _, wrong := range []string{"25", "x:2s", "25:x", "0:2s", "5:0s", ":", "-1:2s"} {
		if _, err := ParseRamp(wrong, parseSeconds); err == nil {
			t.Error(wrong)
		}
	}
}

func TestStepsStartOnTheClock(t *testing.T) {
	schedule := rampSchedule(10, 20, 30, 20, nil)
	if schedule.Steps() != 3 {
		t.Error(schedule.Steps())
	}
	if a, b, c := schedule.StepOf(9), schedule.StepOf(10), schedule.StepOf(29); a != 0 || b != 1 || c != 2 {
		t.Error(a, b, c)
	}
	if a, b, c := schedule.Earliest(0), schedule.Earliest(10), schedule.Earliest(25); a != 0 || b != seconds(20) ||
		c != seconds(40) {
		t.Error(a, b, c)
	}
	for _, check := range []struct {
		at           float64
		step, target int
	}{{19.9, 1, 10}, {20, 2, 20}, {45, 3, 30}, {500, 3, 30}} {
		if step, target := schedule.StepAt(seconds(check.at)); step != check.step || target != check.target {
			t.Errorf("at %v: %d %d", check.at, step, target)
		}
	}
	short := rampSchedule(10, 20, 25, 0, nil)
	if step, target := short.StepAt(seconds(41)); short.Steps() != 3 || step != 3 || target != 25 {
		t.Error(short.Steps(), step, target)
	}
}

func TestTheJoinGapPacesLoginsWithinAStep(t *testing.T) {
	schedule := rampSchedule(3, 10, 6, 0, nil)
	for gap, want := range map[float64][]time.Duration{
		1: durations(0, 1, 2, 10, 11, 12),
		3: durations(0, 3, 6, 10, 13, 16),
		6: durations(0, 6, 12, 18, 24, 30),
	} {
		if got := schedule.JoinOffsets(seconds(gap)); !slices.Equal(got, want) {
			t.Errorf("gap %v: %v", gap, got)
		}
	}
}

func TestHoldAndDurationEndARamp(t *testing.T) {
	schedule := rampSchedule(10, 20, 30, 60, nil)
	offsets := schedule.JoinOffsets(seconds(0.1))
	last := offsets[len(offsets)-1]
	if len(offsets) != 30 || math.Abs(last.Seconds()-40.9) > 1e-6 {
		t.Error(len(offsets), last)
	}
	if schedule.End(last) != last+seconds(60) {
		t.Error(schedule.End(last))
	}
	if planned := schedule.Planned(seconds(0.1)); math.Abs(planned.Seconds()-100.9) > 1e-6 {
		t.Error(planned)
	}
	fifty, thirty := 50.0, 30.0
	limited := rampSchedule(10, 20, 30, 60, &fifty)
	if len(limited.JoinOffsets(seconds(0.1))) != 30 || limited.Planned(seconds(0.1)) != seconds(50) {
		t.Error(limited.JoinOffsets(seconds(0.1)), limited.Planned(seconds(0.1)))
	}
	cut := rampSchedule(10, 20, 30, 60, &thirty)
	if len(cut.JoinOffsets(seconds(0.1))) != 20 {
		t.Error(cut.JoinOffsets(seconds(0.1)))
	}
	if !cut.Joining(seconds(29.9)) || cut.Joining(seconds(30)) {
		t.Error("joining")
	}
	if cut.Planned(seconds(0.1)) != seconds(30) {
		t.Error(cut.Planned(seconds(0.1)))
	}
}

func TestWithoutARampTheDurationFollowsTheLastJoin(t *testing.T) {
	duration := seconds(30)
	schedule := Schedule{Count: 3, Duration: &duration}
	if schedule.Steps() != 1 {
		t.Error(schedule.Steps())
	}
	if got := schedule.JoinOffsets(seconds(0.5)); !slices.Equal(got, durations(0, 0.5, 1)) {
		t.Error(got)
	}
	if schedule.Planned(seconds(0.5)) != seconds(31) {
		t.Error(schedule.Planned(seconds(0.5)))
	}
	if step, target := schedule.StepAt(seconds(10)); step != 1 || target != 3 {
		t.Error(step, target)
	}
	if !schedule.Joining(seconds(1e6)) {
		t.Error("joining")
	}
}

func TestARampInterleavesTheGroups(t *testing.T) {
	var entries []jsonv.Value
	for _, group := range []int64{0, 0, 0, 0, 0, 0, 1, 1, 2} {
		entries = append(entries, jsonv.Obj("group", jsonv.Int(group)))
	}
	var groups []uint64
	for _, index := range JoinOrder(entries) {
		group, _ := jsonv.AsU64(jsonv.Get(entries[index], "group"))
		groups = append(groups, group)
	}
	if !slices.Equal(groups, []uint64{0, 0, 1, 0, 2, 0, 0, 1, 0}) {
		t.Error(groups)
	}
	var mix []jsonv.Value
	for range 5 {
		mix = append(mix, jsonv.Obj("group", nil))
	}
	if got := JoinOrder(mix); !slices.Equal(got, []int{0, 1, 2, 3, 4}) {
		t.Error(got)
	}
}
