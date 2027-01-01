package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"azaleajs/internal/cli/agents"
	"azaleajs/internal/cli/clap"
	"azaleajs/internal/cli/common"
	"azaleajs/internal/cli/highlight"
	"azaleajs/internal/cli/update"
)

const runExamples = `Examples:
  azaleajs run smoke                                  a scenario (azaleajs list shows them)
  azaleajs run wanderer:3,miner:2 --duration 2m       an ad hoc crowd
  azaleajs run --mix wanderer:3,explorer:1,miner:1 --count 500 --join-rate 20 --threads 8
  azaleajs run ./my-scenario.js --server play.example.net
  azaleajs run survival:50 --rejoin 10s --prometheus-port 9400 --mcp-port 7777
  azaleajs run --mix idle:9,wanderer:1 -n 300 --ramp 25:2m --hold 10m   25 more bots every 2 minutes

Durations are 90s, 2m, 1h, 500ms or plain seconds. Exit status: 0 when the run passed, 1 when it failed or broke,
2 for a command line error.`

func validateDuration(text string) error {
	_, err := common.ParseDuration(text)
	return err
}

func validateRamp(text string) error {
	_, err := common.ParseRamp(text)
	return err
}

func rustUint(bits int) func(string) error {
	return func(text string) error {
		_, err := parseRustUint(text, bits)
		return err
	}
}

// rustDigits checks text as Rust's integer from_str does before it reads the value: a sign, then only digits.
func rustDigits(text string, signed bool) (string, error) {
	if text == "" {
		return "", errors.New("cannot parse integer from empty string")
	}
	digits := text
	if text[0] == '+' || signed && text[0] == '-' {
		digits = text[1:]
	}
	if digits == "" || strings.ContainsFunc(digits, func(c rune) bool { return c < '0' || c > '9' }) {
		return "", errors.New("invalid digit found in string")
	}
	return digits, nil
}

func parseRustUint(text string, bits int) (uint64, error) {
	digits, err := rustDigits(text, false)
	if err != nil {
		return 0, err
	}
	value, ok := common.ParseUint(digits, bits)
	if !ok {
		return 0, errors.New("number too large to fit in target type")
	}
	return value, nil
}

func rustRanged(most int64) func(string) error {
	return func(text string) error {
		value, err := parseRustInt(text)
		if err != nil {
			return err
		}
		if value < 0 || value > most {
			return fmt.Errorf("%d is not in 0..=%d", value, most)
		}
		return nil
	}
}

func parseRustInt(text string) (int64, error) {
	if _, err := rustDigits(text, true); err != nil {
		return 0, err
	}
	value, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		if text[0] == '-' {
			return 0, errors.New("number too small to fit in target type")
		}
		return 0, errors.New("number too large to fit in target type")
	}
	return value, nil
}

func validateFloat(text string) error {
	if text == "" {
		return errors.New("cannot parse float from empty string")
	}
	if !highlight.ParsesAsF64(text) {
		return errors.New("invalid float literal")
	}
	return nil
}

func connectSpec() []*clap.Arg {
	return []*clap.Arg{
		{ID: "edition", Long: "edition", TakesValue: true, Default: "java", HasDefault: true,
			Help:   "Java (azalea) or a headless Bedrock player (offline loopback BDS)",
			Values: []clap.PossibleValue{{Name: "java"}, {Name: "bedrock"}}},
		{ID: "server", Long: "server", TakesValue: true, ValueName: "HOST[:PORT]", Env: "AZALEAJS_SERVER",
			Help: "Server address. Java defaults to localhost:25565. Bedrock defaults to 127.0.0.1:19132"},
		{ID: "bedrock_assets", Long: "bedrock-assets", TakesValue: true, ValueName: "DIR|ZIP", Env: "AZALEAJS_BEDROCK_ASSETS",
			Help: "A copy of Bedrock's vanilla resource pack (an unpacked bedrock-samples, its resource_pack folder, or a zip of one) to put under the server's packs: textures, models, names of sounds, and the client's own screens"},
		{ID: "auth", Long: "auth", TakesValue: true, Default: "offline", HasDefault: true,
			Help:   "How the bots log in: offline (any name, on an offline-mode server) or microsoft (--email)",
			Values: []clap.PossibleValue{{Name: "offline"}, {Name: "microsoft"}}},
		{ID: "email", Long: "email", TakesValue: true,
			Help: "The Microsoft account for --auth microsoft (device-code login, cached)"},
		{ID: "view_distance", Long: "view-distance", TakesValue: true, Default: "4", HasDefault: true,
			Help: "Render distance sent to the server, in chunks", Validate: rustRanged(255)},
	}
}

