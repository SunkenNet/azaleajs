// Package shell is bare `azaleajs`: a full-screen command shell.
//
// The line at the bottom takes the binary's own commands (run, list, types, ...), coloured as they are typed (a known
// command, flag, archetype or scenario; a number or duration; a path; red for what nothing knows), with completions
// in a box above it and the help for the flag under the cursor below it. Each command runs as a child azaleajs, so
// several can run at once and the line stays free; what they print scrolls above, and each running one has a status
// line with its latest progress. Ctrl-C (or stop) ends a run the way Ctrl-C does outside: the bots leave and the
// report is written. `azaleajs -p "<line>"` runs one line without any of this.
package shell

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/term"

	"azaleajs/internal/cli/highlight"
	"azaleajs/internal/cli/rustcompat"
	"azaleajs/internal/js/jsonv"
)

const (
	outputMax  = 20_000
	historyMax = 1000
	popupRows  = 8
	jobRows    = 4
	prompt     = "› "
	// leaveWait is how long leaving waits for the running commands to write their reports.
	leaveWait = 8 * time.Second
)

var kindStyles = map[highlight.Kind]style{
	highlight.KindCommand: fg(colorCyan).with(modBold),
	highlight.KindFlag:    fg(colorLightBlue),
	highlight.KindName:    fg(colorGreen),
	highlight.KindNumber:  fg(colorMagenta),
	highlight.KindPath:    style{}.with(modUnderlined),
	highlight.KindQuoted:  fg(colorYellow),
	highlight.KindPunct:   dim(),
	highlight.KindUnknown: fg(colorRed).with(modUnderlined),
}

// coloured is a command line as coloured segments, the blanks between the pieces included.
func coloured(line string, model *highlight.Model) []span {
	var out []span
	at := 0
	for _, piece := range model.Highlight(line) {
		if piece.Start > at {
			out = append(out, span{text: line[at:piece.Start]})
		}
		out = append(out, span{text: line[piece.Start:piece.End], style: kindStyles[piece.Kind]})
		at = piece.End
	}
	if at < len(line) {
		out = append(out, span{text: line[at:]})
	}
	return out
}

// wrap is the segments as rows no wider than width, broken wherever the width runs out.
func wrap(segments []span, width int) []row {
	width = max(width, 1)
	var rows []row
	var current row
	used := 0
	for _, segment := range segments {
		var part strings.Builder
		for _, ch := range segment.text {
			wide := runeWidth(ch)
			if used+wide > width && used > 0 {
				if part.Len() > 0 {
					current = append(current, span{text: part.String(), style: segment.style})
					part.Reset()
				}
				rows = append(rows, current)
				current = nil
				used = 0
			}
			part.WriteRune(ch)
			used += wide
		}
		if part.Len() > 0 {
			current = append(current, span{text: part.String(), style: segment.style})
		}
	}
	return append(rows, current)
}

// clean is a line a child printed, without terminal escapes; of a line redrawn with carriage returns, the last
// drawing.
func clean(data []byte) string {
	text := strings.TrimRight(rustcompat.Lossy(data), "\n\r")
	if at := strings.LastIndexByte(text, '\r'); at >= 0 {
		text = text[at+1:]
	}
	chars := []rune(text)
	var out strings.Builder
	out.Grow(len(text))
	for index := 0; index < len(chars); index++ {
		ch := chars[index]
		switch {
		case ch == 0x1b && index+1 < len(chars) && chars[index+1] == '[':
			for index += 2; index < len(chars); index++ {
				if chars[index] >= 0x40 && chars[index] <= 0x7e {
					break
				}
			}
		case ch == 0x1b && index+1 < len(chars) && chars[index+1] == ']':
			for index++; index < len(chars); index++ {
				if chars[index] == 0x07 {
					break
				}
			}
		case ch == 0x1b:
			index++
		case ch == '\t':
			out.WriteString("    ")
		case unicode.IsControl(ch):
		default:
			out.WriteRune(ch)
		}
	}
	return out.String()
}

func truncated(text string, width int) string {
	if textWidth(text) <= width {
		return text
	}
	var out strings.Builder
	used := 0
	for _, ch := range text {
		wide := runeWidth(ch)
		if used+wide+1 > width {
			break
		}
		out.WriteRune(ch)
		used += wide
	}
	out.WriteString("…")
	return out.String()
}

