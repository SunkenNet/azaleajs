package clap

import (
	"os"
	"strings"
	"unicode/utf8"
)

const (
	termWidth      = 100
	tab            = "  "
	nextLineIndent = "          "
)

type style struct {
	on bool
}

func (s style) wrap(code, text string) string {
	if !s.on || text == "" {
		return text
	}
	return code + text + "\x1b[0m"
}

func (s style) header(text string) string  { return s.wrap("\x1b[1m\x1b[4m", text) }
func (s style) literal(text string) string { return s.wrap("\x1b[1m", text) }
func (s style) err(text string) string     { return s.wrap("\x1b[1m\x1b[31m", text) }
func (s style) valid(text string) string   { return s.wrap("\x1b[32m", text) }
func (s style) invalid(text string) string { return s.wrap("\x1b[33m", text) }

func width(text string) int {
	return utf8.RuneCountInString(text)
}

func (a *Arg) styledSpec(s style) string {
	if a.Positional {
		return s.literal(a.positional(false))
	}
	var text string
	if a.Short != 0 {
		text = s.literal("-" + string(a.Short))
		if a.Long != "" {
			text += ", "
		}
	} else if a.Long != "" {
		text = "    "
	}
	if a.Long != "" {
		text += s.literal("--" + a.Long)
	}
	if a.TakesValue {
		text += " <" + a.valueName() + ">"
	}
	return text
}

func (c *Command) helpText(a *Arg, useLong bool) string {
	if a.help && c.longHelpExists() {
		if useLong {
			return "Print help (see a summary with '-h')"
		}
		return "Print help (see more with '--help')"
	}
	return a.Help
}

func quoteIfBlank(text string) string {
	if strings.ContainsAny(text, " \t\n\r") {
		return "\"" + strings.ReplaceAll(text, "\"", "\\\"") + "\""
	}
	return text
}

func (c *Command) specVals(a *Arg, useLong bool) string {
	var vals []string
	if a.Env != "" {
		value, _ := os.LookupEnv(a.Env)
		vals = append(vals, "[env: "+a.Env+"="+value+"]")
	}
	if a.TakesValue && a.HasDefault {
		vals = append(vals, "[default: "+quoteIfBlank(a.Default)+"]")
	}
	if len(a.Values) > 0 && !(useLong && a.valuesHaveHelp()) {
		names := make([]string, len(a.Values))
		for index, value := range a.Values {
			names[index] = quoteIfBlank(value.Name)
		}
		vals = append(vals, "[possible values: "+strings.Join(names, ", ")+"]")
	}
	if useLong {
		return strings.Join(vals, "\n")
	}
	return strings.Join(vals, " ")
}

func indentLines(text, indent string) string {
	return strings.ReplaceAll(text, "\n", "\n"+indent)
}

func (c *Command) writeArgs(out *strings.Builder, args []*Arg, useLong bool, s style) {
	longest := 2
	for _, arg := range args {
		longest = max(longest, width(arg.spec()))
	}
	nextLine := useLong
	if !nextLine {
		for _, arg := range args {
			taken := longest + 4
			helpWidth := width(c.helpText(arg, useLong)) + width(c.specVals(arg, useLong))
			if termWidth >= taken && float32(taken)/float32(termWidth) > 0.40 && helpWidth > termWidth-taken {
				nextLine = true
			}
		}
	}
	for index, arg := range args {
		if index > 0 {
			out.WriteString("\n")
			if nextLine && useLong {
				out.WriteString("\n")
			}
		}
		out.WriteString(tab)
		out.WriteString(arg.styledSpec(s))
		spaces := longest + 4
		if nextLine {
			out.WriteString("\n" + nextLineIndent)
			spaces = len(nextLineIndent)
		} else {
			out.WriteString(strings.Repeat(" ", longest+2-width(arg.spec())))
		}
		help := c.helpText(arg, useLong)
		vals := c.specVals(arg, useLong)
		if vals != "" {
			if help != "" {
				if useLong {
					help += "\n\n"
				} else {
					help += " "
				}
			}
			help += vals
		}
		indent := strings.Repeat(" ", spaces)
		out.WriteString(indentLines(help, indent))
		if useLong && arg.valuesHaveHelp() {
			names := 0
			for _, value := range arg.Values {
				names = max(names, width(value.Name))
			}
			if help != "" {
				out.WriteString("\n\n" + indent)
			}
			out.WriteString("Possible values:")
			for _, value := range arg.Values {
				out.WriteString("\n" + indent + "- " + s.literal(value.Name))
				if value.Help != "" {
					out.WriteString(": " + strings.Repeat(" ", names-width(value.Name)) + value.Help)
				}
			}
		}
	}
}

