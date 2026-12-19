package shell

import (
	"bufio"
	"bytes"
	"reflect"
	"strings"
	"testing"
	"time"

	"azaleajs/internal/cli/highlight"
)

func TestChildLinesLoseTheirEscapesAndKeepTheLastRedraw(t *testing.T) {
	cases := map[string]string{
		"\x1b[1;32mok\x1b[0m done\r\n": "ok done",
		"10%\r50%\r100%\n":             "100%",
		"a\tb\x07\n":                   "a    b",
		"\x1b]0;title\x07text\n":       "text",
		"bad \xe2\x82 byte\n":          "bad \uFFFD byte",
		"two \xff\xfe\n":               "two \uFFFD\uFFFD",
	}
	for input, want := range cases {
		if got := clean([]byte(input)); got != want {
			t.Errorf("clean(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestRowsBreakWhereTheWidthRunsOutAndKeepTheirStyles(t *testing.T) {
	red := fg(colorRed)
	rows := wrap([]span{{text: "abcd"}, {text: "efgh", style: red}}, 6)
	if len(rows) != 2 {
		t.Fatalf("got %d rows", len(rows))
	}
	if rows[0].String() != "abcdef" || rows[1].String() != "gh" {
		t.Errorf("rows %q, %q", rows[0].String(), rows[1].String())
	}
	if rows[1][0].style != red {
		t.Errorf("style %v", rows[1][0].style)
	}
	if count := len(wrap(nil, 10)); count != 1 {
		t.Errorf("nothing wrapped to %d rows", count)
	}
	wide := wrap([]span{{text: "ab日本"}}, 3)
	if len(wide) != 3 || wide[0].String() != "ab" || wide[1].String() != "日" {
		t.Errorf("wide rows %v", wide)
	}
}

func TestLongTextIsCutToTheWidthWithAnEllipsis(t *testing.T) {
	if got := truncated("short", 10); got != "short" {
		t.Errorf("got %q", got)
	}
	if got := truncated("a long line", 6); got != "a lon…" {
		t.Errorf("got %q", got)
	}
	if got := clock(75 * time.Second); got != "1:15" {
		t.Errorf("got %q", got)
	}
	if got := clock(3723 * time.Second); got != "1:02:03" {
		t.Errorf("got %q", got)
	}
}

func TestWidths(t *testing.T) {
	for text, want := range map[string]int{"abc": 3, "日本": 4, "e\u0301": 1, "› ": 2, "●": 1, "…": 1, "\x1b": 0, "😀": 2, "ｶ": 1, "Ａ": 2} {
		if got := textWidth(text); got != want {
			t.Errorf("width of %q = %d, want %d", text, got, want)
		}
	}
}

func keys(data string) []key {
	events, rest := decode([]byte(data), true)
	if len(rest) > 0 {
		return nil
	}
	var out []key
	for _, event := range events {
		out = append(out, event.key)
	}
	return out
}

func TestTheTerminalsBytesBecomeKeys(t *testing.T) {
	cases := map[string][]key{
		"aé":           {{code: keyChar, char: 'a'}, {code: keyChar, char: 'é'}},
		"\r\t\x7f":     {{code: keyEnter}, {code: keyTab}, {code: keyBackspace}},
		"\x03\x04":     {{code: keyChar, char: 'c', ctrl: true}, {code: keyChar, char: 'd', ctrl: true}},
		"\x1b[Z":       {{code: keyBackTab, shift: true}},
		"\x1b[A\x1bOB": {{code: keyUp}, {code: keyDown}},
		"\x1b[1;5D":    {{code: keyLeft, ctrl: true}},
		"\x1b[1;2A":    {{code: keyUp, shift: true}},
		"\x1b[3~\x1b[5~\x1b[6~\x1b[H\x1b[4~": {
			{code: keyDelete}, {code: keyPageUp}, {code: keyPageDown}, {code: keyHome}, {code: keyEnd},
		},
		"\x1bb\x1bf\x1b\x7f": {{code: keyChar, char: 'b', alt: true}, {code: keyChar, char: 'f', alt: true}, {code: keyBackspace, alt: true}},
		"\x1b":               {{code: keyEsc}},
		"X":                  {{code: keyChar, char: 'X', shift: true}},
	}
	for input, want := range cases {
		if got := keys(input); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %+v, want %+v", input, got, want)
		}
	}
}

func TestSequencesCutShortWaitForTheRest(t *testing.T) {
	events, rest := decode([]byte("a\x1b["), false)
	if len(events) != 1 || string(rest) != "\x1b[" {
		t.Fatalf("got %v, rest %q", events, rest)
	}
	events, rest = decode([]byte("\xe6\x97"), false)
	if len(events) != 0 || len(rest) != 2 {
		t.Fatalf("half a character: %v, rest %q", events, rest)
	}
	events, rest = decode([]byte("\x1b[200~one\r\ntwo"), true)
	if len(events) != 0 || len(rest) == 0 {
		t.Fatalf("a paste not yet ended: %v", events)
	}
	events, rest = decode(append(rest, "\x1b[201~x"...), false)
	if len(rest) != 0 || len(events) != 2 || !events[0].isPaste || events[0].paste != "one\r\ntwo" || events[1].key.char != 'x' {
		t.Fatalf("got %+v, rest %q", events, rest)
	}
}

func commands() []highlight.CommandInfo {
	help := highlight.Flag{Long: "help", Short: 'h', Help: "Print help"}
	return []highlight.CommandInfo{
		{Name: "run", About: "Run bots.", Flags: []highlight.Flag{
			{Long: "threads", Help: "Worker threads", TakesValue: true},
			{Long: "thrash", Help: "Not a real flag"},
			help,
		}},
		{Name: "list", About: "List them.", Flags: []highlight.Flag{help}},
	}
}

func render(s *shell, width, height int) (*frame, string) {
	var out bytes.Buffer
	writer := bufio.NewWriter(&out)
	scr := &screen{out: writer}
	var drawn *frame
	_ = scr.draw(width, height, func(f *frame) {
		s.draw(f)
		drawn = f
	})
	return drawn, out.String()
}

func screenText(f *frame) []string {
	var lines []string
	for y := range f.buf.height {
		var line strings.Builder
		for x := range f.buf.width {
			line.WriteString(f.buf.at(x, y).symbol)
		}
		lines = append(lines, strings.TrimRight(line.String(), " "))
	}
	return lines
}

func TestTheScreenShowsTheOutputTheLineAndTheCandidates(t *testing.T) {
	s := newShell("azaleajs", "9.9.9", commands(), "")
	for _, ch := range "run --thr" {
		s.onKey(key{code: keyChar, char: ch})
	}
	f, written := render(s, 40, 12)
	lines := screenText(f)
	if !strings.HasPrefix(lines[len(lines)-2], "› run --thr") {
		t.Errorf("input row %q", lines[len(lines)-2])
	}
	if lines[len(lines)-3] != strings.Repeat("─", 40) {
		t.Errorf("rule row %q", lines[len(lines)-3])
	}
	if !strings.HasPrefix(lines[len(lines)-1], "--thr") && !strings.HasPrefix(lines[len(lines)-1], "run: Run bots.") {
		t.Errorf("hint row %q", lines[len(lines)-1])
	}
	popup := strings.Join(lines[len(lines)-7:len(lines)-3], "\n")
	if !strings.Contains(popup, "┌") || !strings.Contains(popup, "│--threads  Worker threads") || !strings.Contains(popup, "│--thrash   Not a real flag") {
		t.Errorf("popup:\n%s", popup)
	}
	if f.cursorX != 2+len("run --thr") || f.cursorY != 10 {
		t.Errorf("cursor at %d,%d", f.cursorX, f.cursorY)
	}
	if !strings.Contains(written, "\x1b[36;49m›") || !strings.Contains(written, "\x1b[1m") {
		t.Errorf("no cyan prompt or bold command in %q", written)
	}
	wide, _ := render(s, 100, 12)
	if !strings.Contains(strings.Join(screenText(wide), "\n"), "\nazaleajs 9.9.9: type a command. Tab completes") {
		t.Errorf("no banner in\n%s", strings.Join(screenText(wide), "\n"))
	}

	s.onKey(key{code: keyTab})
	if s.input != "run --thr" && s.input != "run --thrash" && s.input != "run --threads" {
		t.Errorf("after Tab %q", s.input)
	}
}

func TestOnlyTheChangedCellsAreWrittenAgain(t *testing.T) {
	var out bytes.Buffer
	writer := bufio.NewWriter(&out)
	scr := &screen{out: writer}
	paint := func(text string) func(*frame) {
		return func(f *frame) {
			f.buf.setRow(0, 0, 10, row{{text: text}})
		}
	}
	_ = scr.draw(10, 2, paint("abc"))
	out.Reset()
	_ = scr.draw(10, 2, paint("abd"))
	if got := out.String(); got != "\x1b[1;3Hd\x1b[39m\x1b[49m\x1b[59m\x1b[0m\x1b[?25l" {
		t.Errorf("wrote %q", got)
	}
}

func TestTheShellsOwnCommands(t *testing.T) {
	s := newShell("azaleajs", "1", commands(), "")
	typeLine := func(line string) {
		for _, ch := range line {
			s.onKey(key{code: keyChar, char: ch})
		}
		s.onKey(key{code: keyEnter})
	}
	typeLine("clear")
	if len(s.output) != 0 {
		t.Fatalf("clear left %d lines", len(s.output))
	}
	typeLine("stop 3")
	if last := s.output[len(s.output)-1].text; last != "nothing running is [3]" {
		t.Errorf("stop 3: %q", last)
	}
	typeLine("stop x")
	if last := s.output[len(s.output)-1].text; last != "stop, stop <n> or stop all" {
		t.Errorf("stop x: %q", last)
	}
	typeLine("mcp")
	if last := s.output[len(s.output)-1]; last.tone != toneBad || !strings.HasPrefix(last.text, "mcp speaks MCP") {
		t.Errorf("mcp: %q", last.text)
	}
	s.onKey(key{code: keyUp})
	if s.input != "mcp" {
		t.Errorf("recalled %q", s.input)
	}
	s.onKey(key{code: keyUp})
	s.onKey(key{code: keyDown})
	s.onKey(key{code: keyDown})
	if s.input != "" || s.recalled != nil {
		t.Errorf("back to the typed line: %q", s.input)
	}
	typeLine("exit")
	if !s.leaving {
		t.Error("exit did not leave")
	}
}