func clock(elapsed time.Duration) string {
	seconds := int64(elapsed / time.Second)
	if seconds >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

// padRight pads as Rust's {:<width$} does: by characters, not columns.
func padRight(text string, width int) string {
	count := utf8.RuneCountInString(text)
	if count >= width {
		return text
	}
	return text + strings.Repeat(" ", width-count)
}

type tone uint8

const (
	// toneEcho is a line the user entered, coloured as a command.
	toneEcho tone = iota
	tonePlain
	toneInfo
	toneGood
	toneBad
)

type outLine struct {
	tone tone
	text string
}

type lineMessage struct {
	job  uint32
	text string
}

// closedMessage says one of the job's two pipes closed.
type closedMessage struct {
	job uint32
}

type catalogMessage struct {
	catalog jsonv.Value
}

// mailbox is an unbounded queue from the pipe and catalogue goroutines to the loop, which wake wakes.
type mailbox struct {
	mutex sync.Mutex
	queue []any
	wake  chan struct{}
}

func newMailbox() *mailbox {
	return &mailbox{wake: make(chan struct{}, 1)}
}

func (m *mailbox) send(message any) {
	m.mutex.Lock()
	m.queue = append(m.queue, message)
	m.mutex.Unlock()
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *mailbox) drain() []any {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	queue := m.queue
	m.queue = nil
	return queue
}

type job struct {
	id      uint32
	line    string
	child   *exec.Cmd
	started time.Time
	// latest is the newest line it printed, for its status line.
	latest string
	closed int
	stops  int
}

// cycle is Tab going through the candidates one after another.
type cycle struct {
	start      int
	candidates []highlight.Candidate
	index      int
}

// recall is where in the history Up and Down are, and the line that was being typed.
type recall struct {
	at    int
	typed string
}

type shell struct {
	exe   string
	model highlight.Model
	input string
	// cursor is a byte offset into input, on a character boundary.
	cursor      int
	history     []string
	recalled    *recall
	historyFile string
	output      []outLine
	// scroll is the rows the output is scrolled up from its end.
	scroll     int
	page       int
	jobs       []*job
	nextJob    uint32
	mail       *mailbox
	cycle      *cycle
	leaveArmed bool
	leaving    bool
	leftAt     time.Time
}

func readHistory(path string) []string {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var history []string
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if strings.TrimSpace(line) != "" {
			history = append(history, line)
		}
	}
	if len(history) > historyMax {
		history = history[len(history)-historyMax:]
	}
	return history
}

func newShell(exe, version string, commands []highlight.CommandInfo, historyFile string) *shell {
	s := &shell{
		exe:         exe,
		model:       highlight.NewModel(commands),
		history:     readHistory(historyFile),
		historyFile: historyFile,
		page:        10,
		nextJob:     1,
		mail:        newMailbox(),
	}
	s.say(toneInfo, "azaleajs "+version+": type a command. Tab completes, help lists them, Ctrl-D leaves.")
	s.say(tonePlain, "")
	for _, example := range []string{
		"run survival:50 --server localhost:25565 --duration 10m",
		"run --mix survival:6,miner:2,builder:1 --count 500 --threads 8 --join-rate 20",
		"list",
		"mcp install",
	} {
		s.say(toneEcho, example)
	}
	s.say(tonePlain, "")
	return s
}

func childEnv() []string {
	return append(os.Environ(), "AZALEAJS_NO_UPDATE_CHECK=1")
}

// loadCatalog asks a child for the archetypes and scenarios, for the colours and the completions.
func (s *shell) loadCatalog() {
	exe, mail := s.exe, s.mail
	go func() {
		command := exec.Command(exe, "list", "--json")
		command.Env = childEnv()
		output, err := command.Output()
		if err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				return
			}
		}
		catalog, err := jsonv.Parse(string(output))
		if err == nil {
			mail.send(catalogMessage{catalog: catalog})
		}
	}()
}

func (s *shell) say(t tone, text string) {
	s.output = append(s.output, outLine{tone: t, text: text})
	if len(s.output) > outputMax {
		s.output = s.output[len(s.output)-outputMax:]
	}
}

