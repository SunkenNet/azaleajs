// Package highlight is how the shell reads a command line: its words, what each one is (for the colours), what could
// complete the word under the cursor, and the help for where the cursor is. No terminal here: the shell draws what
// this says.
package highlight

import (
	"os"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"azaleajs/internal/js/jsonv"
)

type Kind int

const (
	KindCommand Kind = iota
	KindFlag
	// KindName is an archetype, a scenario, or one of a flag's listed values.
	KindName
	KindNumber
	KindPath
	KindQuoted
	KindPunct
	KindValue
	// KindUnknown is a command, flag or name nothing knows.
	KindUnknown
	KindPlain
)

var kindNames = []string{"Command", "Flag", "Name", "Number", "Path", "Quoted", "Punct", "Value", "Unknown", "Plain"}

func (k Kind) String() string {
	if k >= 0 && int(k) < len(kindNames) {
		return kindNames[k]
	}
	return "Kind?"
}

// Piece is the bytes [Start, End) of the line and what they are.
type Piece struct {
	Start, End int
	Kind       Kind
}

// Word is a word of the line: the bytes [Start, End) it takes, quotes included, and its text without its quotes and
// backslashes.
type Word struct {
	Start, End int
	Text       string
	Quoted     bool
}

func endsWithWhitespace(text string) bool {
	last, size := utf8.DecodeLastRuneInString(text)
	return size > 0 && unicode.IsSpace(last)
}

// Words splits the line as a shell would: blanks separate, '...' and "..." keep them, a backslash keeps the next
// character. A quote left open runs to the end.
func Words(line string) []Word {
	var out []Word
	at := 0
	for at < len(line) {
		first, size := utf8.DecodeRuneInString(line[at:])
		if unicode.IsSpace(first) {
			at += size
			continue
		}
		start := at
		end := start
		var text strings.Builder
		quoted := false
		var quote rune
		for at < len(line) {
			ch, size := utf8.DecodeRuneInString(line[at:])
			if quote == 0 && unicode.IsSpace(ch) {
				break
			}
			raw := line[at : at+size]
			at += size
			end = at
			switch {
			case quote != 0 && ch == quote:
				quote = 0
			case (quote == '"' || quote == 0) && ch == '\\':
				// Its text is no longer the bytes of the line, so it is coloured whole, like a quoted word.
				quoted = true
				if at < len(line) {
					_, nextSize := utf8.DecodeRuneInString(line[at:])
					text.WriteString(line[at : at+nextSize])
					at += nextSize
					end = at
				}
			case quote == 0 && (ch == '\'' || ch == '"'):
				quote = ch
				quoted = true
			default:
				text.WriteString(raw)
			}
		}
		out = append(out, Word{Start: start, End: end, Text: text.String(), Quoted: quoted})
	}
	return out
}

// Args is the line's words as a command line's arguments, without a leading azaleajs.
func Args(line string) []string {
	var words []string
	for _, word := range Words(line) {
		words = append(words, word.Text)
	}
	if len(words) > 0 && words[0] == "azaleajs" {
		words = words[1:]
	}
	return words
}

// Flag is an option of a command. Long is "" when it has no long name, Short 0 when it has no short one.
type Flag struct {
	Long       string
	Short      rune
	Help       string
	TakesValue bool
	Values     []string
}

type CommandInfo struct {
	Name        string
	About       string
	Flags       []Flag
	Subcommands []CommandInfo
}

func (c *CommandInfo) flag(word string) *Flag {
	if long, ok := strings.CutPrefix(word, "--"); ok {
		long, _, _ = strings.Cut(long, "=")
		for index := range c.Flags {
			if c.Flags[index].Long != "" && c.Flags[index].Long == long {
				return &c.Flags[index]
			}
		}
		return nil
	}
	rest, ok := strings.CutPrefix(word, "-")
	if !ok || rest == "" {
		return nil
	}
	short, _ := utf8.DecodeRuneInString(rest)
	for index := range c.Flags {
		if c.Flags[index].Short != 0 && c.Flags[index].Short == short {
			return &c.Flags[index]
		}
	}
	return nil
}

