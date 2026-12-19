// Package clap is the part of Rust's clap 4 the azaleajs command line uses, reproduced so that the Go build parses,
// explains and refuses a command line exactly as the Rust build did: the same help text, the same error messages and
// usage lines, and the same exit codes (0 for help and version, 2 for every usage error).
package clap

import (
	"slices"
	"strings"
)

type PossibleValue struct {
	Name string
	Help string
}

type Arg struct {
	ID         string
	Long       string
	Short      rune
	ValueName  string
	TakesValue bool
	Help       string
	Positional bool
	Last       bool
	Multiple   bool
	Required   bool
	Default    string
	HasDefault bool
	Env        string
	Values     []PossibleValue
	Delimiter  rune
	Validate   func(string) error

	help    bool
	version bool
}

type Command struct {
	Name      string
	About     string
	AfterHelp string
	Version   string
	Args      []*Arg
	Commands  []*Command

	SubcommandRequired           bool
	ArgsConflictsWithSubcommands bool
	ArgRequiredElseHelp          bool

	parent      *Command
	helpCommand bool
	built       bool
}

func (c *Command) Build() *Command {
	if c.built {
		return c
	}
	c.built = true
	if !c.helpCommand {
		c.Args = append(c.Args, &Arg{ID: "help", Long: "help", Short: 'h', Help: "Print help", help: true})
		if c.Version != "" {
			c.Args = append(c.Args, &Arg{ID: "version", Long: "version", Short: 'V', Help: "Print version", version: true})
		}
	}
	if len(c.Commands) > 0 {
		help := &Command{
			Name:        "help",
			About:       "Print this message or the help of the given subcommand(s)",
			helpCommand: true,
			Args: []*Arg{{ID: "subcommand", ValueName: "COMMAND", Positional: true, Multiple: true,
				Help: "Print help for the subcommand(s)", TakesValue: true}},
		}
		c.Commands = append(c.Commands, help)
	}
	for _, sub := range c.Commands {
		sub.parent = c
		sub.Build()
	}
	return c
}

func (c *Command) Path() string {
	if c.parent == nil {
		return c.Name
	}
	return c.parent.Path() + " " + c.Name
}

func (c *Command) Root() *Command {
	if c.parent == nil {
		return c
	}
	return c.parent.Root()
}

func (c *Command) Find(name string) *Command {
	for _, sub := range c.Commands {
		if sub.Name == name {
			return sub
		}
	}
	return nil
}

func (c *Command) Visible() []*Command {
	var out []*Command
	for _, sub := range c.Commands {
		if !sub.helpCommand {
			out = append(out, sub)
		}
	}
	return out
}

func (c *Command) positionals() []*Arg {
	return c.args(true)
}

func (c *Command) options() []*Arg {
	return c.args(false)
}

func (c *Command) args(positional bool) []*Arg {
	var out []*Arg
	for _, arg := range c.Args {
		if arg.Positional == positional {
			out = append(out, arg)
		}
	}
	return out
}

func (c *Command) names() []string {
	var names []string
	for _, sub := range c.Commands {
		names = append(names, sub.Name)
	}
	return names
}

func (c *Command) long(name string) *Arg {
	for _, arg := range c.Args {
		if !arg.Positional && arg.Long == name {
			return arg
		}
	}
	return nil
}

func (c *Command) short(name rune) *Arg {
	for _, arg := range c.Args {
		if !arg.Positional && arg.Short == name {
			return arg
		}
	}
	return nil
}

func (a *Arg) valueName() string {
	if a.ValueName != "" {
		return a.ValueName
	}
	return strings.ToUpper(a.ID)
}

func (a *Arg) String() string {
	if a.Positional {
		return a.positional(false)
	}
	var name string
	if a.Long != "" {
		name = "--" + a.Long
	} else {
		name = "-" + string(a.Short)
	}
	if a.TakesValue {
		name += " <" + a.valueName() + ">"
	}
	return name
}

func (a *Arg) positional(required bool) string {
	name := a.valueName()
	var text string
	if required || a.Required {
		text = "<" + name + ">"
	} else {
		text = "[" + name + "]"
	}
	if a.Multiple {
		text += "..."
	}
	return text
}

func (a *Arg) spec() string {
	return a.styledSpec(style{})
}

func (a *Arg) valuesHaveHelp() bool {
	return slices.ContainsFunc(a.Values, func(value PossibleValue) bool { return value.Help != "" })
}

func (c *Command) longHelpExists() bool {
	return slices.ContainsFunc(c.Args, (*Arg).valuesHaveHelp)
}