func pump(id uint32, pipe io.Reader, mail *mailbox) {
	go func() {
		reader := bufio.NewReader(pipe)
		for {
			data, err := reader.ReadBytes('\n')
			if len(data) > 0 {
				mail.send(lineMessage{job: id, text: clean(data)})
			}
			if err != nil {
				break
			}
		}
		mail.send(closedMessage{job: id})
	}()
}

func (s *shell) start(line string, arguments []string) {
	command := exec.Command(s.exe, arguments...)
	command.Env = childEnv()
	prepareChild(command)
	stdout, err := command.StdoutPipe()
	var stderr io.ReadCloser
	if err == nil {
		stderr, err = command.StderrPipe()
	}
	if err == nil {
		err = command.Start()
	}
	if err != nil {
		s.say(toneBad, fmt.Sprintf("could not start %s: %v", s.exe, err))
		return
	}
	id := s.nextJob
	s.nextJob++
	pump(id, stdout, s.mail)
	pump(id, stderr, s.mail)
	s.jobs = append(s.jobs, &job{id: id, line: line, child: command, started: time.Now()})
}

func (s *shell) findJob(id uint32) int {
	for index, running := range s.jobs {
		if running.id == id {
			return index
		}
	}
	return -1
}

// stop: the first asks the command to finish (its report is written); a second one ends it.
func (s *shell) stop(id uint32) {
	at := s.findJob(id)
	if at < 0 {
		s.say(toneBad, fmt.Sprintf("nothing running is [%d]", id))
		return
	}
	running := s.jobs[at]
	running.stops++
	if running.stops == 1 {
		interrupt(running.child)
		s.say(toneInfo, fmt.Sprintf("[%d] stopping (again to end it at once)", id))
		return
	}
	_ = running.child.Process.Kill()
	s.say(toneInfo, fmt.Sprintf("[%d] ended", id))
}

func (s *shell) onMessage(message any) {
	switch typed := message.(type) {
	case catalogMessage:
		s.model.SetCatalog(typed.catalog)
	case lineMessage:
		several := len(s.jobs) > 1
		if at := s.findJob(typed.job); at >= 0 && strings.TrimSpace(typed.text) != "" {
			s.jobs[at].latest = strings.TrimSpace(typed.text)
		}
		t := tonePlain
		if strings.HasPrefix(typed.text, "azaleajs: ") || strings.HasPrefix(typed.text, "error") {
			t = toneBad
		}
		text := typed.text
		if several {
			text = fmt.Sprintf("[%d] %s", typed.job, text)
		}
		s.say(t, text)
	case closedMessage:
		at := s.findJob(typed.job)
		if at < 0 {
			return
		}
		s.jobs[at].closed++
		if s.jobs[at].closed < 2 {
			return
		}
		done := s.jobs[at]
		s.jobs = append(s.jobs[:at], s.jobs[at+1:]...)
		took := clock(time.Since(done.started))
		err := done.child.Wait()
		var exit *exec.ExitError
		switch {
		case err == nil:
			s.say(toneGood, fmt.Sprintf("[%d] %s: done in %s", typed.job, done.line, took))
		case errors.As(err, &exit):
			how := "ended by a signal"
			if code := exit.ExitCode(); code >= 0 {
				how = fmt.Sprintf("exit %d", code)
			}
			s.say(toneBad, fmt.Sprintf("[%d] %s: %s after %s", typed.job, done.line, how, took))
		default:
			s.say(toneBad, fmt.Sprintf("[%d] %s: %v", typed.job, done.line, err))
		}
	}
}

func (s *shell) remember(line string) {
	if len(s.history) > 0 && s.history[len(s.history)-1] == line {
		return
	}
	s.history = append(s.history, line)
	if s.historyFile == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(s.historyFile), 0o755)
	file, err := os.OpenFile(s.historyFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	_, _ = file.WriteString(line + "\n")
	_ = file.Close()
}

func (s *shell) help() {
	for _, command := range s.model.Commands {
		switch command.Name {
		case "mcp-bridge", "drive", "quit":
			continue
		}
		s.say(tonePlain, "  "+padRight(command.Name, 8)+" "+command.About)
	}
	s.say(toneInfo, "help <command> shows its flags. Tab completes; Up and Down recall; PgUp and PgDn scroll; Ctrl-C stops the newest run.")
}

