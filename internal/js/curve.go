package js

import (
	"math"
	"strconv"
	"strings"
	"time"

	"azaleajs/internal/js/jsonv"
)

// The run's curve: one sample of how the server and the client held up every interval (`--curve-every`, 5 s), for
// the report (`curve`) and the CSV written beside it. Every number of a sample is for its own interval, except the
// gauges `online` and `rss_mb`.
//
// `client_behind` marks a sample where the client itself fell behind: there a slow server may be a slow client.
//
// In a sprinted run the intervals and `t` are virtual time (the run's clock), `wall_s` is the wall time at the end of
// each, `tps` is the tick rate achieved, and `client_behind` is never set.

// DefaultCurveEvery is how often a sample is taken when nothing says.
const DefaultCurveEvery = 5 * time.Second

// Sample is one interval of the curve.
type Sample struct {
	// T is the seconds from the run's first join to the end of the interval.
	T float64
	// Step is the ramp's step under way (from 1; 1 without a ramp).
	Step int
	// Target is the bots the schedule has brought the crowd to by now.
	Target int
	// Started is the bots the run has started joining so far.
	Started int
	// Online is the bots in the world at the end of the interval.
	Online       uint64
	TPS          *float64
	RTTP50Ms     *float64
	RTTP99Ms     *float64
	AckP50Ms     *float64
	AckP99Ms     *float64
	Logins       int
	LoginP99Ms   *uint64
	KicksTimeout uint64
	// KicksRefused: the server refused the login: full, throttled.
	KicksRefused uint64
	KicksOther   uint64
	// FailedConnects are connections that failed before the server said anything.
	FailedConnects uint64
	// Disconnects are every disconnect, kicks included.
	Disconnects     uint64
	Deaths          uint64
	ClientTickP99Ms *float64
	TicksGivenUp    uint64
	ClientBehind    bool
	// CPUPercent is this process's CPU over the interval, in percent of one core.
	CPUPercent float64
	RSSMB      uint64
	// WallS (a sprinted run) is the wall seconds from the first join to the end of the interval.
	WallS *float64
}

// CurveColumns are the CSV's columns, in order (the fields of Sample).
var CurveColumns = []string{
	"t", "step", "target", "started", "online", "tps", "rtt_p50_ms", "rtt_p99_ms", "ack_p50_ms", "ack_p99_ms",
	"logins", "login_p99_ms", "kicks_timeout", "kicks_refused", "kicks_other", "failed_connects", "disconnects",
	"deaths", "client_tick_p99_ms", "ticks_given_up", "client_behind", "cpu_percent", "rss_mb",
}

func round2(value float64) float64 {
	return math.Round(value*100) / 100
}

func roundOption(value *float64) *float64 {
	if value == nil {
		return nil
	}
	rounded := round2(*value)
	return &rounded
}

// SampleOf is a sample from an interval: elapsed from the first join, the bots started so far, the gauges now.
func SampleOf(schedule Schedule, elapsed time.Duration, started int, online, rssMB uint64, interval Interval) Sample {
	step, target := schedule.StepAt(elapsed)
	sample := Sample{
		T:               math.Round(elapsed.Seconds()*10) / 10,
		Step:            step,
		Target:          target,
		Started:         started,
		Online:          online,
		TPS:             roundOption(interval.TPS),
		RTTP50Ms:        roundOption(interval.RTTP50Ms),
		RTTP99Ms:        roundOption(interval.RTTP99Ms),
		AckP50Ms:        roundOption(interval.AckP50Ms),
		AckP99Ms:        roundOption(interval.AckP99Ms),
		Logins:          interval.Login.Samples,
		KicksTimeout:    interval.Delta("kicks_timeout"),
		KicksRefused:    interval.Delta("kicks_refused"),
		KicksOther:      interval.Delta("kicks_other"),
		FailedConnects:  interval.Delta("failed_connect"),
		Disconnects:     interval.Delta("disconnects"),
		Deaths:          interval.Delta("deaths"),
		ClientTickP99Ms: roundOption(interval.TickP99Ms),
		TicksGivenUp:    interval.Delta("ticks_given_up"),
		ClientBehind:    interval.ClientBehind,
		CPUPercent:      math.Round(interval.CPUPercent),
		RSSMB:           rssMB,
	}
	if interval.Login.Samples > 0 {
		p99 := interval.Login.P99Ms
		sample.LoginP99Ms = &p99
	}
	return sample
}

func optionalFloat(value *float64) jsonv.Value {
	if value == nil {
		return nil
	}
	return jsonv.Float(*value)
}

