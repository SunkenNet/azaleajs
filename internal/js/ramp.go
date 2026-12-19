package js

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"azaleajs/internal/js/jsonv"
)

// Ramp is `--ramp <bots>:<every>`: `Bots` more bots every `Every`.
//
// Times are from the run's first join. With a ramp, step k (from 0) starts at k x every and brings the crowd to
// (k + 1) x bots (the last step to the whole crowd); within a step each login still waits for the join gap and
// `--max-logins`, and a step whose logins are still under way when the next step's time comes simply runs on into
// it (the steps keep to the clock, they do not wait for each other).
type Ramp struct {
	Bots  int
	Every time.Duration
}

// ParseRamp reads `25:2m`, the duration parsed by parseDuration (the command line's or the MCP's).
func ParseRamp(text string, parseDuration func(string) (time.Duration, error)) (Ramp, error) {
	wrong := fmt.Errorf("not a ramp: %s (BOTS:EVERY, e.g. 25:2m for 25 more bots every 2 minutes)", text)
	botsText, everyText, found := strings.Cut(strings.TrimSpace(text), ":")
	if !found {
		return Ramp{}, wrong
	}
	bots, err := strconv.ParseUint(strings.TrimPrefix(strings.TrimSpace(botsText), "+"), 10, 64)
	if err != nil {
		return Ramp{}, wrong
	}
	every, err := parseDuration(strings.TrimSpace(everyText))
	if err != nil {
		return Ramp{}, wrong
	}
	if bots == 0 || every == 0 {
		return Ramp{}, fmt.Errorf("not a ramp: %s (at least 1 bot, every more than 0 s)", text)
	}
	return Ramp{Bots: int(bots), Every: every}, nil
}

// DefaultDuration is how long the bots play when nothing says (the scenario's default too).
const DefaultDuration = 60 * time.Second

// Schedule is a run's join schedule.
type Schedule struct {
	Count int
	Ramp  *Ramp
	// Without a ramp: how long the bots play once the last one started joining. With a ramp: the longest the whole
	// run may take, from the first join (nil: no limit); the ramp stops where it got to.
	Duration *time.Duration
	// With a ramp: how long the full crowd plays once the last bot started joining.
	Hold time.Duration
}

func (s Schedule) Steps() int {
	if s.Ramp == nil {
		return 1
	}
	return max((s.Count+s.Ramp.Bots-1)/s.Ramp.Bots, 1)
}

// StepOf is the step (from 0) of the bot that is `position`th to join.
func (s Schedule) StepOf(position int) int {
	if s.Ramp == nil {
		return 0
	}
	return position / s.Ramp.Bots
}

// Earliest is the earliest the bot that is `position`th to join may start: its step's start.
func (s Schedule) Earliest(position int) time.Duration {
	if s.Ramp == nil {
		return 0
	}
	return s.Ramp.Every * time.Duration(s.StepOf(position))
}

// Joining is whether a join may still start at `elapsed`: always without a ramp, else until the run's limit.
func (s Schedule) Joining(elapsed time.Duration) bool {
	return s.Ramp == nil || s.Duration == nil || elapsed < *s.Duration
}

// End is when the run ends, given when its last join started (both from the first join).
func (s Schedule) End(lastJoin time.Duration) time.Duration {
	if s.Ramp == nil {
		if s.Duration == nil {
			return lastJoin + DefaultDuration
		}
		return lastJoin + *s.Duration
	}
	held := lastJoin + s.Hold
	if s.Duration == nil {
		return held
	}
	return min(held, *s.Duration)
}

// StepAt is the step under way at `elapsed` (from 1) and how many bots the schedule has brought the crowd to by then.
func (s Schedule) StepAt(elapsed time.Duration) (int, int) {
	if s.Ramp == nil {
		return 1, s.Count
	}
	step := min(int(elapsed.Nanoseconds()/s.Ramp.Every.Nanoseconds()), s.Steps()-1) + 1
	return step, min(step*s.Ramp.Bots, s.Count)
}

// Planned is how long the run takes when every login is instant and nobody holds it up.
func (s Schedule) Planned(gap time.Duration) time.Duration {
	offsets := s.JoinOffsets(gap)
	var last time.Duration
	if len(offsets) > 0 {
		last = offsets[len(offsets)-1]
	}
	return s.End(last)
}

// JoinOffsets is when each bot starts joining, in join order, when logins take no time: a bot starts at its step's
// start or the gap after the one before, whichever is later. Bots past the run's limit are left out.
func (s Schedule) JoinOffsets(gap time.Duration) []time.Duration {
	offsets := make([]time.Duration, 0, s.Count)
	for position := range s.Count {
		var afterGap time.Duration
		if len(offsets) > 0 {
			afterGap = offsets[len(offsets)-1] + gap
		}
		at := max(s.Earliest(position), afterGap)
		if !s.Joining(at) {
			break
		}
		offsets = append(offsets, at)
	}
	return offsets
}

// JoinOrder is the order a ramp's bots join in: a scenario's or a crowd's groups interleaved by their share, so every
// step is the crowd in small (a mix is already interleaved, and keeps its order). Plan indices.
func JoinOrder(entries []jsonv.Value) []int {
	type groupKey struct {
		value uint64
		set   bool
	}
	groupOf := func(entry jsonv.Value) groupKey {
		value, ok := jsonv.AsU64(jsonv.Get(entry, "group"))
		return groupKey{value: value, set: ok}
	}
	sizes := map[groupKey]int{}
	for _, entry := range entries {
		sizes[groupOf(entry)]++
	}
	seen := map[groupKey]int{}
	type keyed struct {
		key   float64
		index int
	}
	order := make([]keyed, 0, len(entries))
	for index, entry := range entries {
		group := groupOf(entry)
		nth := seen[group]
		order = append(order, keyed{key: (float64(nth) + 0.5) / float64(sizes[group]), index: index})
		seen[group] = nth + 1
	}
	sort.SliceStable(order, func(a, b int) bool {
		if order[a].key != order[b].key {
			return order[a].key < order[b].key
		}
		return order[a].index < order[b].index
	})
	out := make([]int, len(order))
	for position, entry := range order {
		out[position] = entry.index
	}
	return out
}