// parseJobID reads a number as Rust's u32::from_str does: an optional +, then digits.
func parseJobID(text string) (uint32, bool) {
	digits := strings.TrimPrefix(text, "+")
	if digits == "" || digits[0] < '0' || digits[0] > '9' {
		return 0, false
	}
	value, err := strconv.ParseUint(digits, 10, 32)
	return uint32(value), err == nil
}

func (s *shell) submit() {
	line := strings.TrimSpace(s.input)
	s.input = ""
	s.cursor = 0
	s.recalled = nil
	s.scroll = 0
	if line == "" {
		return
	}
	s.say(toneEcho, line)
	s.remember(line)
	words := highlight.Args(line)
	if len(words) == 0 {
		return
	}
	first := words[0]
	second, hasSecond := "", len(words) > 1
	if hasSecond {
		second = words[1]
	}
	switch {
	case first == "exit" || first == "quit":
		s.leave()
	case first == "clear":
		s.output = nil
	case first == "jobs":
		if len(s.jobs) == 0 {
			s.say(toneInfo, "nothing is running")
		}
		for _, running := range s.jobs {
			s.say(tonePlain, fmt.Sprintf("[%d] %s (%s)", running.id, running.line, clock(time.Since(running.started))))
		}
	case first == "stop":
		switch {
		case !hasSecond:
			if len(s.jobs) == 0 {
				s.say(toneInfo, "nothing is running")
			} else {
				s.stop(s.jobs[len(s.jobs)-1].id)
			}
		case second == "all":
			ids := make([]uint32, 0, len(s.jobs))
			for _, running := range s.jobs {
				ids = append(ids, running.id)
			}
			for _, id := range ids {
				s.stop(id)
			}
		default:
			if id, ok := parseJobID(second); ok {
				s.stop(id)
			} else {
				s.say(toneBad, "stop, stop <n> or stop all")
			}
		}
	case first == "help" && len(words) == 1:
		s.help()
	case first == "help":
		s.start(line, append(append([]string(nil), words[1:]...), "--help"))
	case first == "mcp" && !(hasSecond && (second == "install" || second == "uninstall" || second == "--help" || second == "-h")):
		s.say(toneBad, "mcp speaks MCP on its stdio, so an agent starts it, not this shell; mcp install registers it with your agents")
	case first == "mcp-bridge" || first == "drive":
		s.say(toneBad, first+" speaks a protocol on its stdio; start it from the program that drives it")
	default:
		s.start(line, words)
	}
}

func (s *shell) leave() {
	if s.leaving {
		return
	}
	for _, running := range s.jobs {
		if running.stops == 0 {
			running.stops = 1
			interrupt(running.child)
		}
	}
	if len(s.jobs) > 0 {
		s.say(toneInfo, "stopping what is running, then leaving (Ctrl-C to leave now)")
	}
	s.leaving = true
	s.leftAt = time.Now()
}

func (s *shell) insert(text string) {
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
	s.input = s.input[:s.cursor] + text + s.input[s.cursor:]
	s.cursor += len(text)
}

func (s *shell) replace(start, end int, text string) {
	s.input = s.input[:start] + text + s.input[end:]
}

func (s *shell) previousBoundary() int {
	_, size := utf8.DecodeLastRuneInString(s.input[:s.cursor])
	return s.cursor - size
}

func (s *shell) nextBoundary() int {
	_, size := utf8.DecodeRuneInString(s.input[s.cursor:])
	return s.cursor + size
}

func (s *shell) wordLeft() int {
	head := strings.TrimRightFunc(s.input[:s.cursor], unicode.IsSpace)
	at := strings.LastIndexFunc(head, unicode.IsSpace)
	if at < 0 {
		return 0
	}
	_, size := utf8.DecodeRuneInString(head[at:])
	return at + size
}

func (s *shell) wordRight() int {
	tail := s.input[s.cursor:]
	skipped := len(tail) - len(strings.TrimLeftFunc(tail, unicode.IsSpace))
	at := strings.IndexFunc(tail[skipped:], unicode.IsSpace)
	if at < 0 {
		return len(s.input)
	}
	return s.cursor + skipped + at
}