// JSON is the sample as serde writes it: the CSV's names, f64 fields with a fraction, wall_s only when sprinted.
func (s Sample) JSON() *jsonv.Object {
	var loginP99 jsonv.Value
	if s.LoginP99Ms != nil {
		loginP99 = jsonv.Uint(*s.LoginP99Ms)
	}
	out := jsonv.Obj(
		"t", jsonv.Float(s.T),
		"step", jsonv.Int(int64(s.Step)),
		"target", jsonv.Int(int64(s.Target)),
		"started", jsonv.Int(int64(s.Started)),
		"online", jsonv.Uint(s.Online),
		"tps", optionalFloat(s.TPS),
		"rtt_p50_ms", optionalFloat(s.RTTP50Ms),
		"rtt_p99_ms", optionalFloat(s.RTTP99Ms),
		"ack_p50_ms", optionalFloat(s.AckP50Ms),
		"ack_p99_ms", optionalFloat(s.AckP99Ms),
		"logins", jsonv.Int(int64(s.Logins)),
		"login_p99_ms", loginP99,
		"kicks_timeout", jsonv.Uint(s.KicksTimeout),
		"kicks_refused", jsonv.Uint(s.KicksRefused),
		"kicks_other", jsonv.Uint(s.KicksOther),
		"failed_connects", jsonv.Uint(s.FailedConnects),
		"disconnects", jsonv.Uint(s.Disconnects),
		"deaths", jsonv.Uint(s.Deaths),
		"client_tick_p99_ms", optionalFloat(s.ClientTickP99Ms),
		"ticks_given_up", jsonv.Uint(s.TicksGivenUp),
		"client_behind", s.ClientBehind,
		"cpu_percent", jsonv.Float(s.CPUPercent),
		"rss_mb", jsonv.Uint(s.RSSMB),
	)
	if s.WallS != nil {
		out.Set("wall_s", jsonv.Float(*s.WallS))
	}
	return out
}

// displayFloat is Rust's f64 Display: the shortest decimal that reads back, never an exponent.
func displayFloat(value float64) string {
	switch {
	case math.IsNaN(value):
		return "NaN"
	case math.IsInf(value, 1):
		return "inf"
	case math.IsInf(value, -1):
		return "-inf"
	}
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func floatCell(value *float64) string {
	if value == nil {
		return ""
	}
	return displayFloat(*value)
}

// row is the CSV row: a number as is, nothing measured as an empty cell, the flag as 0 or 1.
func (s Sample) row() string {
	loginP99 := ""
	if s.LoginP99Ms != nil {
		loginP99 = strconv.FormatUint(*s.LoginP99Ms, 10)
	}
	behind := "0"
	if s.ClientBehind {
		behind = "1"
	}
	return strings.Join([]string{
		displayFloat(s.T),
		strconv.Itoa(s.Step),
		strconv.Itoa(s.Target),
		strconv.Itoa(s.Started),
		strconv.FormatUint(s.Online, 10),
		floatCell(s.TPS),
		floatCell(s.RTTP50Ms),
		floatCell(s.RTTP99Ms),
		floatCell(s.AckP50Ms),
		floatCell(s.AckP99Ms),
		strconv.Itoa(s.Logins),
		loginP99,
		strconv.FormatUint(s.KicksTimeout, 10),
		strconv.FormatUint(s.KicksRefused, 10),
		strconv.FormatUint(s.KicksOther, 10),
		strconv.FormatUint(s.FailedConnects, 10),
		strconv.FormatUint(s.Disconnects, 10),
		strconv.FormatUint(s.Deaths, 10),
		floatCell(s.ClientTickP99Ms),
		strconv.FormatUint(s.TicksGivenUp, 10),
		behind,
		displayFloat(s.CPUPercent),
		strconv.FormatUint(s.RSSMB, 10),
	}, ",")
}

// CurveCSV is the curve as CSV: the header, then a row per sample; a sprinted run's has wall_s last.
func CurveCSV(samples []Sample) string {
	sprinted := false
	for _, sample := range samples {
		if sample.WallS != nil {
			sprinted = true
		}
	}
	var out strings.Builder
	out.WriteString(strings.Join(CurveColumns, ","))
	if sprinted {
		out.WriteString(",wall_s")
	}
	out.WriteByte('\n')
	for _, sample := range samples {
		out.WriteString(sample.row())
		if sprinted {
			out.WriteByte(',')
			out.WriteString(floatCell(sample.WallS))
		}
		out.WriteByte('\n')
	}
	return out.String()
}

// CurveJSON is the report's `curve`.
func CurveJSON(samples []Sample) []jsonv.Value {
	out := make([]jsonv.Value, len(samples))
	for index, sample := range samples {
		out[index] = sample.JSON()
	}
	return out
}

// Curve takes the samples as a run goes: Due says when, Sample takes one.
type Curve struct {
	every   time.Duration
	clock   RunClock
	last    Reading
	lastAt  time.Duration
	next    time.Duration
	Samples []Sample
}

// NewCurve is a curve on the run's clock (from its first join), a sample every `every` (zero: none).
func NewCurve(stats Stats, every time.Duration, clock RunClock) *Curve {
	return &Curve{every: every, clock: clock, last: stats.Reading(), next: every}
}

func (c *Curve) Due() bool {
	return c.every != 0 && c.clock.Elapsed() >= c.next
}

// Sample takes the sample of the interval since the last one.
func (c *Curve) Sample(stats Stats, schedule Schedule, started int) {
	now := stats.Reading()
	interval := stats.Interval(c.last, now)
	elapsed := c.clock.Elapsed()
	sample := SampleOf(schedule, elapsed, started, now.Get("online"), stats.RSSMB(), interval)
	if c.clock.IsVirtual() {
		wall := math.Round(c.clock.WallElapsed().Seconds()*10) / 10
		sample.WallS = &wall
	}
	c.Samples = append(c.Samples, sample)
	c.last = now
	c.lastAt = elapsed
	for c.next <= elapsed {
		c.next += c.every
	}
}

// Finish takes the last, shorter interval when the run ends (at least a second of it).
func (c *Curve) Finish(stats Stats, schedule Schedule, started int) {
	if c.every != 0 && c.clock.Elapsed()-c.lastAt >= time.Second {
		c.Sample(stats, schedule, started)
	}
}
