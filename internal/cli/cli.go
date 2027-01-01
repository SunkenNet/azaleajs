// Package cli is the azaleajs command line: the commands and their flags (spec.go, the clap derive of the Rust
// build's options.rs), what each command does, and the shell when there is none.
package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"golang.org/x/term"

	"azaleajs/internal/assets"
	"azaleajs/internal/cli/agents"
	"azaleajs/internal/cli/clap"
	"azaleajs/internal/cli/common"
	"azaleajs/internal/cli/highlight"
	"azaleajs/internal/cli/shell"
	"azaleajs/internal/cli/update"
	"azaleajs/internal/js"
	"azaleajs/internal/mcp"
)

func isTerminal(file *os.File) bool {
	return term.IsTerminal(int(file.Fd()))
}

func colored(file *os.File) bool {
	if os.Getenv("CLICOLOR_FORCE") != "" && os.Getenv("CLICOLOR_FORCE") != "0" {
		return true
	}
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	return isTerminal(file) && os.Getenv("TERM") != "dumb"
}

func printClapError(err *clap.Error) int {
	out := os.Stderr
	if err.Stdout() {
		out = os.Stdout
	}
	fmt.Fprint(out, err.Text(colored(out)))
	return err.ExitCode()
}

func printLine(line string) (*clap.Matches, *clap.Error) {
	matches, err := clap.Parse(Spec(), highlight.Args(line))
	if err != nil {
		return nil, err
	}
	if matches.Given("print") {
		return nil, nil
	}
	return matches.Sub, nil
}

func Main(args []string) int {
	matches, clapErr := clap.Parse(Spec(), args)
	if clapErr != nil {
		return printClapError(clapErr)
	}
	command := matches.Sub
	if line, ok := matches.Value("print"); ok && matches.Given("print") {
		command, clapErr = printLine(line)
		if clapErr != nil {
			return printClapError(clapErr)
		}
		if command == nil {
			fmt.Fprintln(os.Stderr, `azaleajs: -p takes a command line, as in -p "run smoke --duration 30s"`)
			return 2
		}
	}
	if command == nil && !(isTerminal(os.Stdin) && isTerminal(os.Stdout)) {
		fmt.Fprintln(os.Stderr, Spec().Help(false, false))
		return 2
	}
	common.RaiseFileLimit()
	interactive := true
	if command != nil {
		switch command.Command.Name {
		case "mcp":
			interactive = command.Sub != nil
		case "mcp-bridge", "drive", "update":
			interactive = false
		}
	}
	notice := update.Start(interactive)
	var code int
	var err error
	if command == nil {
		code, err = runShell()
	} else {
		code, err = dispatch(command)
	}
	notice.Finish()
	return finish(code, err)
}

func finish(code int, err error) int {
	if err != nil {
		fmt.Fprintf(os.Stderr, "azaleajs: %s\n", err)
		return common.ExitCodeOf(err)
	}
	return min(max(code, 0), 255)
}

func runShell() (int, error) {
	exe, err := os.Executable()
	if err != nil {
		return 1, assets.IOError(err)
	}
	history := ""
	if dir, ok := update.CacheDir(); ok {
		history = filepath.Join(dir, "history")
	}
	return shell.Run(exe, update.Version, commandInfos(Spec()), history)
}

func dispatch(command *clap.Matches) (int, error) {
	switch command.Command.Name {
	case "run":
		return runCommand(runArgs(command))
	case "list":
		return listCommand(common.ListArgs{Scripts: command.Values("scripts"), JSON: command.Given("json")})
	case "mcp":
		if sub := command.Sub; sub != nil {
			if sub.Command.Name == "install" {
				return agents.Install(sub.Values("agent"), sub.Values("mcp_args"), sub.Given("dry_run"), os.Stdout)
			}
			return agents.Uninstall(sub.Values("agent"), sub.Given("dry_run"), os.Stdout)
		}
		return mcp.Command(mcpArgs(command))
	case "mcp-bridge":
		host, _ := command.Value("host")
		port, _ := command.Value("port")
		return mcp.BridgeCommand(common.McpBridgeArgs{Host: host, Port: uint16(mustUint(port))})
	case "drive":
		name, _ := command.Value("name")
		listen, _ := command.Value("listen")
		return driveCommand(common.DriveArgs{Connect: connectArgs(command), Name: name, Listen: uint16(mustUint(listen)),
			ResourcePacks: optional(command, "resource_packs")})
	case "types":
		return typesCommand(optional(command, "output"), os.Stdout, os.Stderr)
	case "assets":
		fetch := command.Sub
		return assetsCommand(optional(fetch, "version"), optional(fetch, "dest"))
	case "update":
		return update.UpdateCommand(command.Given("check"), optional(command, "version"), command.Given("force"), os.Stdout)
	}
	return 0, fmt.Errorf("unknown command %s", command.Command.Name)
}

func optional(m *clap.Matches, id string) *string {
	if value, ok := m.Value(id); ok {
		return &value
	}
	return nil
}

