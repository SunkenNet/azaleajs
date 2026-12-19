package clap

import "strings"

func (p *parser) longNames() []string {
	var names []string
	for _, arg := range p.command.Args {
		if !arg.Positional && arg.Long != "" {
			names = append(names, arg.Long)
		}
	}
	return names
}

func (p *parser) unknownLong(token, name string) *Error {
	_ = p.resolve()
	var similar []string
	if found := didYouMean(name, p.longNames()); len(found) > 0 {
		suggested := p.command.long(found[len(found)-1])
		p.start(suggested)
		similar = []string{"--" + suggested.Long}
	}
	used := p.used()
	var tips []func(style) string
	if len(similar) == 0 && !p.trailing && len(p.command.positionals()) > 0 {
		tips = append(tips, trailingTip(token))
	}
	f := failure{
		message:    func(s style) string { return "unexpected argument '" + s.invalid(token) + "' found" },
		similar:    similar,
		similarFor: "argument",
		tips:       tips,
	}
	if len(used) == 0 {
		f.usageOf = p.command.usageLines
	} else {
		f.usageOf = func(s style) []string { return p.command.smartUsage(used, s) }
	}
	return f.error()
}

func trailingTip(token string) func(style) string {
	return func(s style) string {
		return "to pass '" + s.invalid(token) + "' as a value, use '" + s.valid("-- "+token) + "'"
	}
}

func (p *parser) unknown(token string, tip bool) *Error {
	_ = p.resolve()
	var tips []func(style) string
	if tip {
		tips = append(tips, trailingTip(token))
	}
	return failure{
		message: func(s style) string { return "unexpected argument '" + s.invalid(token) + "' found" },
		tips:    tips,
		usageOf: p.command.usageLines,
	}.error()
}

func (p *parser) run(args []string) *Error {
	command := p.command
	if command.ArgRequiredElseHelp && len(args) == 0 {
		return helpError(command, false, KindHelpError)
	}
	for index := 0; index < len(args); index++ {
		token := args[index]
		if !p.trailing {
			if token == "--" {
				p.trailing = true
				continue
			}
			if name, ok := strings.CutPrefix(token, "--"); ok {
				if err := p.parseLong(token, name); err != nil {
					return err
				}
				continue
			}
			if strings.HasPrefix(token, "-") && len(token) > 1 {
				if err := p.parseShort(token); err != nil {
					return err
				}
				continue
			}
			if p.pending != nil && !p.pending.arg.Positional && len(p.pending.values) == 0 {
				p.pending.values = append(p.pending.values, token)
				continue
			}
			if len(command.Commands) > 0 {
				if sub := command.Find(token); sub != nil {
					return p.descend(sub, args[index+1:])
				}
				if len(command.positionals()) == 0 {
					return p.unrecognized(command, token)
				}
			}
		}
		if err := p.positional(token); err != nil {
			return err
		}
	}
	if err := p.resolve(); err != nil {
		return err
	}
	return p.finish()
}

func (p *parser) parseLong(token, rest string) *Error {
	name, value, attached := strings.Cut(rest, "=")
	arg := p.command.long(name)
	if arg == nil {
		return p.unknownLong(token, name)
	}
	if arg.TakesValue {
		if attached {
			return p.react(arg, []string{value}, true)
		}
		if err := p.resolve(); err != nil {
			return err
		}
		p.start(arg)
		p.pending = &pending{arg: arg}
		return nil
	}
	if attached {
		used := append(p.used(), arg)
		_ = p.resolve()
		return failure{
			message: func(s style) string {
				return "unexpected value '" + s.invalid(value) + "' for '" + s.literal(arg.String()) +
					"' found; no more were expected"
			},
			usageOf: func(s style) []string { return p.command.smartUsage(used, s) },
		}.error()
	}
	p.helpLong = true
	return p.react(arg, nil, false)
}