func (s *shell) recall(back bool) {
	var at int
	switch {
	case s.recalled == nil && back && len(s.history) > 0:
		at = len(s.history) - 1
	case s.recalled != nil && back:
		at = max(s.recalled.at-1, 0)
	case s.recalled != nil && s.recalled.at+1 < len(s.history):
		at = s.recalled.at + 1
	case s.recalled != nil:
		s.input = s.recalled.typed
		s.recalled = nil
		s.cursor = len(s.input)
		return
	default:
		return
	}
	typed := s.input
	if s.recalled != nil {
		typed = s.recalled.typed
	}
	s.recalled = &recall{at: at, typed: typed}
	s.input = s.history[at]
	s.cursor = len(s.input)
}

func (s *shell) put(start int, candidate highlight.Candidate, space bool) {
	s.replace(start, s.cursor, candidate.Text)
	s.cursor = start + len(candidate.Text)
	if space && candidate.Space && !strings.HasPrefix(s.input[s.cursor:], " ") {
		s.input = s.input[:s.cursor] + " " + s.input[s.cursor:]
		s.cursor++
	}
}

// tab: the one candidate, else as far as they all agree, else each in turn.
func (s *shell) tab(back bool) {
	if s.cycle != nil {
		current := s.cycle
		s.cycle = nil
		count := len(current.candidates)
		if back {
			current.index = (current.index + count - 1) % count
		} else {
			current.index = (current.index + 1) % count
		}
		s.put(current.start, current.candidates[current.index], false)
		s.cycle = current
		return
	}
	completion := s.model.Complete(s.input, s.cursor)
	candidates := completion.Candidates
	switch len(candidates) {
	case 0:
	case 1:
		s.put(completion.Start, candidates[0], true)
	default:
		shared := highlight.CommonPrefix(candidates)
		if len(shared) > completion.End-completion.Start {
			s.replace(completion.Start, completion.End, shared)
			s.cursor = completion.Start + len(shared)
		} else {
			s.put(completion.Start, candidates[0], false)
			s.cycle = &cycle{start: completion.Start, candidates: candidates}
		}
	}
}

func (s *shell) deleteWordLeft() {
	start := s.wordLeft()
	s.replace(start, s.cursor, "")
	s.cursor = start
}

func (s *shell) onKey(k key) {
	control, alt, shift := k.ctrl, k.alt, k.shift
	if k.code != keyTab && k.code != keyBackTab {
		s.cycle = nil
	}
	isChar := func(ch rune) bool { return k.code == keyChar && k.char == ch }
	if !(control && isChar('c')) {
		s.leaveArmed = false
	}
	step := max(s.page-1, 1)
	switch {
	case control && isChar('c'):
		switch {
		case s.leaving:
			s.killAll()
		case s.input != "":
			s.input = ""
			s.cursor = 0
			s.recalled = nil
		case len(s.jobs) > 0:
			s.stop(s.jobs[len(s.jobs)-1].id)
		case s.leaveArmed:
			s.leave()
		default:
			s.leaveArmed = true
		}
	case control && isChar('d'):
		if s.input == "" {
			s.leave()
		} else if s.cursor < len(s.input) {
			s.replace(s.cursor, s.nextBoundary(), "")
		}
	case control && isChar('l'):
		s.output = nil
	case control && isChar('a'):
		s.cursor = 0
	case control && isChar('e'):
		s.cursor = len(s.input)
	case control && isChar('u'):
		s.replace(0, s.cursor, "")
		s.cursor = 0
	case control && isChar('k'):
		s.input = s.input[:s.cursor]
	case control && isChar('w'):
		s.deleteWordLeft()
	case k.code == keyBackspace && (alt || control):
		s.deleteWordLeft()
	case control && isChar('p'):
		s.recall(true)
	case control && isChar('n'):
		s.recall(false)
	case alt && isChar('b'):
		s.cursor = s.wordLeft()
	case alt && isChar('f'):
		s.cursor = s.wordRight()
	case k.code == keyChar && !control && !alt:
		s.insert(string(k.char))
	case k.code == keyEnter:
		s.submit()
	case k.code == keyTab:
		s.tab(false)
	case k.code == keyBackTab:
		s.tab(true)
	case k.code == keyBackspace:
		start := s.previousBoundary()
		s.replace(start, s.cursor, "")
		s.cursor = start
	case k.code == keyDelete:
		s.replace(s.cursor, s.nextBoundary(), "")
	case k.code == keyLeft && (control || alt):
		s.cursor = s.wordLeft()
	case k.code == keyRight && (control || alt):
		s.cursor = s.wordRight()
	case k.code == keyLeft:
		s.cursor = s.previousBoundary()
	case k.code == keyRight:
		s.cursor = s.nextBoundary()
	case k.code == keyHome:
		s.cursor = 0
	case k.code == keyEnd:
		s.cursor = len(s.input)
	case k.code == keyUp && shift:
		s.scroll++
	case k.code == keyDown && shift:
		s.scroll = max(s.scroll-1, 0)
	case k.code == keyUp:
		s.recall(true)
	case k.code == keyDown:
		s.recall(false)
	case k.code == keyPageUp:
		s.scroll += step
	case k.code == keyPageDown:
		s.scroll = max(s.scroll-step, 0)
	case k.code == keyEsc:
		s.scroll = 0
	}
}