// Builtins are the shell's own commands, beside the binary's.
var Builtins = [][2]string{
	{"help", "The commands; help <command> for one's flags."},
	{"jobs", "The commands still running."},
	{"stop", "Stop a running command: the newest, stop <n>, or stop all. Its bots leave and the report is written."},
	{"clear", "Clear the output."},
	{"exit", "Leave (running commands are stopped first)."},
	{"quit", "Leave (running commands are stopped first)."},
}

// Entry is a name of the catalogue and its description.
type Entry struct {
	Name        string
	Description string
}

type Model struct {
	Commands []CommandInfo
	// Archetypes and Scenarios are filled once azaleajs list has answered.
	Archetypes    []Entry
	Scenarios     []Entry
	CatalogLoaded bool
}

// NewModel is the binary's commands (without clap's own help) and the shell's builtins after them.
func NewModel(commands []CommandInfo) Model {
	var all []CommandInfo
	for _, command := range commands {
		if command.Name != "help" {
			all = append(all, command)
		}
	}
	for _, builtin := range Builtins {
		all = append(all, CommandInfo{Name: builtin[0], About: builtin[1]})
	}
	return Model{Commands: all}
}

// SetCatalog takes the catalogue of azaleajs list --json.
func (m *Model) SetCatalog(catalog jsonv.Value) {
	pairs := func(list jsonv.Value, key string) []Entry {
		items, _ := jsonv.AsArray(list)
		out := []Entry{}
		for _, item := range items {
			name, _ := jsonv.AsString(jsonv.Get(item, key))
			description, _ := jsonv.AsString(jsonv.Get(item, "description"))
			out = append(out, Entry{Name: name, Description: description})
		}
		return out
	}
	m.Archetypes = pairs(jsonv.Get(catalog, "archetypes"), "id")
	m.Scenarios = pairs(jsonv.Get(catalog, "scenarios"), "name")
	m.CatalogLoaded = true
}

// context is the command the first words name (subcommands followed), and how many words that took.
func (m *Model) context(words []Word) (*CommandInfo, int) {
	if len(words) == 0 {
		return nil, 0
	}
	command := findCommand(m.Commands, words[0].Text)
	if command == nil {
		return nil, 0
	}
	taken := 1
	for taken < len(words) {
		sub := findCommand(command.Subcommands, words[taken].Text)
		if sub == nil {
			break
		}
		command = sub
		taken++
	}
	return command, taken
}

func findCommand(list []CommandInfo, name string) *CommandInfo {
	for index := range list {
		if list[index].Name == name {
			return &list[index]
		}
	}
	return nil
}

func hasName(list []Entry, name string) bool {
	return slices.ContainsFunc(list, func(entry Entry) bool { return entry.Name == name })
}

