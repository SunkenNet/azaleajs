package highlight

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"azaleajs/internal/js/jsonv"
)

func helpFlags() []Flag {
	return []Flag{
		{Long: "help", Short: 'h', Help: "Print help"},
		{Long: "version", Short: 'V', Help: "Print version"},
	}
}

func testCommands() []CommandInfo {
	run := CommandInfo{
		Name:  "run",
		About: "Run bots: a scenario, an archetype crowd, a mix, or a script.",
		Flags: append([]Flag{
			{Long: "edition", Help: "Which edition", TakesValue: true, Values: []string{"java", "bedrock"}},
			{Long: "server", Help: "The server", TakesValue: true},
			{Long: "auth", Help: "How the bots sign in", TakesValue: true, Values: []string{"offline", "microsoft"}},
			{Long: "mix", Help: "Archetypes and their weights", TakesValue: true},
			{Long: "count", Short: 'n', Help: "How many bots", TakesValue: true},
			{Long: "threads", Help: "Worker threads", TakesValue: true},
			{Long: "duration", Help: "How long the bots play", TakesValue: true},
			{Long: "ramp", Help: "More bots every so long", TakesValue: true},
			{Long: "hold", Help: "How long the full crowd plays", TakesValue: true},
			{Long: "join-rate", Help: "Logins a second [default: the scenario's join gap, else 10]", TakesValue: true},
			{Long: "option", Short: 'o', Help: "A script option", TakesValue: true},
			{Long: "quiet", Help: "Less output"},
		}, helpFlags()...),
	}
	mcp := CommandInfo{
		Name:  "mcp",
		About: "An MCP server over stdio.",
		Flags: helpFlags(),
		Subcommands: []CommandInfo{
			{Name: "install", About: "Register it with your agents.", Flags: helpFlags()},
			{Name: "uninstall", About: "Unregister it.", Flags: helpFlags()},
		},
	}
	assets := CommandInfo{
		Name:  "assets",
		About: "Client assets for the renderer.",
		Flags: helpFlags(),
		Subcommands: []CommandInfo{{Name: "fetch", About: "Download the client jar.", Flags: append([]Flag{
			{Long: "version", Help: "Which version", TakesValue: true},
			{Long: "dest", Help: "Where to", TakesValue: true},
		}, helpFlags()...)}},
	}
	return []CommandInfo{
		run,
		{Name: "list", About: "List the archetypes and scenarios.", Flags: helpFlags()},
		mcp,
		{Name: "mcp-bridge", About: "Connect stdio to the MCP port.", Flags: helpFlags()},
		{Name: "drive", About: "One bot driven over a loopback channel.", Flags: helpFlags()},
		{Name: "types", About: "Print the TypeScript types.", Flags: append([]Flag{
			{Long: "output", Short: 'o', Help: "Where to write them", TakesValue: true},
		}, helpFlags()...)},
		assets,
		{Name: "update", About: "Replace this binary with the latest release.", Flags: helpFlags()},
	}
}

func testModel(t *testing.T) Model {
	t.Helper()
	model := NewModel(testCommands())
	catalog, err := jsonv.Parse(`{
		"archetypes": [
			{ "id": "wanderer", "description": "walks about" },
			{ "id": "miner", "description": "digs" },
			{ "id": "mixer", "description": "" }
		],
		"scenarios": [{ "name": "smoke", "bots": 3, "description": "a quick look" }]
	}`)
	if err != nil {
		t.Fatal(err)
	}
	model.SetCatalog(catalog)
	return model
}

type textKind struct {
	text string
	kind Kind
}

func kinds(t *testing.T, line string) []textKind {
	t.Helper()
	model := testModel(t)
	var out []textKind
	for _, piece := range model.Highlight(line) {
		out = append(out, textKind{line[piece.Start:piece.End], piece.Kind})
	}
	return out
}

func texts(t *testing.T, line string) []string {
	t.Helper()
	model := testModel(t)
	out := []string{}
	for _, candidate := range model.Complete(line, len(line)).Candidates {
		out = append(out, candidate.Text)
	}
	return out
}

func expectKinds(t *testing.T, line string, want []textKind) {
	t.Helper()
	if got := kinds(t, line); !reflect.DeepEqual(got, want) {
		t.Errorf("%q:\n got %v\nwant %v", line, got, want)
	}
}

func expectTexts(t *testing.T, line string, want []string) {
	t.Helper()
	if got := texts(t, line); !slices.Equal(got, want) {
		t.Errorf("%q: got %q, want %q", line, got, want)
	}
}