func mustUint(text string) uint64 {
	value, _ := strconv.ParseUint(text, 10, 64)
	return value
}

func optionalUint(m *clap.Matches, id string) *uint64 {
	text, ok := m.Value(id)
	if !ok {
		return nil
	}
	value, err := parseRustUint(text, 64)
	if err != nil {
		return nil
	}
	return &value
}

func optionalAs[T uint16 | uint32](m *clap.Matches, id string) *T {
	value := optionalUint(m, id)
	if value == nil {
		return nil
	}
	converted := T(*value)
	return &converted
}

func optionalInt(m *clap.Matches, id string) *int {
	value := optionalUint(m, id)
	if value == nil {
		return nil
	}
	n := int(min(*value, uint64(1<<62)))
	return &n
}

func optionalDuration(m *clap.Matches, id string) *time.Duration {
	text, ok := m.Value(id)
	if !ok {
		return nil
	}
	value, _ := common.ParseDuration(text)
	return &value
}

func connectArgs(m *clap.Matches) common.ConnectArgs {
	connect := common.DefaultConnectArgs()
	if edition, _ := m.Value("edition"); edition == "bedrock" {
		connect.Edition = common.EditionBedrock
	}
	connect.Server = optional(m, "server")
	connect.BedrockAssets = optional(m, "bedrock_assets")
	if auth, _ := m.Value("auth"); auth == "microsoft" {
		connect.Auth = common.AuthMicrosoft
	}
	connect.Email = optional(m, "email")
	viewDistance, _ := m.Value("view_distance")
	connect.ViewDistance = uint8(mustUint(viewDistance))
	return connect
}

func runArgs(m *clap.Matches) common.RunArgs {
	args := common.DefaultRunArgs()
	args.Spec = optional(m, "spec")
	args.Connect = connectArgs(m)
	args.Mix = optional(m, "mix")
	args.Count = optionalInt(m, "count")
	if threads := optionalInt(m, "threads"); threads != nil {
		args.Threads = *threads
	}
	args.Duration = optionalDuration(m, "duration")
	if text, ok := m.Value("ramp"); ok {
		if ramp, err := common.ParseRamp(text); err == nil {
			args.Ramp = &ramp
		}
	}
	args.Hold = optionalDuration(m, "hold")
	args.Sprint = m.Given("sprint")
	args.CurveEvery = *optionalDuration(m, "curve_every")
	if text, ok := m.Value("join_rate"); ok {
		rate, _ := strconv.ParseFloat(text, 64)
		args.JoinRate = &rate
	}
	args.MaxLogins = optionalInt(m, "max_logins")
	args.Name = optional(m, "name")
	args.Seed = optionalUint(m, "seed")
	args.Session = optionalDuration(m, "session")
	args.Rejoin = optionalDuration(m, "rejoin")
	args.Options = m.Values("options")
	args.Scripts = m.Values("scripts")
	args.Watch = m.Given("watch")
	args.Report = optional(m, "report")
	args.JSON = m.Given("json")
	args.Quiet = m.Given("quiet")
	args.ProgressEvery = *optionalDuration(m, "progress_every")
	args.PingEvery = *optionalDuration(m, "ping_every")
	args.Rcvbuf = optionalAs[uint32](m, "rcvbuf")
	args.PrometheusPort = optionalAs[uint16](m, "prometheus_port")
	args.McpPort = optionalAs[uint16](m, "mcp_port")
	args.Render = m.Given("render")
	args.Screenshot = optional(m, "screenshot")
	args.ExitAfterFrames = optionalAs[uint32](m, "exit_after_frames")
	args.Assets = optional(m, "assets")
	return args
}

func mcpArgs(m *clap.Matches) common.McpArgs {
	scripts, _ := m.Value("scripts")
	threads := 4
	if value := optionalInt(m, "threads"); value != nil {
		threads = *value
	}
	return common.McpArgs{Connect: connectArgs(m), Scripts: scripts, Threads: threads, NoWatch: m.Given("no_watch"),
		ResourcePacks: optional(m, "resource_packs")}
}

func assetsCommand(version, dest *string) (int, error) {
	root := assets.DefaultAssetsRoot()
	if dest != nil {
		root = *dest
	}
	mcVersion := assets.MCVersion
	if version != nil {
		mcVersion = *version
	}
	path, err := assets.Fetch(mcVersion, root)
	if err != nil {
		return 1, err
	}
	fmt.Println(path)
	return 0, nil
}

func typesCommand(output *string, stdout, stderr io.Writer) (int, error) {
	_, text, ok := js.BundledSource("types/azaleajs.d.ts")
	if !ok {
		return 1, errors.New("the bundled types are missing")
	}
	if output == nil {
		fmt.Fprint(stdout, text)
		return 0, nil
	}
	if err := os.WriteFile(*output, []byte(text), 0o644); err != nil {
		return 1, assets.IOError(err)
	}
	fmt.Fprintf(stderr, "wrote %s\n", *output)
	return 0, nil
}
