package clap

import (
	"os"
	"slices"
	"sort"
	"strings"
)

type Matches struct {
	Command *Command
	values  map[*Arg][]string
	order   []*Arg
	Sub     *Matches
}

func newMatches(command *Command) *Matches {
	return &Matches{Command: command, values: map[*Arg][]string{}}
}

func (m *Matches) arg(id string) *Arg {
	for _, arg := range m.Command.Args {
		if arg.ID == id {
			return arg
		}
	}
	panic("clap: no arg " + id + " on " + m.Command.Path())
}

func (m *Matches) Given(id string) bool {
	_, ok := m.values[m.arg(id)]
	return ok
}

func (m *Matches) Values(id string) []string {
	arg := m.arg(id)
	if values, ok := m.values[arg]; ok {
		return values
	}
	if arg.Env != "" {
		if value, ok := os.LookupEnv(arg.Env); ok {
			return []string{value}
		}
	}
	if arg.HasDefault {
		return []string{arg.Default}
	}
	return nil
}

func (m *Matches) Value(id string) (string, bool) {
	values := m.Values(id)
	if len(values) == 0 {
		return "", false
	}
	return values[0], true
}

type Kind int

const (
	KindHelp Kind = iota
	KindVersion
	KindHelpError
	KindError
)

type Error struct {
	Kind   Kind
	render func(s style) string
}

func (e *Error) Text(styled bool) string {
	return e.render(style{on: styled})
}

func (e *Error) ExitCode() int {
	if e.Stdout() {
		return 0
	}
	return 2
}

func (e *Error) Stdout() bool {
	return e.Kind == KindHelp || e.Kind == KindVersion
}

func helpError(command *Command, long bool, kind Kind) *Error {
	return &Error{Kind: kind, render: func(s style) string { return command.Help(long, s.on) }}
}

type failure struct {
	message    func(s style) string
	values     []string
	similar    []string
	similarFor string
	tips       []func(s style) string
	usageOf    func(s style) []string
}

func (f failure) error() *Error {
	return &Error{Kind: KindError, render: func(s style) string {
		var out strings.Builder
		out.WriteString(s.err("error:") + " " + f.message(s))
		if len(f.values) > 0 {
			quoted := make([]string, len(f.values))
			for index, value := range f.values {
				quoted[index] = s.valid(quoteIfBlank(value))
			}
			out.WriteString("\n" + tab + "[possible values: " + strings.Join(quoted, ", ") + "]")
		}
		suggested := false
		if len(f.similar) > 0 {
			out.WriteString("\n\n")
			suggested = true
			names := make([]string, len(f.similar))
			for index, name := range f.similar {
				names[index] = "'" + s.valid(name) + "'"
			}
			if len(f.similar) == 1 {
				out.WriteString(tab + s.valid("tip:") + " a similar " + f.similarFor + " exists: " + names[0])
			} else {
				out.WriteString(tab + s.valid("tip:") + " some similar " + f.similarFor + "s exist: " + strings.Join(names, ", "))
			}
		}
		if len(f.tips) > 0 {
			if !suggested {
				out.WriteString("\n")
			}
			for _, tip := range f.tips {
				out.WriteString("\n" + tab + s.valid("tip:") + " " + tip(s))
			}
		}
		if f.usageOf != nil {
			out.WriteString("\n\n" + usageBlock(f.usageOf(s), s))
		}
		out.WriteString("\n\nFor more information, try '" + s.literal("--help") + "'.\n")
		return out.String()
	}}
}

type pending struct {
	arg    *Arg
	values []string
}

type parser struct {
	command  *Command
	matches  *Matches
	pending  *pending
	reacted  map[*Arg]bool
	filled   map[*Arg]bool
	trailing bool
	helpLong bool
}

func Parse(root *Command, args []string) (*Matches, *Error) {
	root.Build()
	return parseCommand(root, args)
}

func parseCommand(command *Command, args []string) (*Matches, *Error) {
	p := &parser{command: command, matches: newMatches(command), reacted: map[*Arg]bool{}, filled: map[*Arg]bool{}}
	if err := p.run(args); err != nil {
		return nil, err
	}
	return p.matches, nil
}

func (p *parser) start(arg *Arg) {
	if _, ok := p.matches.values[arg]; !ok {
		p.matches.values[arg] = nil
		p.matches.order = append(p.matches.order, arg)
	}
}

func (p *parser) used() []*Arg {
	return append([]*Arg(nil), p.matches.order...)
}