func isASCIIAlphabetic(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isNumber(text string) bool {
	digits := strings.TrimRightFunc(text, func(r rune) bool { return r < 0x80 && isASCIIAlphabetic(byte(r)) })
	unit := text[len(digits):]
	if digits == "" || !ParsesAsF64(digits) {
		return false
	}
	switch unit {
	case "", "ms", "s", "m", "h":
		return true
	}
	return false
}

// ParsesAsF64 is whether Rust's f64::from_str takes the text: an optional sign, then inf, infinity or nan (any case),
// or digits with an optional point and exponent. Unlike strconv.ParseFloat, no hex and no underscores.
func ParsesAsF64(text string) bool {
	if text == "" {
		return false
	}
	if text[0] == '+' || text[0] == '-' {
		text = text[1:]
	}
	switch strings.ToLower(text) {
	case "inf", "infinity", "nan":
		return true
	}
	at := 0
	digitsRun := func() int {
		start := at
		for at < len(text) && text[at] >= '0' && text[at] <= '9' {
			at++
		}
		return at - start
	}
	whole := digitsRun()
	fraction := 0
	if at < len(text) && text[at] == '.' {
		at++
		fraction = digitsRun()
	}
	if whole == 0 && fraction == 0 {
		return false
	}
	if at < len(text) && (text[at] == 'e' || text[at] == 'E') {
		at++
		if at < len(text) && (text[at] == '+' || text[at] == '-') {
			at++
		}
		if digitsRun() == 0 {
			return false
		}
	}
	return at == len(text)
}

func isPath(text string) bool {
	return strings.ContainsAny(text, "/\\") || strings.HasPrefix(text, ".") || strings.HasPrefix(text, "~") ||
		slices.ContainsFunc([]string{".js", ".ts", ".mjs", ".json", ".png"}, func(extension string) bool {
			return strings.HasSuffix(text, extension)
		})
}

// specPieces reads a crowd or a mix, archetype[:count],..., a scenario name, or a file.
func specPieces(start int, text string, model *Model, scenarios bool, out []Piece) []Piece {
	if isPath(text) {
		return append(out, Piece{start, start + len(text), KindPath})
	}
	single := !strings.Contains(text, ",") && !strings.Contains(text, ":")
	at := start
	for index, item := range strings.Split(text, ",") {
		if index > 0 {
			out = append(out, Piece{at, at + 1, KindPunct})
			at++
		}
		name, count, hasCount := strings.Cut(item, ":")
		known := hasName(model.Archetypes, name) || (scenarios && single && hasName(model.Scenarios, name))
		kind := KindValue
		if known {
			kind = KindName
		} else if model.CatalogLoaded && name != "" {
			kind = KindUnknown
		}
		out = append(out, Piece{at, at + len(name), kind})
		at += len(name)
		if hasCount {
			out = append(out, Piece{at, at + 1, KindPunct})
			at++
			countKind := KindUnknown
			if ParsesAsF64(count) {
				countKind = KindNumber
			}
			out = append(out, Piece{at, at + len(count), countKind})
			at += len(count)
		}
	}
	return out
}

func valuePieces(start int, text string, flag *Flag, model *Model, out []Piece) []Piece {
	if flag.Long == "mix" {
		return specPieces(start, text, model, false, out)
	}
	// --ramp BOTS:EVERY: a count and a duration.
	if flag.Long == "ramp" {
		if bots, every, ok := strings.Cut(text, ":"); ok {
			number := func(text string) Kind {
				if isNumber(text) {
					return KindNumber
				}
				return KindUnknown
			}
			out = append(out, Piece{start, start + len(bots), number(bots)})
			out = append(out, Piece{start + len(bots), start + len(bots) + 1, KindPunct})
			return append(out, Piece{start + len(bots) + 1, start + len(text), number(every)})
		}
	}
	var kind Kind
	switch {
	case slices.Contains(flag.Values, text):
		kind = KindName
	case len(flag.Values) > 0:
		kind = KindUnknown
	case isNumber(text):
		kind = KindNumber
	case isPath(text):
		kind = KindPath
	default:
		kind = KindValue
	}
	return append(out, Piece{start, start + len(text), kind})
}

// Highlight says what each part of the line is. The pieces are in order and do not overlap; the blanks between are in
// none.
func (m *Model) Highlight(line string) []Piece {
	words := Words(line)
	var out []Piece
	command, taken := m.context(words)
	if command == nil {
		for index, word := range words {
			kind := KindPlain
			if index == 0 {
				kind = KindUnknown
			}
			out = append(out, Piece{word.Start, word.End, kind})
		}
		return out
	}
	for _, word := range words[:taken] {
		out = append(out, Piece{word.Start, word.End, KindCommand})
	}
	var expects *Flag
	for _, word := range words[taken:] {
		start := word.Start
		if word.Quoted {
			expects = nil
			out = append(out, Piece{word.Start, word.End, KindQuoted})
			continue
		}
		text := word.Text
		if expects != nil {
			flag := expects
			expects = nil
			out = valuePieces(start, text, flag, m, out)
			continue
		}
		if strings.HasPrefix(text, "-") && len(text) > 1 && !isNumber(text) {
			flag := command.flag(text)
			if flag == nil {
				out = append(out, Piece{word.Start, word.End, KindUnknown})
				continue
			}
			nameLen := min(2, len(text))
			if strings.HasPrefix(text, "--") {
				nameLen = len(text)
				if equals := strings.IndexByte(text, '='); equals >= 0 {
					nameLen = equals
				}
			}
			out = append(out, Piece{start, start + nameLen, KindFlag})
			rest := text[nameLen:]
			at := start + nameLen
			if after, ok := strings.CutPrefix(rest, "="); ok {
				out = append(out, Piece{at, at + 1, KindPunct})
				at++
				rest = after
			}
			if rest != "" {
				out = valuePieces(at, rest, flag, m, out)
			} else if flag.TakesValue && !strings.HasSuffix(text, "=") {
				expects = flag
			}
			continue
		}
		switch command.Name {
		case "run":
			out = specPieces(start, text, m, true, out)
		case "help":
			kind := KindUnknown
			if findCommand(m.Commands, text) != nil {
				kind = KindCommand
			}
			out = append(out, Piece{word.Start, word.End, kind})
		default:
			kind := KindPlain
			if isNumber(text) {
				kind = KindNumber
			} else if isPath(text) {
				kind = KindPath
			}
			out = append(out, Piece{word.Start, word.End, kind})
		}
	}
	return out
}

type Candidate struct {
	Text string
	Help string
	// Space is whether a blank follows it once it is in (not after a folder, or an archetype that may take :count).
	Space bool
}

// Completion is the candidates for the bytes [Start, End) of the line: the start of what is being typed, to the
// cursor.
type Completion struct {
	Start, End int
	Candidates []Candidate
}

const filesMax = 60

func files(prefix string) []Candidate {
	folder, base := "", prefix
	if at := strings.LastIndexAny(prefix, "/\\"); at >= 0 {
		folder, base = prefix[:at+1], prefix[at+1:]
	}
	directory := folder
	if directory == "" {
		directory = "."
	}
	entries, err := os.ReadDir(directory)
	if err != nil && len(entries) == 0 {
		return nil
	}
	var out []Candidate
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, base) || (strings.HasPrefix(name, ".") && !strings.HasPrefix(base, ".")) {
			continue
		}
		isDir := entry.IsDir()
		text := folder + name
		if isDir {
			text += "/"
		}
		out = append(out, Candidate{Text: text, Space: !isDir})
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Text < out[b].Text })
	if len(out) > filesMax {
		out = out[:filesMax]
	}
	return out
}