func (c *Command) needsOptionsTag() bool {
	for _, arg := range c.options() {
		if arg.help || arg.version || arg.Required {
			continue
		}
		return true
	}
	return false
}

func (c *Command) usageLines(s style) []string {
	name := s.literal(c.Path())
	line := name
	if c.needsOptionsTag() {
		line += " [OPTIONS]"
	}
	for _, arg := range c.options() {
		if arg.Required {
			line += " " + s.literal(arg.String())
		}
	}
	for _, arg := range c.positionals() {
		switch {
		case arg.Last:
			line += " [-- " + "<" + arg.valueName() + ">..." + "]"
		default:
			line += " " + s.literal(arg.positional(false))
		}
	}
	if len(c.Commands) == 0 {
		return []string{line}
	}
	switch {
	case c.ArgsConflictsWithSubcommands && !c.SubcommandRequired:
		return []string{line, name + " <COMMAND>"}
	case c.SubcommandRequired:
		return []string{line + " <COMMAND>"}
	default:
		return []string{line + " [COMMAND]"}
	}
}

func (c *Command) smartUsage(used []*Arg, s style) []string {
	line := s.literal(c.Path())
	var listed []*Arg
	seen := map[*Arg]bool{}
	add := func(arg *Arg) {
		if !seen[arg] {
			seen[arg] = true
			listed = append(listed, arg)
		}
	}
	for _, arg := range c.Args {
		if arg.Required && !arg.Positional {
			add(arg)
		}
	}
	usedPositional := map[*Arg]bool{}
	for _, arg := range used {
		if arg.Positional {
			usedPositional[arg] = true
			continue
		}
		add(arg)
	}
	for _, arg := range listed {
		line += " " + s.literal(arg.String())
	}
	for _, arg := range c.positionals() {
		if arg.Last {
			line += " [-- <" + arg.valueName() + ">...]"
			continue
		}
		line += " " + s.literal(arg.positional(usedPositional[arg]))
	}
	if c.SubcommandRequired {
		line += " <COMMAND>"
	}
	return []string{line}
}

func usageBlock(lines []string, s style) string {
	return s.header("Usage:") + " " + strings.Join(lines, "\n       ")
}

func (c *Command) Help(long bool, styled bool) string {
	s := style{on: styled}
	useLong := long && c.longHelpExists()
	var out strings.Builder
	if c.About != "" {
		out.WriteString(c.About + "\n\n")
	}
	out.WriteString(usageBlock(c.usageLines(s), s))
	var sections []string
	if commands := c.Commands; len(commands) > 0 {
		var section strings.Builder
		section.WriteString(s.header("Commands:") + "\n")
		longest := 0
		for _, sub := range commands {
			longest = max(longest, width(sub.Name))
		}
		for index, sub := range commands {
			if index > 0 {
				section.WriteString("\n")
			}
			section.WriteString(tab + s.literal(sub.Name) + strings.Repeat(" ", longest+2-width(sub.Name)) + sub.About)
		}
		sections = append(sections, section.String())
	}
	for index, args := range [][]*Arg{c.positionals(), c.options()} {
		if len(args) > 0 {
			var section strings.Builder
			section.WriteString(s.header([]string{"Arguments:", "Options:"}[index]) + "\n")
			c.writeArgs(&section, args, useLong, s)
			sections = append(sections, section.String())
		}
	}
	if len(sections) > 0 {
		out.WriteString("\n\n")
		out.WriteString(strings.TrimSuffix(strings.Join(sections, "\n\n"), "\n"))
	}
	if c.AfterHelp != "" {
		out.WriteString("\n\n" + c.AfterHelp)
	}
	out.WriteString("\n")
	return out.String()
}
