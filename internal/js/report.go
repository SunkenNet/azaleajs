package js

import (
	"math"
	"slices"
	"strings"
	"time"

	"azaleajs/internal/js/jsonv"
)

const examplesKept = 5

type timing struct {
	count uint64
	total float64
	max   float64
	min   float64
}

type problemExample struct {
	bot    string
	detail string
}

type problem struct {
	count    uint64
	examples []problemExample
}

type entry[T any] struct {
	name  string
	value T
}

// named keeps values by name in the order the names were first given (as a JS Map keeps them).
type named[T any] []entry[T]

// at is the value of name, added as initial when it is new.
func (n *named[T]) at(name string, initial T) *T {
	for index := range *n {
		if (*n)[index].name == name {
			return &(*n)[index].value
		}
	}
	*n = append(*n, entry[T]{name, initial})
	return &(*n)[len(*n)-1].value
}

func (n named[T]) get(name string) (T, bool) {
	for _, entry := range n {
		if entry.name == name {
			return entry.value, true
		}
	}
	var zero T
	return zero, false
}

func (n named[T]) sortedNames() []string {
	names := make([]string, len(n))
	for index, entry := range n {
		names[index] = entry.name
	}
	slices.Sort(names)
	return names
}

// reservedSections are the report's own keys, which a section may not replace (`totals`, `ramp` and `curve` are the
// run's).
var reservedSections = []string{
	"scenario", "startedAt", "seconds", "passed", "counters", "timings", "problems", "bots", "totals", "ramp", "curve",
	"sprint",
}

// Report is the run report: what every bot added (counters, timings, problems) and how each bot ended, as JSON (the
// report file, `--json`) and as the summary table printed at the end of a run. Counters, timings and problems keep
// the order they were first added (as a JS Map keeps them).
type Report struct {
	Scenario         string
	StartedAtMillis  int64
	FinishedAtMillis int64
	counters         named[float64]
	timings          named[timing]
	problems         named[problem]
	bots             []jsonv.Value
	sections         named[jsonv.Value]
}

func nowMillis() int64 {
	return time.Now().UnixMilli()
}

func NewReport(scenario string) *Report {
	return &Report{Scenario: scenario, StartedAtMillis: nowMillis()}
}

// IsoTime is `new Date(millis).toISOString()`.
func IsoTime(millis int64) string {
	return time.UnixMilli(millis).UTC().Format("2006-01-02T15:04:05.000Z")
}

func pad(text string, width int) string {
	length := len([]rune(text))
	if length >= width {
		return text
	}
	return text + strings.Repeat(" ", width-length)
}

// SetSection sets a section of the report (a key beside `counters`); a name the report has already is not taken.
func (r *Report) SetSection(name string, value jsonv.Value) {
	if !slices.Contains(reservedSections, name) {
		*r.sections.at(name, nil) = value
	}
}

func (r *Report) Count(name string, amount float64) {
	*r.counters.at(name, 0) += amount
}

func (r *Report) Counter(name string) float64 {
	value, _ := r.counters.get(name)
	return value
}

func (r *Report) Time(name string, millis float64) {
	entry := r.timings.at(name, timing{min: 9007199254740991})
	entry.count++
	entry.total += millis
	entry.max = math.Max(entry.max, millis)
	entry.min = math.Min(entry.min, millis)
}

func (r *Report) Problem(kind, bot, detail string) {
	entry := r.problems.at(kind, problem{})
	entry.count++
	if len(entry.examples) < examplesKept {
		entry.examples = append(entry.examples, problemExample{bot: bot, detail: detail})
	}
}

func (r *Report) ClearProblems() {
	r.problems = nil
}

func (r *Report) AddBot(summary jsonv.Value) {
	r.bots = append(r.bots, summary)
}

// Failures are the problems the scenario does not allow, as `[{ kind, count, examples }]`.
func (r *Report) Failures(allow []string) []jsonv.Value {
	failing := []jsonv.Value{}
	for _, entry := range r.problems {
		if !slices.Contains(allow, entry.name) {
			failing = append(failing, jsonv.Obj(
				"kind", entry.name,
				"count", jsonv.Uint(entry.value.count),
				"examples", examplesJSON(entry.value),
			))
		}
	}
	return failing
}

func (r *Report) ProblemCountOf(kind string) uint64 {
	entry, _ := r.problems.get(kind)
	return entry.count
}

func (r *Report) Finish() {
	r.FinishedAtMillis = nowMillis()
}

// roundHalfAway is f64::round: halves away from zero.
func roundHalfAway(value float64) float64 {
	return math.Round(value)
}