func TestWordsKeepQuotesTogetherAndTheirPlaceInTheLine(t *testing.T) {
	line := `run "my file.js" -o say='a b' x\ y`
	words := Words(line)
	var got []string
	for _, word := range words {
		got = append(got, word.Text)
	}
	if want := []string{"run", "my file.js", "-o", "say=a b", "x y"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if text := line[words[1].Start:words[1].End]; text != `"my file.js"` {
		t.Errorf("range of the quoted word: %q", text)
	}
	if !words[1].Quoted || words[0].Quoted {
		t.Error("quoted flags")
	}
	if count := len(Words("  ")); count != 0 {
		t.Errorf("blanks gave %d words", count)
	}
	open := Words("say 'open")
	if last := open[len(open)-1].Text; last != "open" {
		t.Errorf("open quote: %q", last)
	}
}

func TestARunLineIsToldApartPieceByPiece(t *testing.T) {
	expectKinds(t, "run wanderer:3,nope:x --threads 8 --bogus --auth=microsoft -n 5 --duration 10m", []textKind{
		{"run", KindCommand},
		{"wanderer", KindName},
		{":", KindPunct},
		{"3", KindNumber},
		{",", KindPunct},
		{"nope", KindUnknown},
		{":", KindPunct},
		{"x", KindUnknown},
		{"--threads", KindFlag},
		{"8", KindNumber},
		{"--bogus", KindUnknown},
		{"--auth", KindFlag},
		{"=", KindPunct},
		{"microsoft", KindName},
		{"-n", KindFlag},
		{"5", KindNumber},
		{"--duration", KindFlag},
		{"10m", KindNumber},
	})
	expectKinds(t, "run smoke", []textKind{{"run", KindCommand}, {"smoke", KindName}})
	expectKinds(t, "run ./mine.js", []textKind{{"run", KindCommand}, {"./mine.js", KindPath}})
	expectKinds(t, "rnu smoke", []textKind{{"rnu", KindUnknown}, {"smoke", KindPlain}})
	expectKinds(t, "mcp install", []textKind{{"mcp", KindCommand}, {"install", KindCommand}})
	expectKinds(t, "stop 2", []textKind{{"stop", KindCommand}, {"2", KindNumber}})
	expectKinds(t, "run miner --ramp 25:2m", []textKind{
		{"run", KindCommand},
		{"miner", KindName},
		{"--ramp", KindFlag},
		{"25", KindNumber},
		{":", KindPunct},
		{"2m", KindNumber},
	})
}

func TestNamesAreNotMarkedUnknownBeforeTheCatalogueIsIn(t *testing.T) {
	model := NewModel(testCommands())
	pieces := model.Highlight("run wanderer:3")
	if pieces[1].Kind != KindValue {
		t.Errorf("got %v", pieces[1].Kind)
	}
}

func TestCompletionFollowsWhatIsBeingTyped(t *testing.T) {
	expectTexts(t, "ru", []string{"run"})
	if all := texts(t, ""); !slices.Contains(all, "list") || !slices.Contains(all, "stop") {
		t.Errorf("empty line: %q", all)
	}
	expectTexts(t, "run --thr", []string{"--threads"})
	expectTexts(t, "run wan", []string{"wanderer"})
	expectTexts(t, "run s", []string{"smoke"})
	expectTexts(t, "run wanderer:2,mi", []string{"miner", "mixer"})
	expectTexts(t, "run --mix wanderer:2,s", []string{})
	expectTexts(t, "run wanderer:", []string{})
	expectTexts(t, "run --auth m", []string{"microsoft"})
	expectTexts(t, "run --auth=o", []string{"offline"})
	expectTexts(t, "mcp ins", []string{"install"})
	expectTexts(t, "assets ", []string{"fetch"})
	expectTexts(t, "help li", []string{"list"})
	model := testModel(t)
	completion := model.Complete("run wanderer:2,mi", 17)
	if completion.Start != 15 || completion.End != 17 {
		t.Errorf("range %d..%d", completion.Start, completion.End)
	}
	if shared := CommonPrefix(completion.Candidates); shared != "mi" {
		t.Errorf("common prefix %q", shared)
	}
}

func TestTheHintIsTheFlagUnderTheCursorElseTheCommand(t *testing.T) {
	model := testModel(t)
	expect := func(line string, cursor int, prefix string) {
		t.Helper()
		hint, ok := model.Hint(line, cursor)
		if !ok || !strings.HasPrefix(hint, prefix) {
			t.Errorf("%q: got %q (%v), want it to start %q", line, hint, ok, prefix)
		}
	}
	expect("run --join-rate ", 16, "--join-rate: Logins a second")
	expect("run --join-rate 2", 17, "--join-rate:")
	expect("run smoke ", 10, "run: Run bots")
	if hint, ok := model.Hint("nope ", 5); ok {
		t.Errorf("an unknown command got a hint: %q", hint)
	}
}

func TestNumbersAreReadAsRustReadsAnF64(t *testing.T) {
	for _, text := range []string{"1", "+3", "-2.5", ".5", "5.", "1e5", "1E-5", "inf", "-Infinity", "NaN", "007"} {
		if !ParsesAsF64(text) {
			t.Errorf("%q should parse", text)
		}
	}
	for _, text := range []string{"", ".", "+", "e5", "1e", "1e+", "0x10", "1_000", " 1", "1 ", "infx", "--1", "1.2.3"} {
		if ParsesAsF64(text) {
			t.Errorf("%q should not parse", text)
		}
	}
	for text, want := range map[string]bool{"10m": true, "500ms": true, "2h": true, "1.5s": true, "5x": false, "inf": false, "-n": false, "1e5": true} {
		if got := isNumber(text); got != want {
			t.Errorf("isNumber(%q) = %v", text, got)
		}
	}
}