func durationArg(id, help string, def string) *clap.Arg {
	arg := &clap.Arg{ID: id, Long: strings.ReplaceAll(id, "_", "-"), TakesValue: true, Help: help, Validate: validateDuration}
	if def != "" {
		arg.Default, arg.HasDefault = def, true
	}
	return arg
}

func flag(id, help string) *clap.Arg {
	return &clap.Arg{ID: id, Long: strings.ReplaceAll(id, "_", "-"), Help: help}
}

func agentArg(help string) *clap.Arg {
	return &clap.Arg{ID: "agent", Long: "agent", TakesValue: true, ValueName: "AGENT,...", Multiple: true, Delimiter: ',',
		Values: agentValues(), Help: help}
}

func runCommandSpec() *clap.Command {
	args := []*clap.Arg{{ID: "spec", Positional: true, TakesValue: true,
		Help: "A scenario name, an ad hoc crowd `archetype[:count],...`, or a .js/.ts file (a scenario, an archetype class, or a script that creates its own bots)"}}
	args = append(args, connectSpec()...)
	args = append(args,
		&clap.Arg{ID: "mix", Long: "mix", TakesValue: true, ValueName: "ARCHETYPE:WEIGHT,...",
			Help: "A weighted mix `archetype[:weight],...` of --count bots (instead of a spec)"},
		&clap.Arg{ID: "count", Long: "count", Short: 'n', TakesValue: true, Validate: rustUint(64),
			Help: "Bots to run: with --mix the crowd size; with an archetype file or a crowd item without a count, how many run it"},
		&clap.Arg{ID: "threads", Long: "threads", TakesValue: true, Default: "4", HasDefault: true, Validate: rustUint(64),
			Help: "Runtime threads; each hosts its share of the bots on an engine of its own"},
		durationArg("duration", "How long the bots play once the last one started joining [default: the scenario's, else 60s]. With a ramp: the longest the whole run may take from the first join, the ramp stopping where it got to [default: the scenario's, else no limit]", ""),
		&clap.Arg{ID: "ramp", Long: "ramp", TakesValue: true, ValueName: "BOTS:EVERY", Validate: validateRamp,
			Help: "Join in steps: BOTS more bots every EVERY (25:2m) until the crowd (--count) is in. Step k starts k x EVERY after the first join; within a step the join gap and --max-logins pace the logins. A crowd's groups are interleaved so each step has the crowd's shares [default: the scenario's ramp, else all at once]"},
		durationArg("hold", "With a ramp: how long the full crowd plays once the last bot started joining [default: the scenario's, else one step, EVERY]", ""),
		flag("sprint", "Tick as fast as the server's lockstep lets the bots instead of every 50 ms (a server with a ticksync lockstep plugin): every time in the run is virtual, 50 ms a game tick (--duration, the ramp, the joins, the curve, the scripts' clocks). Fails at once against a server that does not lockstep [default: the scenario's sprint]"),
		durationArg("curve_every", "A sample of the curve (players, TPS, ping, kicks by reason, client load) every this long, into the report's `curve` and a CSV beside it (0: none)", "5s"),
		&clap.Arg{ID: "join_rate", Long: "join-rate", TakesValue: true, ValueName: "PER_SECOND", Validate: validateFloat,
			Help: "Logins a second [default: the scenario's join gap, else 10]"},
		&clap.Arg{ID: "max_logins", Long: "max-logins", TakesValue: true, ValueName: "N", Validate: rustUint(64),
			Help: "At most this many logins under way at once; the join gap stretches (x3, x8) while the logins' p99 passes 4 s (8 s)"},
		&clap.Arg{ID: "name", Long: "name", TakesValue: true, ValueName: "PREFIX",
			Help: "Name prefix: the bots are <prefix><index> from 0 [default: the scenario's, else bot_]"},
		&clap.Arg{ID: "seed", Long: "seed", TakesValue: true, Validate: rustUint(64),
			Help: "Seed for the bots' randomness: each bot gets its own stream, the same from run to run (else Math.random)"},
		durationArg("session", "Sessions: a bot plays about this long (log-normal), leaves, and comes back after --rejoin", ""),
		durationArg("rejoin", "A bot that drops (or fails to join) comes back after about this long; drops are counted, not problems", ""),
		&clap.Arg{ID: "options", Long: "option", Short: 'o', TakesValue: true, ValueName: "KEY=VALUE", Multiple: true,
			Help: "Any archetype option, as key=value (the value parsed as JSON when it can be), e.g. -o chatEvery=30"},
		&clap.Arg{ID: "scripts", Long: "scripts", TakesValue: true, ValueName: "DIR", Multiple: true,
			Help: "Folders searched before the bundled scripts (archetypes/, scenarios/, azaleajs/<module> overrides)"},
		flag("watch", "Reload an edited script in a --scripts folder into the running GOAP brains"),
		&clap.Arg{ID: "report", Long: "report", TakesValue: true,
			Help: "Where to write the JSON report [default: .azaleajs/reports/<run>-<time>.json]"},
		flag("json", "Print the report as JSON on stdout instead of the summary table"),
		flag("quiet", "No progress line"),
		durationArg("progress_every", "How often the progress line is printed", "5s"),
		durationArg("ping_every", "How often each bot pings the server for rtt (0: never)", "5s"),
		&clap.Arg{ID: "rcvbuf", Long: "rcvbuf", TakesValue: true, ValueName: "BYTES", Validate: rustRanged(1<<32 - 1),
			Help: "SO_RCVBUF for each bot's socket, in bytes [default: the system's]"},
		// kept so command lines written for the Rust builds still parse
		&clap.Arg{ID: "ecs", Long: "ecs", TakesValue: true, Default: "multi", HasDefault: true,
			Help:   "Ignored (the Rust builds' ECS executor); accepted so their command lines still run",
			Values: []clap.PossibleValue{{Name: "multi"}, {Name: "single"}}},
		&clap.Arg{ID: "prometheus_port", Long: "prometheus-port", TakesValue: true, ValueName: "PORT", Validate: rustRanged(65535),
			Help: "Serve the run's metrics for Prometheus at http://0.0.0.0:<port>/metrics"},
		&clap.Arg{ID: "mcp_port", Long: "mcp-port", TakesValue: true, ValueName: "PORT", Validate: rustRanged(65535),
			Help: "Serve the MCP tools on this run over TCP (newline-delimited JSON-RPC; `azaleajs mcp-bridge` connects stdio)"},
		flag("render", "Open a window that follows the bots (Tab cycles them)"),
		&clap.Arg{ID: "screenshot", Long: "screenshot", TakesValue: true,
			Help: "Save the first Bedrock gameplay frame to a PNG. With Java --render, save a frame and close the window"},
		&clap.Arg{ID: "exit_after_frames", Long: "exit-after-frames", TakesValue: true, Validate: rustRanged(1<<32 - 1),
			Help: "With --render: close the window after this many frames"},
		&clap.Arg{ID: "assets", Long: "assets", TakesValue: true,
			Help: "Client assets folder [default: ~/.cache/azaleajs/assets, fetched on first use]"},
	)
	return &clap.Command{Name: "run", About: "Run bots: a scenario, an archetype crowd, a mix, or a script",
		AfterHelp: runExamples, Args: args}
}