func (s *shell) onEvent(event inputEvent) {
	if event.isPaste {
		s.cycle = nil
		s.insert(strings.NewReplacer("\n", " ", "\r", " ").Replace(event.paste))
		return
	}
	s.onKey(event.key)
}

func (s *shell) killAll() {
	for _, running := range s.jobs {
		_ = running.child.Process.Kill()
		_ = running.child.Wait()
	}
	s.jobs = nil
}

func (s *shell) outputSegments(line outLine) []span {
	switch line.tone {
	case toneEcho:
		return append([]span{{text: prompt, style: dim()}}, coloured(line.text, &s.model)...)
	case toneInfo:
		return []span{{text: line.text, style: dim()}}
	case toneGood:
		return []span{{text: line.text, style: fg(colorGreen)}}
	case toneBad:
		return []span{{text: line.text, style: fg(colorRed)}}
	}
	return []span{{text: line.text}}
}

// outputRows is the rows of the output that show in height rows, the scroll applied (and held to what there is).
func (s *shell) outputRows(width, height int) []row {
	var rows []row
	wanted := height + s.scroll
	for index := len(s.output) - 1; index >= 0; index-- {
		wrapped := wrap(s.outputSegments(s.output[index]), width)
		for back := len(wrapped) - 1; back >= 0; back-- {
			rows = append(rows, wrapped[back])
		}
		if len(rows) >= wanted {
			break
		}
	}
	s.scroll = min(s.scroll, max(len(rows)-height, 0))
	end := min(s.scroll+height, len(rows))
	shown := make([]row, 0, end-s.scroll)
	for index := end - 1; index >= s.scroll; index-- {
		shown = append(shown, rows[index])
	}
	return shown
}

// layout splits the screen as Layout::vertical([Min(1), Length(jobs), Length(2), Length(1)]) does; a screen too short
// for all of them gives up the output first, then the job rows, then the input.
func layout(area rect, jobs int) (output, jobsArea, input, hint rect) {
	hintHeight := min(1, area.height)
	inputHeight := min(2, area.height-hintHeight)
	jobsHeight := min(jobs, area.height-hintHeight-inputHeight)
	outputHeight := area.height - hintHeight - inputHeight - jobsHeight
	y := area.y
	output = rect{area.x, y, area.width, outputHeight}
	y += outputHeight
	jobsArea = rect{area.x, y, area.width, jobsHeight}
	y += jobsHeight
	input = rect{area.x, y, area.width, inputHeight}
	y += inputHeight
	hint = rect{area.x, y, area.width, hintHeight}
	return output, jobsArea, input, hint
}

