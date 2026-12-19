package agents

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"azaleajs/internal/cli/jsonc"
	"azaleajs/internal/js/jsonv"
)

func home(t *testing.T) string {
	t.Helper()
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return folder
}

func words() []string {
	return []string{"/opt/azaleajs", "mcp", "--server", "play.example.net"}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestOnlyTheAgentsThatAreHereAreTouched(t *testing.T) {
	folder := home(t)
	found := placesUnder(folder)
	lines, ok := apply(allAgents, found, words(), false, false)
	if !ok || len(lines) != 6 {
		t.Fatal(lines)
	}
	if !strings.HasPrefix(lines[0], "Claude Code: not here (claude is not on PATH)") || !strings.HasPrefix(lines[5], "no agent found") {
		t.Fatal(lines)
	}
	entries, err := os.ReadDir(folder)
	if err != nil || len(entries) != 0 {
		t.Fatal("nothing is made for an agent that is not here", entries, err)
	}
}

func TestTheFileAgentsGetTheirEntryAndLoseItAgain(t *testing.T) {
	found := placesUnder(home(t))
	opencodeFile := filepath.Join(found.opencodeDir, "opencode.jsonc")
	original := "{\n  // mine\n  \"$schema\": \"https://opencode.ai/config.json\"\n}\n"
	writeFile(t, opencodeFile, original)
	if err := os.MkdirAll(found.cursorDir, 0o755); err != nil {
		t.Fatal(err)
	}
	chosen := []agent{opencode, cursor, claudeDesktop}

	lines, ok := apply(chosen, found, words(), false, true)
	if !ok || !slices.ContainsFunc(lines, func(line string) bool { return strings.HasPrefix(line, "opencode: would change ") }) {
		t.Fatal(lines)
	}
	if !slices.Contains(lines, "    +   \"mcp\": {") {
		t.Fatal(lines)
	}
	if readFile(t, opencodeFile) != original {
		t.Fatal("a dry run writes nothing")
	}
	if exists(filepath.Join(found.cursorDir, "mcp.json")) {
		t.Fatal("a dry run made mcp.json")
	}

	lines, ok = apply(chosen, found, words(), false, false)
	if !ok {
		t.Fatal(lines)
	}
	written := readFile(t, opencodeFile)
	if !strings.Contains(written, "// mine") {
		t.Fatal(written)
	}
	parsed, err := jsonc.Parse(written)
	want := jsonv.Obj("type", "local", "command", []jsonv.Value{"/opt/azaleajs", "mcp", "--server", "play.example.net"}, "enabled", true)
	if err != nil || !jsonc.Equal(jsonv.Path(parsed, "mcp", serverName), want) {
		t.Fatal(written, err)
	}
	cursorFile, err := jsonc.Strict(readFile(t, filepath.Join(found.cursorDir, "mcp.json")))
	wantCursor := jsonv.Obj("mcpServers", jsonv.Obj("azaleajs", jsonv.Obj("command", "/opt/azaleajs", "args", []jsonv.Value{"mcp", "--server", "play.example.net"})))
	if err != nil || !jsonc.Equal(cursorFile, wantCursor) {
		t.Fatal(jsonv.Marshal(cursorFile), err)
	}
	if !slices.ContainsFunc(lines, func(line string) bool { return strings.HasPrefix(line, "Claude Desktop: not here") }) {
		t.Fatal(lines)
	}
	if exists(found.desktopDir) {
		t.Fatal("Claude Desktop's folder was made")
	}

	lines, _ = apply(chosen, found, words(), false, false)
	if !strings.HasPrefix(lines[0], "opencode: already registered") || !strings.HasPrefix(lines[1], "Cursor: already") {
		t.Fatal(lines)
	}

	lines, ok = apply(chosen, found, nil, false, false)
	if !ok {
		t.Fatal(lines)
	}
	if got := readFile(t, opencodeFile); got != "{\n  // mine\n  \"$schema\": \"https://opencode.ai/config.json\",\n  \"mcp\": {\n  }\n}\n" {
		t.Fatalf("%q", got)
	}
	lines, _ = apply(chosen, found, nil, false, false)
	if lines[0] != "opencode: not registered" {
		t.Fatal(lines)
	}
}

func TestANamedAgentGetsItsFileAndABrokenFileIsLeftAlone(t *testing.T) {
	found := placesUnder(home(t))
	lines, ok := apply([]agent{claudeDesktop}, found, words(), true, false)
	if !ok || !isFile(filepath.Join(found.desktopDir, "claude_desktop_config.json")) {
		t.Fatal(lines)
	}
	broken := filepath.Join(found.cursorDir, "mcp.json")
	writeFile(t, broken, "{ \"mcpServers\": ")
	lines, ok = apply([]agent{cursor}, found, words(), false, false)
	if ok || !strings.Contains(lines[0], "was left alone") || !strings.Contains(lines[0], "by hand") {
		t.Fatal(lines)
	}
	want := "Cursor: " + broken + " was left alone (it is not JSON, nor JSON with comments: EOF while parsing a value at line 1 column 16); add this to its \"mcpServers\" by hand: \"azaleajs\": {\"command\":\"/opt/azaleajs\",\"args\":[\"mcp\",\"--server\",\"play.example.net\"]}"
	if lines[0] != want {
		t.Fatalf("got  %q\nwant %q", lines[0], want)
	}
	if readFile(t, broken) != "{ \"mcpServers\": " {
		t.Fatal("the broken file was touched")
	}
}

func TestTheAgentsWithACommandAreAskedThroughIt(t *testing.T) {
	found := placesUnder(home(t))
	found.programs["claude"] = "/bin/claude"
	found.programs["codex"] = "/bin/codex"
	add := func(args ...string) step {
		return runStep{program: "/bin/" + args[0], args: args[1:]}
	}
	got := planFor(claude, found, words(), false)
	want := stepsPlan{[]step{add("claude", "mcp", "add", "--scope", "user", "azaleajs", "--", "/opt/azaleajs", "mcp", "--server", "play.example.net")}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%#v", got)
	}
	if got := planFor(claude, found, nil, false); got != (unchangedPlan{"not registered"}) {
		t.Fatalf("%#v", got)
	}
	writeFile(t, found.claudeJSON, `{ "mcpServers": { "azaleajs": { "command": "/opt/azaleajs", "args": ["mcp"] } } }`)
	steps, ok := planFor(claude, found, words(), false).(stepsPlan)
	if !ok || len(steps.steps) != 2 || !reflect.DeepEqual(steps.steps[0], add("claude", "mcp", "remove", "--scope", "user", "azaleajs")) {
		t.Fatalf("%#v", steps)
	}
	writeFile(t, found.claudeJSON, `{ "mcpServers": { "azaleajs": { "type": "stdio", "command": "/opt/azaleajs", "args": ["mcp", "--server", "play.example.net"] } } }`)
	if _, ok := planFor(claude, found, words(), false).(unchangedPlan); !ok {
		t.Fatal("already registered with these arguments")
	}

	writeFile(t, found.codexTOML, "[mcp_servers.azaleajs]\ncommand = \"x\"\n")
	if got := planFor(codex, found, nil, false); !reflect.DeepEqual(got, stepsPlan{[]step{add("codex", "mcp", "remove", "azaleajs")}}) {
		t.Fatalf("%#v", got)
	}
	steps, ok = planFor(codex, found, words(), false).(stepsPlan)
	if !ok || !reflect.DeepEqual(steps.steps[1], add("codex", "mcp", "add", "azaleajs", "--", "/opt/azaleajs", "mcp", "--server", "play.example.net")) {
		t.Fatalf("%#v", steps)
	}
	if got := shown("/bin/claude", []string{"mcp", "add", "a b"}); got != "claude mcp add 'a b'" {
		t.Fatal(got)
	}
}

func TestShownNamesTheProgramByItsStem(t *testing.T) {
	cases := map[string]string{
		"/usr/bin/claude":     "claude",
		"/opt/codex.cmd":      "codex",
		"/opt/.hidden":        ".hidden",
		"/opt/archive.tar.gz": "archive.tar",
		"/":                   "/",
	}
	for program, want := range cases {
		if got := shown(program, nil); got != want {
			t.Errorf("%s: got %s, want %s", program, got, want)
		}
	}
	if got := quoted("it's"); got != `'it'\''s'` {
		t.Error(got)
	}
	if got := quoted(""); got != "''" {
		t.Error(got)
	}
}

func TestDiffKeepsTwoLinesAround(t *testing.T) {
	got := diff("a\nb\nc\nd\ne\n", "a\nb\nc\nx\nd\ne\n")
	want := []string{"  b", "  c", "+ x", "  d", "  e"}
	if !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
	if got := diff("", "{\n}\n"); !reflect.DeepEqual(got, []string{"+ {", "+ }"}) {
		t.Fatal(got)
	}
}