func agentValues() []clap.PossibleValue {
	help := map[string]string{"claude": "Claude Code", "claude-desktop": "Claude Desktop"}
	values := make([]clap.PossibleValue, len(agents.Names))
	for index, name := range agents.Names {
		values[index] = clap.PossibleValue{Name: name, Help: help[name]}
	}
	return values
}

func mcpCommandSpec() *clap.Command {
	args := connectSpec()
	args = append(args,
		&clap.Arg{ID: "scripts", Long: "scripts", TakesValue: true, Default: "scripts", HasDefault: true,
			Help: "The folder scripts are written to and read from (script_* tools); created at the first tool call when missing"},
		&clap.Arg{ID: "threads", Long: "threads", TakesValue: true, Default: "4", HasDefault: true, Validate: rustUint(64)},
		flag("no_watch", "Do not reload an edited script into the running GOAP brains"),
		&clap.Arg{ID: "resource_packs", Long: "resource-packs", TakesValue: true, ValueName: "DIR",
			Help: "A folder of resource packs (zips, or an unpacked pack) mc_screenshot lays over vanilla's textures"},
	)
	install := &clap.Command{Name: "install",
		About: "Register `azaleajs mcp` with the coding agents installed here: Claude Code, Codex, opencode, Cursor, Claude Desktop",
		Args: []*clap.Arg{
			agentArg("Only these agents, installed or not [default: every one found here]"),
			flag("dry_run", "Say what would be run and written, and change nothing"),
			{ID: "mcp_args", ValueName: "MCP_ARGS", Positional: true, Last: true, Multiple: true, TakesValue: true,
				Help: "Arguments the agents start `azaleajs mcp` with, after `--`: -- --server play.example.net --scripts ./bots"},
		}}
	uninstall := &clap.Command{Name: "uninstall", About: "Take `azaleajs mcp` out of the agents it was registered with",
		Args: []*clap.Arg{
			agentArg("Only these agents [default: every one found here]"),
			flag("dry_run", "Say what would be run and written, and change nothing"),
		}}
	return &clap.Command{Name: "mcp",
		About: "An MCP server over stdio: drive players by hand (mc_*), run bots (bots_*), read and write scripts (script_*). `mcp install` registers it with your coding agents",
		Args:  args, Commands: []*clap.Command{install, uninstall}, ArgsConflictsWithSubcommands: true}
}