func named(list []Entry, prefix string, space bool) []Candidate {
	var out []Candidate
	for _, entry := range list {
		if strings.HasPrefix(entry.Name, prefix) {
			out = append(out, Candidate{Text: entry.Name, Help: entry.Description, Space: space})
		}
	}
	return out
}

// specCandidates completes a crowd or mix being typed: the item after the last comma, with archetypes (and scenarios
// for a spec that is one name so far).
func specCandidates(start int, text string, model *Model, scenarios bool) Completion {
	if isPath(text) {
		return Completion{Start: start, End: start + len(text), Candidates: files(text)}
	}
	itemAt := strings.LastIndexByte(text, ',') + 1
	item := text[itemAt:]
	if strings.Contains(item, ":") {
		return Completion{}
	}
	candidates := named(model.Archetypes, item, false)
	if scenarios && itemAt == 0 {
		candidates = append(candidates, named(model.Scenarios, item, true)...)
	}
	return Completion{Start: start + itemAt, End: start + len(text), Candidates: candidates}
}

func valueCandidates(start int, text string, flag *Flag, model *Model) Completion {
	if flag.Long == "mix" {
		return specCandidates(start, text, model, false)
	}
	var candidates []Candidate
	if len(flag.Values) > 0 {
		for _, value := range flag.Values {
			if strings.HasPrefix(value, text) {
				candidates = append(candidates, Candidate{Text: value, Space: true})
			}
		}
	} else if isPath(text) {
		candidates = files(text)
	}
	return Completion{Start: start, End: start + len(text), Candidates: candidates}
}

func commandCandidates(list []CommandInfo, prefix string) []Candidate {
	var out []Candidate
	for _, command := range list {
		if strings.HasPrefix(command.Name, prefix) {
			out = append(out, Candidate{Text: command.Name, Help: command.About, Space: true})
		}
	}
	return out
}