func (p *parser) resolve() *Error {
	if p.pending == nil {
		return nil
	}
	waiting := p.pending
	p.pending = nil
	return p.react(waiting.arg, waiting.values, true)
}

func (p *parser) invalidValue(arg *Arg, value string, problem string) *Error {
	return failure{message: func(s style) string {
		text := "invalid value '" + s.invalid(value) + "' for '" + s.literal(arg.String()) + "'"
		if problem != "" {
			text += ": " + problem
		}
		return text
	}}.error()
}

func (p *parser) react(arg *Arg, values []string, withValues bool) *Error {
	if err := p.resolve(); err != nil {
		return err
	}
	if arg.help {
		return helpError(p.command, p.helpLong, KindHelp)
	}
	if arg.version {
		root := p.command.Root()
		return &Error{Kind: KindVersion, render: func(style) string { return root.Name + " " + root.Version + "\n" }}
	}
	if p.reacted[arg] && !arg.Multiple {
		return failure{message: func(s style) string {
			return "the argument '" + s.literal(arg.String()) + "' cannot be used multiple times"
		}, usageOf: p.command.usageLines}.error()
	}
	p.reacted[arg] = true
	p.start(arg)
	if !arg.TakesValue {
		p.matches.values[arg] = append(p.matches.values[arg], "true")
		return nil
	}
	if withValues && len(values) == 0 {
		names := valueNames(arg)
		return failure{message: func(s style) string {
			return "a value is required for '" + s.literal(arg.String()) + "' but none was supplied"
		}, values: names}.error()
	}
	for _, raw := range values {
		parts := []string{raw}
		if arg.Delimiter != 0 {
			parts = strings.Split(raw, string(arg.Delimiter))
		}
		for _, value := range parts {
			if len(arg.Values) > 0 && !slices.Contains(valueNames(arg), value) {
				return notPossible(arg, value)
			}
			if arg.Validate != nil {
				if problem := arg.Validate(value); problem != nil {
					return p.invalidValue(arg, value, problem.Error())
				}
			}
			p.matches.values[arg] = append(p.matches.values[arg], value)
		}
	}
	return nil
}

func valueNames(arg *Arg) []string {
	names := make([]string, len(arg.Values))
	for index, value := range arg.Values {
		names[index] = value.Name
	}
	return names
}

func notPossible(arg *Arg, value string) *Error {
	names := valueNames(arg)
	return failure{
		message: func(s style) string {
			return "invalid value '" + s.invalid(value) + "' for '" + s.literal(arg.String()) + "'"
		},
		values:     names,
		similar:    lastSimilar(value, names),
		similarFor: "value",
	}.error()
}

func lastSimilar(value string, candidates []string) []string {
	similar := didYouMean(value, candidates)
	if len(similar) == 0 {
		return nil
	}
	return similar[len(similar)-1:]
}

func didYouMean(value string, candidates []string) []string {
	type scored struct {
		score float64
		name  string
	}
	var found []scored
	for _, candidate := range candidates {
		if score := jaro(value, candidate); score > 0.7 {
			found = append(found, scored{score, candidate})
		}
	}
	sort.SliceStable(found, func(a, b int) bool { return found[a].score < found[b].score })
	out := make([]string, len(found))
	for index, item := range found {
		out[index] = item.name
	}
	return out
}

func jaro(a, b string) float64 {
	left, right := []rune(a), []rune(b)
	if len(left) == 0 && len(right) == 0 {
		return 1
	}
	if len(left) == 0 || len(right) == 0 {
		return 0
	}
	searchRange := max(len(left), len(right)) / 2
	if searchRange > 0 {
		searchRange--
	}
	leftFlags := make([]bool, len(left))
	rightFlags := make([]bool, len(right))
	matches := 0
	for i, l := range left {
		low := 0
		if i > searchRange {
			low = i - searchRange
		}
		high := min(len(right), i+searchRange+1)
		for j := low; j < high; j++ {
			if l == right[j] && !rightFlags[j] {
				leftFlags[i], rightFlags[j] = true, true
				matches++
				break
			}
		}
	}
	if matches == 0 {
		return 0
	}
	transpositions := 0
	j := 0
	for i, l := range left {
		if !leftFlags[i] {
			continue
		}
		for !rightFlags[j] {
			j++
		}
		if l != right[j] {
			transpositions++
		}
		j++
	}
	transpositions /= 2
	m := float64(matches)
	return (m/float64(len(left)) + m/float64(len(right)) + (m-float64(transpositions))/m) / 3
}