func Spec() *clap.Command {
	drive := connectSpec()
	drive = append(drive,
		&clap.Arg{ID: "name", Long: "name", TakesValue: true, Default: "driven", HasDefault: true,
			Help: "The driven player's name"},
		&clap.Arg{ID: "listen", Long: "listen", TakesValue: true, Default: "0", HasDefault: true, Validate: rustRanged(65535),
			Help: "Loopback port for the JSON-lines control channel (0 picks one and prints it)"},
		&clap.Arg{ID: "resource_packs", Long: "resource-packs", TakesValue: true, ValueName: "DIR",
			Help: "A folder of resource packs the screenshot lays over vanilla's textures"},
	)
	root := &clap.Command{
		Name:                         "azaleajs",
		About:                        "Minecraft bots on azalea, scripted in JavaScript",
		Version:                      update.Version,
		AfterHelp:                    "With no command, in a terminal: a full-screen command shell (highlighting, completion, several runs at once).",
		ArgsConflictsWithSubcommands: true,
		Args: []*clap.Arg{{ID: "print", Long: "print", Short: 'p', TakesValue: true, ValueName: "LINE",
			Help: `Run one line as the shell would, without the shell: -p "run smoke --duration 30s"`}},
		Commands: []*clap.Command{
			runCommandSpec(),
			{Name: "list", About: "List the archetypes and scenarios (bundled and --scripts)", Args: []*clap.Arg{
				{ID: "scripts", Long: "scripts", TakesValue: true, ValueName: "DIR", Multiple: true},
				{ID: "json", Long: "json"},
			}},
			mcpCommandSpec(),
			{Name: "mcp-bridge", About: "Connect stdio to the MCP port of a running `run --mcp-port`, a line each way",
				Args: []*clap.Arg{
					{ID: "host", Long: "host", TakesValue: true, Default: "127.0.0.1", HasDefault: true,
						Help: "The host of the run's MCP port"},
					{ID: "port", Long: "port", TakesValue: true, Required: true, Validate: rustRanged(65535),
						Help: "The run's MCP port (`run --mcp-port`)"},
				}},
			{Name: "drive", About: "One bot driven over a loopback JSON-lines control channel", Args: drive},
			{Name: "types", About: "Print (or write) the TypeScript types for scripts", Args: []*clap.Arg{
				{ID: "output", Long: "output", Short: 'o', TakesValue: true},
			}},
			{Name: "assets", About: "Client assets for the renderer", SubcommandRequired: true, ArgRequiredElseHelp: true,
				Commands: []*clap.Command{{Name: "fetch", About: "Download the client jar (sha1-checked) and extract its assets",
					Args: []*clap.Arg{
						{ID: "version", Long: "version", TakesValue: true},
						{ID: "dest", Long: "dest", TakesValue: true},
					}}}},
			{Name: "update", About: "Replace this binary with the latest release (or --version), checked against the release's SHA256SUMS",
				Args: []*clap.Arg{
					flag("check", "Only say whether a newer release is out"),
					{ID: "version", Long: "version", TakesValue: true,
						Help: "Install this release (e.g. 0.2.0 or v0.2.0) instead of the latest, even an older one"},
					flag("force", "Reinstall even when this is already the latest release"),
				}},
		},
	}
	return root.Build()
}

func commandInfos(root *clap.Command) []highlight.CommandInfo {
	var out []highlight.CommandInfo
	for _, sub := range root.Visible() {
		out = append(out, commandInfo(sub))
	}
	return out
}

func commandInfo(command *clap.Command) highlight.CommandInfo {
	info := highlight.CommandInfo{Name: command.Name, About: command.About}
	for _, arg := range command.Args {
		if arg.Positional {
			continue
		}
		var values []string
		for _, value := range arg.Values {
			values = append(values, value.Name)
		}
		info.Flags = append(info.Flags, highlight.Flag{Long: arg.Long, Short: arg.Short, Help: arg.Help,
			TakesValue: arg.TakesValue, Values: values})
	}
	for _, sub := range command.Visible() {
		info.Subcommands = append(info.Subcommands, commandInfo(sub))
	}
	return info
}