// Complete is what could stand where the cursor (a byte offset into the line) is.
func (m *Model) Complete(line string, cursor int) Completion {
	head := line[:cursor]
	before := Words(head)
	var current *Word
	if len(before) > 0 && before[len(before)-1].End == cursor && !endsWithWhitespace(head) {
		last := before[len(before)-1]
		current = &last
		before = before[:len(before)-1]
	}
	if current != nil && current.Quoted {
		return Completion{}
	}
	start, text := cursor, ""
	if current != nil {
		start, text = current.Start, current.Text
	}
	if len(before) == 0 {
		return Completion{Start: start, End: cursor, Candidates: commandCandidates(m.Commands, text)}
	}
	command, taken := m.context(before)
	if command == nil {
		return Completion{}
	}
	if strings.HasPrefix(text, "-") {
		if equals := strings.IndexByte(text, '='); equals >= 0 {
			if flag := command.flag(text); flag != nil {
				return valueCandidates(start+equals+1, text[equals+1:], flag, m)
			}
		}
		var candidates []Candidate
		for _, flag := range command.Flags {
			if flag.Long == "" {
				continue
			}
			long := "--" + flag.Long
			if strings.HasPrefix(long, text) {
				candidates = append(candidates, Candidate{Text: long, Help: flag.Help, Space: true})
			}
		}
		return Completion{Start: start, End: cursor, Candidates: candidates}
	}
	if len(before) > taken {
		previous := before[len(before)-1]
		if !previous.Quoted && strings.HasPrefix(previous.Text, "-") && !strings.Contains(previous.Text, "=") {
			if flag := command.flag(previous.Text); flag != nil && flag.TakesValue {
				return valueCandidates(start, text, flag, m)
			}
		}
	}
	if taken == len(before) && len(command.Subcommands) > 0 {
		if candidates := commandCandidates(command.Subcommands, text); len(candidates) > 0 {
			return Completion{Start: start, End: cursor, Candidates: candidates}
		}
	}
	switch {
	case command.Name == "run":
		return specCandidates(start, text, m, true)
	case command.Name == "help":
		return Completion{Start: start, End: cursor, Candidates: commandCandidates(m.Commands, text)}
	case isPath(text):
		return Completion{Start: start, End: cursor, Candidates: files(text)}
	}
	return Completion{}
}

// CommonPrefix is the longest start every candidate shares.
func CommonPrefix(candidates []Candidate) string {
	if len(candidates) == 0 {
		return ""
	}
	first := candidates[0].Text
	length := len(first)
	for _, candidate := range candidates[1:] {
		matched := 0
		other := candidate.Text
		for at, a := range first {
			if at >= length || other == "" {
				break
			}
			b, size := utf8.DecodeRuneInString(other)
			if a != b {
				break
			}
			other = other[size:]
			_, width := utf8.DecodeRuneInString(first[at:])
			matched = at + width
		}
		length = matched
	}
	return first[:length]
}

// Hint is a line of help for where the cursor is: the flag being typed or given a value, else the command. False when
// the line names no command.
func (m *Model) Hint(line string, cursor int) (string, bool) {
	head := line[:cursor]
	words := Words(head)
	command, taken := m.context(words)
	if command == nil {
		return "", false
	}
	typing := !endsWithWhitespace(head)
	rest := words[taken:]
	var flagWord *Word
	if len(rest) > 0 {
		last := rest[len(rest)-1]
		switch {
		case strings.HasPrefix(last.Text, "-"):
			flagWord = &last
		case typing && len(words) >= taken+2:
			previous := words[len(words)-2]
			if strings.HasPrefix(previous.Text, "-") {
				if flag := command.flag(previous.Text); flag != nil && flag.TakesValue {
					flagWord = &previous
				}
			}
		}
	}
	if flagWord != nil {
		if flag := command.flag(flagWord.Text); flag != nil {
			name := "--" + flag.Long
			if flag.Long == "" {
				short := flag.Short
				if short == 0 {
					short = '?'
				}
				name = "-" + string(short)
			}
			return name + ": " + flag.Help, true
		}
	}
	return command.Name + ": " + command.About, true
}