func (r *Report) ToJSON(allow []string) *jsonv.Object {
	counters := jsonv.NewObject()
	for _, counter := range r.counters {
		counters.Set(counter.name, jsonv.JSNumber(counter.value))
	}
	timings := jsonv.NewObject()
	for _, entry := range r.timings {
		timings.Set(entry.name, jsonv.Obj(
			"count", jsonv.Uint(entry.value.count),
			"avgMillis", jsonv.JSNumber(roundHalfAway(entry.value.total/float64(entry.value.count))),
			"minMillis", jsonv.JSNumber(entry.value.min),
			"maxMillis", jsonv.JSNumber(entry.value.max),
		))
	}
	problems := jsonv.NewObject()
	for _, entry := range r.problems {
		problems.Set(entry.name, jsonv.Obj("count", jsonv.Uint(entry.value.count), "examples", examplesJSON(entry.value)))
	}
	finished := r.FinishedAtMillis
	if finished == 0 {
		finished = nowMillis()
	}
	out := jsonv.Obj(
		"scenario", r.Scenario,
		"startedAt", IsoTime(r.StartedAtMillis),
		"seconds", jsonv.Int(int64(roundHalfAway(float64(finished-r.StartedAtMillis)/1000))),
		"passed", len(r.Failures(allow)) == 0,
		"counters", counters,
		"timings", timings,
		"problems", problems,
		"bots", slices.Clone(r.bots),
	)
	for _, section := range r.sections {
		out.Set(section.name, section.value)
	}
	return out
}

// summaryText is how the summary prints a value: a string as is, null as `undefined`, anything else as JSON.
func summaryText(value jsonv.Value) string {
	switch typed := value.(type) {
	case string:
		return typed
	case nil:
		return "undefined"
	default:
		return jsonv.Marshal(typed)
	}
}

func (r *Report) Summary(allow []string) string {
	report := r.ToJSON(allow)
	var lines []string
	passed, _ := jsonv.AsBool(jsonv.Get(report, "passed"))
	verdict := "FAILED"
	if passed {
		verdict = "PASSED"
	}
	lines = append(lines, "scenario "+r.Scenario+": "+verdict+" after "+jsonv.Marshal(jsonv.Get(report, "seconds"))+" s")
	lines = append(lines, "")
	lines = append(lines, "  bot                archetype      joined  actions  errors  ended")
	for _, bot := range r.bots {
		joined := "no"
		if flag, _ := jsonv.AsBool(jsonv.Get(bot, "joined")); flag {
			joined = "yes"
		}
		lines = append(lines, "  "+pad(summaryText(jsonv.Get(bot, "name")), 18)+" "+
			pad(summaryText(jsonv.Get(bot, "archetype")), 14)+" "+
			pad(joined, 7)+" "+
			pad(summaryText(jsonv.Get(bot, "actions")), 8)+" "+
			pad(summaryText(jsonv.Get(bot, "errors")), 7)+" "+
			summaryText(jsonv.Get(bot, "ended")))
	}
	if len(r.counters) > 0 {
		lines = append(lines, "", "  counters")
		counters := jsonv.Get(report, "counters")
		for _, name := range r.counters.sortedNames() {
			lines = append(lines, "    "+pad(name, 32)+" "+jsonv.Marshal(jsonv.Get(counters, name)))
		}
	}
	if len(r.timings) > 0 {
		lines = append(lines, "", "  timings (avg / min / max ms)")
		timings := jsonv.Get(report, "timings")
		for _, name := range r.timings.sortedNames() {
			entry := jsonv.Get(timings, name)
			lines = append(lines, "    "+pad(name, 32)+" "+jsonv.Marshal(jsonv.Get(entry, "avgMillis"))+" / "+
				jsonv.Marshal(jsonv.Get(entry, "minMillis"))+" / "+jsonv.Marshal(jsonv.Get(entry, "maxMillis"))+
				"  ("+jsonv.Marshal(jsonv.Get(entry, "count"))+")")
		}
	}
	if len(r.problems) > 0 {
		lines = append(lines, "", "  problems")
		for _, kind := range r.problems.sortedNames() {
			entry, _ := r.problems.get(kind)
			allowed := ""
			if slices.Contains(allow, kind) {
				allowed = " (allowed)"
			}
			lines = append(lines, "    "+kind+" x"+jsonv.Uint(entry.count).String()+allowed)
			for _, example := range entry.examples {
				lines = append(lines, "      "+example.bot+": "+example.detail)
			}
		}
	}
	return strings.Join(lines, "\n")
}

func examplesJSON(entry problem) []jsonv.Value {
	out := make([]jsonv.Value, 0, len(entry.examples))
	for _, example := range entry.examples {
		out = append(out, jsonv.Obj("bot", example.bot, "detail", example.detail))
	}
	return out
}