func (s *shell) draw(f *frame) {
	area := f.area()
	outputArea, jobsArea, inputArea, hintArea := layout(area, min(len(s.jobs), jobRows))
	width := outputArea.width

	s.page = outputArea.height
	rows := s.outputRows(width, outputArea.height)
	blank := max(outputArea.height-len(rows), 0)
	f.buf.paragraph(rect{outputArea.x, outputArea.y + blank, outputArea.width, outputArea.height - blank}, rows)

	hidden := max(len(s.jobs)-jobRows, 0)
	var jobLines []row
	for _, running := range s.jobs[hidden:] {
		head := fmt.Sprintf("● [%d] %s ", running.id, clock(time.Since(running.started)))
		room := max(width-textWidth(head), 0)
		latest := running.latest
		if latest == "" {
			latest = running.line
		}
		colour := colorGreen
		if running.stops > 0 {
			colour = colorYellow
		}
		jobLines = append(jobLines, row{{text: head, style: fg(colour)}, {text: truncated(latest, room)}})
	}
	f.buf.paragraph(jobsArea, jobLines)

	scrolled := ""
	if s.scroll > 0 {
		scrolled = fmt.Sprintf(" %d rows up, Esc to the end ", s.scroll)
	}
	inner := f.buf.topRule(inputArea, dim(), scrolled)

	// The input, slid left when the cursor would pass the right edge.
	promptWidth := textWidth(prompt)
	room := max(inner.width-promptWidth, 1)
	columnOf := func(at int) int { return textWidth(s.input[:at]) }
	cursorColumn := columnOf(s.cursor)
	slide := max(cursorColumn-(room-1), 0)
	spans := row{{text: prompt, style: fg(colorCyan)}}
	column := 0
	for _, segment := range coloured(s.input, &s.model) {
		var part strings.Builder
		for _, ch := range segment.text {
			wide := runeWidth(ch)
			if column >= slide && column+wide <= slide+room {
				part.WriteRune(ch)
			}
			column += wide
		}
		spans = append(spans, span{text: part.String(), style: segment.style})
	}
	f.buf.paragraph(inner, []row{spans})
	cursorX := inner.x + promptWidth + cursorColumn - slide
	f.setCursor(min(cursorX, inner.x+max(inner.width-1, 0)), inner.y)

	// What could come next, above the line.
	start, picked := 0, -1
	var candidates []highlight.Candidate
	if s.cycle != nil {
		start, candidates, picked = s.cycle.start, s.cycle.candidates, s.cycle.index
	} else {
		completion := s.model.Complete(s.input, s.cursor)
		typing := completion.End > completion.Start
		onlyItself := len(completion.Candidates) == 1 &&
			completion.Candidates[0].Text == s.input[completion.Start:completion.End]
		if typing && !onlyItself {
			start, candidates = completion.Start, completion.Candidates
		}
	}
	if len(candidates) > 0 && outputArea.height >= 4 {
		s.drawPopup(f, popup{
			start:        start,
			candidates:   candidates,
			picked:       picked,
			width:        width,
			outputHeight: outputArea.height,
			inputY:       inputArea.y,
			left:         area.x + max(promptWidth+columnOf(start)-(slide+1), 0),
		})
	}

	var hint string
	switch {
	case s.leaveArmed:
		hint = "Ctrl-C again to leave"
	case strings.TrimSpace(s.input) == "":
		hint = "Tab complete · Up/Down history · PgUp/PgDn scroll · Ctrl-C stop the newest run · Ctrl-D leave"
	default:
		hint, _ = s.model.Hint(s.input, s.cursor)
	}
	f.buf.paragraph(hintArea, []row{{{text: truncated(hint, width), style: dim()}}})
}

type popup struct {
	start        int
	candidates   []highlight.Candidate
	picked       int
	width        int
	outputHeight int
	inputY       int
	// left is the column the box would start at, before it is kept on the screen.
	left int
}

func (s *shell) drawPopup(f *frame, p popup) {
	first := 0
	if p.picked >= 0 {
		first = max(p.picked-(popupRows-1), 0)
	}
	shown := p.candidates[first:min(first+popupRows, len(p.candidates))]
	nameWidth, helpWidth := 0, 0
	for _, candidate := range shown {
		nameWidth = max(nameWidth, textWidth(candidate.Text))
		helpWidth = max(helpWidth, textWidth(candidate.Help))
	}
	boxWidth := min(max(p.width-2, 0), nameWidth+2+min(helpWidth, 70)) + 2
	boxHeight := min(len(shown)+2, p.outputHeight)
	x := min(p.left, max(p.width-boxWidth, 0))
	area := rect{x, max(p.inputY-boxHeight, 0), min(boxWidth, p.width), boxHeight}
	helpRoom := max(boxWidth-(nameWidth+4), 0)
	lines := make([]row, 0, len(shown))
	for index, candidate := range shown {
		name := fg(colorCyan)
		if p.picked == first+index {
			name = name.with(modReversed)
		}
		lines = append(lines, row{
			{text: padRight(candidate.Text, nameWidth), style: name},
			{text: "  " + truncated(candidate.Help, helpRoom), style: dim()},
		})
	}
	more := max(len(p.candidates)-(first+len(shown)), 0)
	title := ""
	if more > 0 {
		title = fmt.Sprintf(" %d more ", more)
	}
	f.buf.reset(area)
	inner := f.buf.box(area, dim(), title)
	f.buf.paragraph(inner, lines)
}

