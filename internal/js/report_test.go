package js

import (
	"strings"
	"testing"

	"azaleajs/internal/js/jsonv"
)

func jsonEqual(t *testing.T, got jsonv.Value, want string, what string) {
	t.Helper()
	if text := jsonv.Marshal(got); text != want {
		t.Errorf("%s: got %s, want %s", what, text, want)
	}
}

func TestSectionsSitBesideTheCounters(t *testing.T) {
	report := NewReport("survival")
	report.Count("joins", 1)
	report.SetSection("facets", jsonv.Obj("story", jsonv.Obj("attempted", jsonv.Int(3))))
	report.SetSection("facets", jsonv.Obj("story", jsonv.Obj("attempted", jsonv.Int(4))))
	report.SetSection("counters", "not taken")
	json := report.ToJSON(nil)
	jsonEqual(t, jsonv.Path(json, "facets", "story", "attempted"), "4", "set again, replaced")
	jsonEqual(t, jsonv.Path(json, "counters", "joins"), "1", "a section does not replace the report's own keys")
}

func TestIsoTimes(t *testing.T) {
	if got := IsoTime(0); got != "1970-01-01T00:00:00.000Z" {
		t.Error(got)
	}
	if got := IsoTime(1_750_000_000_123); got != "2025-06-15T15:06:40.123Z" {
		t.Error(got)
	}
}

func smokeReport() *Report {
	report := NewReport("smoke")
	report.StartedAtMillis = 1_750_000_000_000
	report.FinishedAtMillis = 1_750_000_061_499
	report.Count("joins", 1)
	report.Count("joins", 2)
	report.Count("miner.blocks-travelled", 12.5)
	report.Time("join", 120)
	report.Time("join", 81)
	for index := range 7 {
		report.Problem("kick", "bot_"+string(rune('0'+index)), "kicked: Flying is not enabled")
	}
	report.Problem("raw-minimessage", "bot_8", "chat: <red>hi</red>")
	report.AddBot(jsonv.Obj("name", "bot_0", "archetype", "wanderer", "joined", true, "actions", jsonv.Int(4),
		"errors", jsonv.Int(0), "ended", "online"))
	report.AddBot(jsonv.Obj("name", "bot_1", "archetype", "miner", "joined", false, "actions", jsonv.Int(0),
		"errors", jsonv.Int(1), "ended", "never joined"))
	return report
}

func TestJSONAndSummary(t *testing.T) {
	report := smokeReport()
	allow := []string{"kick"}
	json := report.ToJSON(allow)
	jsonEqual(t, jsonv.Get(json, "scenario"), `"smoke"`, "scenario")
	jsonEqual(t, jsonv.Get(json, "startedAt"), `"2025-06-15T15:06:40.000Z"`, "startedAt")
	jsonEqual(t, jsonv.Get(json, "seconds"), "61", "seconds")
	jsonEqual(t, jsonv.Get(json, "passed"), "false", "raw-minimessage is not allowed")
	jsonEqual(t, jsonv.Path(json, "counters", "joins"), "3", "joins")
	jsonEqual(t, jsonv.Path(json, "counters", "miner.blocks-travelled"), "12.5", "travelled")
	jsonEqual(t, jsonv.Path(json, "timings", "join"), `{"count":2,"avgMillis":101,"minMillis":81,"maxMillis":120}`,
		"timings")
	jsonEqual(t, jsonv.Path(json, "problems", "kick", "count"), "7", "kicks")
	examples, _ := jsonv.AsArray(jsonv.Path(json, "problems", "kick", "examples"))
	if len(examples) != 5 {
		t.Errorf("examples kept: %d", len(examples))
	}
	if failures := report.Failures(allow); len(failures) != 1 {
		t.Errorf("failures: %v", failures)
	}
	summary := report.Summary(allow)
	for _, want := range []string{
		"    kick x7 (allowed)\n      bot_0: kicked: Flying is not enabled",
		"  bot_1              miner          no      0        1       never joined",
	} {
		if !strings.Contains(summary, want) {
			t.Errorf("summary lacks %q:\n%s", want, summary)
		}
	}
	if !strings.HasPrefix(summary, "scenario smoke: FAILED after 61 s\n") {
		t.Errorf("summary:\n%s", summary)
	}
	report.ClearProblems()
	jsonEqual(t, jsonv.Get(report.ToJSON(allow), "passed"), "true", "passed once the problems are gone")
}

// The report's JSON byte for byte as the Rust build writes it (serde_json, keys in insertion order), compact and
// pretty.
func TestReportJSONGolden(t *testing.T) {
	report := smokeReport()
	report.SetSection("facets", jsonv.Obj("story", jsonv.Obj("attempted", jsonv.Int(3), "rate", jsonv.Float(0.5))))
	json := report.ToJSON([]string{"kick"})
	compact := `{"scenario":"smoke","startedAt":"2025-06-15T15:06:40.000Z","seconds":61,"passed":false,` +
		`"counters":{"joins":3,"miner.blocks-travelled":12.5},` +
		`"timings":{"join":{"count":2,"avgMillis":101,"minMillis":81,"maxMillis":120}},` +
		`"problems":{"kick":{"count":7,"examples":[` +
		`{"bot":"bot_0","detail":"kicked: Flying is not enabled"},{"bot":"bot_1","detail":"kicked: Flying is not enabled"},` +
		`{"bot":"bot_2","detail":"kicked: Flying is not enabled"},{"bot":"bot_3","detail":"kicked: Flying is not enabled"},` +
		`{"bot":"bot_4","detail":"kicked: Flying is not enabled"}]},` +
		`"raw-minimessage":{"count":1,"examples":[{"bot":"bot_8","detail":"chat: <red>hi</red>"}]}},` +
		`"bots":[{"name":"bot_0","archetype":"wanderer","joined":true,"actions":4,"errors":0,"ended":"online"},` +
		`{"name":"bot_1","archetype":"miner","joined":false,"actions":0,"errors":1,"ended":"never joined"}],` +
		`"facets":{"story":{"attempted":3,"rate":0.5}}}`
	if got := jsonv.Marshal(json); got != compact {
		t.Errorf("compact:\n got %s\nwant %s", got, compact)
	}
	pretty := jsonv.MarshalPretty(jsonv.Obj("timings", jsonv.Path(json, "timings"), "empty", jsonv.NewObject(),
		"none", []jsonv.Value{}, "list", []jsonv.Value{jsonv.Int(1), "two"}))
	wantPretty := "{\n  \"timings\": {\n    \"join\": {\n      \"count\": 2,\n      \"avgMillis\": 101,\n" +
		"      \"minMillis\": 81,\n      \"maxMillis\": 120\n    }\n  },\n  \"empty\": {},\n  \"none\": [],\n" +
		"  \"list\": [\n    1,\n    \"two\"\n  ]\n}"
	if pretty != wantPretty {
		t.Errorf("pretty:\n%s\nwant\n%s", pretty, wantPretty)
	}
}