func (p *parser) parseShort(token string) *Error {
	runes := []rune(token[1:])
	for index, char := range runes {
		arg := p.command.short(char)
		if arg == nil {
			return p.unknown("-"+string(char), !p.trailing && len(p.command.positionals()) > 0)
		}
		if !arg.TakesValue {
			p.helpLong = false
			if err := p.react(arg, nil, false); err != nil {
				return err
			}
			continue
		}
		rest := strings.TrimPrefix(string(runes[index+1:]), "=")
		if index+1 < len(runes) {
			return p.react(arg, []string{rest}, true)
		}
		if err := p.resolve(); err != nil {
			return err
		}
		p.start(arg)
		p.pending = &pending{arg: arg}
		return nil
	}
	return nil
}

func (p *parser) positional(token string) *Error {
	if p.pending != nil && p.pending.arg.Positional && p.pending.arg.Multiple {
		p.pending.values = append(p.pending.values, token)
		return nil
	}
	for _, arg := range p.command.positionals() {
		if p.filled[arg] || (arg.Last && !p.trailing) {
			continue
		}
		if err := p.resolve(); err != nil {
			return err
		}
		p.pending = &pending{arg: arg, values: []string{token}}
		if !arg.Multiple {
			p.filled[arg] = true
		}
		return nil
	}
	return p.unknown(token, false)
}

func (p *parser) unrecognized(command *Command, token string) *Error {
	return failure{
		message:    func(s style) string { return "unrecognized subcommand '" + s.invalid(token) + "'" },
		similar:    didYouMean(token, command.names()),
		similarFor: "subcommand",
		usageOf:    command.usageLines,
	}.error()
}

func (p *parser) descend(sub *Command, rest []string) *Error {
	if err := p.resolve(); err != nil {
		return err
	}
	if p.command.ArgsConflictsWithSubcommands && len(p.matches.order) > 0 {
		prior := p.matches.order
		return failure{
			message: func(s style) string {
				text := "the subcommand '" + s.invalid(sub.Name) + "' cannot be used with "
				if len(prior) == 1 {
					return text + "'" + s.literal(prior[0].String()) + "'"
				}
				return text + "one or more of the other specified arguments"
			},
			usageOf: p.command.usageLines,
		}.error()
	}
	if sub.helpCommand {
		return p.helpCommand(rest)
	}
	matches, err := parseCommand(sub, rest)
	if err != nil {
		return err
	}
	p.matches.Sub = matches
	return p.finish()
}

func (p *parser) helpCommand(rest []string) *Error {
	target := p.command
	for _, name := range rest {
		if strings.HasPrefix(name, "-") && len(name) > 1 {
			return failure{
				message: func(s style) string { return "unexpected argument '" + s.invalid(name) + "' found" },
				usageOf: func(s style) []string { return []string{s.literal(p.command.Path()+" help") + " [COMMAND]..."} },
			}.error()
		}
		sub := target.Find(name)
		if sub == nil || sub.helpCommand && target != p.command {
			return p.unrecognized(target, name)
		}
		target = sub
	}
	return helpError(target, true, KindHelp)
}

func (p *parser) finish() *Error {
	command := p.command
	var missing []*Arg
	for _, arg := range command.Args {
		if arg.Required {
			if _, ok := p.matches.values[arg]; !ok {
				missing = append(missing, arg)
			}
		}
	}
	if len(missing) > 0 {
		used := p.used()
		return failure{
			message: func(s style) string {
				text := "the following required arguments were not provided:"
				for _, arg := range missing {
					text += "\n" + tab + s.valid(arg.String())
				}
				return text
			},
			usageOf: func(s style) []string { return command.smartUsage(used, s) },
		}.error()
	}
	if command.SubcommandRequired && p.matches.Sub == nil {
		names := command.names()
		return failure{
			message: func(s style) string {
				return "'" + s.invalid(command.Path()) + "' requires a subcommand but one was not provided" +
					"\n" + tab + "[subcommands: " + strings.Join(names, ", ") + "]"
			},
			usageOf: p.command.usageLines,
		}.error()
	}
	return nil
}