func (s *shell) mainLoop(scr *screen, size func() (int, int, error), events <-chan inputEvent) error {
	width, height, err := size()
	if err != nil {
		return err
	}
	dirty := true
	drawn := time.Now()
	for {
		if dirty || (len(s.jobs) > 0 && time.Since(drawn) >= time.Second) {
			if err := scr.draw(width, height, s.draw); err != nil {
				return err
			}
			dirty = false
			drawn = time.Now()
		}
		wait := 200 * time.Millisecond
		if len(s.jobs) > 0 {
			wait = 50 * time.Millisecond
		}
		timer := time.NewTimer(wait)
		select {
		case event, ok := <-events:
			if !ok {
				events = nil
				s.leave()
				break
			}
			s.onEvent(event)
			dirty = true
			for more := true; more; {
				select {
				case event, ok := <-events:
					if !ok {
						events = nil
						more = false
						break
					}
					s.onEvent(event)
				default:
					more = false
				}
			}
		case <-s.mail.wake:
		case <-timer.C:
		}
		timer.Stop()
		if newWidth, newHeight, err := size(); err == nil && (newWidth != width || newHeight != height) {
			width, height = newWidth, newHeight
			dirty = true
		}
		for _, message := range s.mail.drain() {
			s.onMessage(message)
			dirty = true
		}
		if s.leaving && (len(s.jobs) == 0 || time.Since(s.leftAt) >= leaveWait) {
			return nil
		}
	}
}

// consoleReader reads the terminal; an end of input there is Ctrl-Z on a Windows console, not the end.
type consoleReader struct {
	file *os.File
}

func (c consoleReader) Read(buffer []byte) (int, error) {
	for {
		n, err := c.file.Read(buffer)
		if n > 0 || !errors.Is(err, io.EOF) {
			return n, err
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Run is the shell, until the user leaves. exe is the binary each command runs as; commands are its subcommands;
// historyFile is where the lines entered are kept ("" keeps none). The terminal is put back whatever happens.
func Run(exe, version string, commands []highlight.CommandInfo, historyFile string) (code int, err error) {
	in, out := os.Stdin, os.Stdout
	inFd, outFd := int(in.Fd()), int(out.Fd())
	if !term.IsTerminal(inFd) || !term.IsTerminal(outFd) {
		return 1, errors.New("the shell needs a terminal")
	}
	s := newShell(exe, version, commands, historyFile)
	s.loadCatalog()
	state, err := term.MakeRaw(inFd)
	if err != nil {
		return 1, err
	}
	restoreOutput := enableVirtualTerminal(out)
	writer := bufio.NewWriterSize(out, 1<<16)
	done := make(chan struct{})
	restored := false
	restore := func() {
		if restored {
			return
		}
		restored = true
		close(done)
		writer.WriteString("\x1b[0m" + pasteOff + showCursor + leaveAltScreen)
		_ = writer.Flush()
		restoreOutput()
		_ = term.Restore(inFd, state)
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			restore()
			s.killAll()
			code, err = 1, fmt.Errorf("the shell failed: %v\n%s", recovered, debug.Stack())
		}
	}()
	writer.WriteString(enterAltScreen + pasteOn)
	events := make(chan inputEvent, 64)
	go readInput(consoleReader{file: in}, events, done)
	loopErr := s.mainLoop(&screen{out: writer}, func() (int, int, error) { return term.GetSize(outFd) }, events)
	restore()
	s.killAll()
	if loopErr != nil {
		return 1, loopErr
	}
	return 0, nil
}
