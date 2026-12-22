package cli

import (
	"testing"

	"azaleajs/internal/cli/clap"
)

func TestClapTextsAsTheRustBuildPrintedThem(t *testing.T) {
	for _, c := range []struct {
		args []string
		code int
		text string
	}{
		{[]string{"--version"}, 0, "azaleajs 0.1.14\n"},
		{[]string{"mcp", "install", "-h"}, 0, "Register `azaleajs mcp` with the coding agents installed here: Claude Code, Codex, opencode, Cursor, Claude Desktop\n\n" +
			"Usage: azaleajs mcp install [OPTIONS] [-- <MCP_ARGS>...]\n\n" +
			"Arguments:\n  [MCP_ARGS]...  Arguments the agents start `azaleajs mcp` with, after `--`: -- --server play.example.net --scripts ./bots\n\n" +
			"Options:\n" +
			"      --agent <AGENT,...>  Only these agents, installed or not [default: every one found here] [possible values: claude, codex, opencode, cursor, claude-desktop]\n" +
			"      --dry-run            Say what would be run and written, and change nothing\n" +
			"  -h, --help               Print help (see more with '--help')\n"},
		{[]string{"mcp", "uninstall", "--help"}, 0, "Take `azaleajs mcp` out of the agents it was registered with\n\n" +
			"Usage: azaleajs mcp uninstall [OPTIONS]\n\n" +
			"Options:\n" +
			"      --agent <AGENT,...>\n          Only these agents [default: every one found here]\n\n" +
			"          Possible values:\n          - claude:         Claude Code\n          - codex\n          - opencode\n          - cursor\n          - claude-desktop: Claude Desktop\n\n" +
			"      --dry-run\n          Say what would be run and written, and change nothing\n\n" +
			"  -h, --help\n          Print help (see a summary with '-h')\n"},
		{[]string{"run", "idle", "--frobnicate"}, 2, "error: unexpected argument '--frobnicate' found\n\n" +
			"  tip: a similar argument exists: '--join-rate'\n\n" +
			"Usage: azaleajs run --join-rate <PER_SECOND> <SPEC>\n\nFor more information, try '--help'.\n"},
		{[]string{"mcp-bridge", "--host", "x"}, 2, "error: the following required arguments were not provided:\n  --port <PORT>\n\n" +
			"Usage: azaleajs mcp-bridge --port <PORT> --host <HOST>\n\nFor more information, try '--help'.\n"},
		{[]string{"mcp", "install", "--agent", "claude,nosuch"}, 2, "error: invalid value 'nosuch' for '--agent <AGENT,...>'\n" +
			"  [possible values: claude, codex, opencode, cursor, claude-desktop]\n\nFor more information, try '--help'.\n"},
		{[]string{"run", "idle", "--sprint=yes"}, 2, "error: unexpected value 'yes' for '--sprint' found; no more were expected\n\n" +
			"Usage: azaleajs run --sprint [SPEC]\n\nFor more information, try '--help'.\n"},
		{[]string{"run", "idle", "--threads", "-1"}, 2, "error: unexpected argument '-1' found\n\n" +
			"  tip: to pass '-1' as a value, use '-- -1'\n\nUsage: azaleajs run [OPTIONS] [SPEC]\n\nFor more information, try '--help'.\n"},
		{[]string{"run", "idle", "--view-distance", "300"}, 2, "error: invalid value '300' for '--view-distance <VIEW_DISTANCE>': 300 is not in 0..=255\n\n" +
			"For more information, try '--help'.\n"},
		{[]string{"-p", "list", "list"}, 2, "error: the subcommand 'list' cannot be used with '--print <LINE>'\n\n" +
			"Usage: azaleajs [OPTIONS]\n       azaleajs <COMMAND>\n\nFor more information, try '--help'.\n"},
		{[]string{"assets"}, 2, "Client assets for the renderer\n\nUsage: azaleajs assets <COMMAND>\n\nCommands:\n" +
			"  fetch  Download the client jar (sha1-checked) and extract its assets\n" +
			"  help   Print this message or the help of the given subcommand(s)\n\nOptions:\n  -h, --help  Print help\n"},
	} {
		_, err := clap.Parse(Spec(), c.args)
		if err == nil {
			t.Errorf("%v parsed", c.args)
			continue
		}
		if got := err.Text(false); got != c.text || err.ExitCode() != c.code {
			t.Errorf("%v: exit %d\n%s\nwant exit %d\n%s", c.args, err.ExitCode(), got, c.code, c.text)
		}
	}
}

func TestAParsedRunCommandLine(t *testing.T) {
	args := parseRun(t, "--mix", "idle:1", "-n3", "-oa=b", "-o", "c=1", "--scripts", "x", "--scripts", "y",
		"--rcvbuf", "4096", "--prometheus-port", "9400", "--json", "--seed", "+5", "--join-rate", "2.5")
	if *args.Mix != "idle:1" || *args.Count != 3 || len(args.Options) != 2 || args.Options[0] != "a=b" ||
		len(args.Scripts) != 2 || *args.Rcvbuf != 4096 || *args.PrometheusPort != 9400 || !args.JSON || *args.Seed != 5 ||
		*args.JoinRate != 2.5 || args.Spec != nil {
		t.Fatalf("%+v", args)
	}
}

func TestTheRustEcsFlagStillParses(t *testing.T) {
	parseRun(t, "smoke", "--ecs", "single")
	if _, err := clap.Parse(Spec(), []string{"run", "smoke", "--ecs", "some"}); err == nil {
		t.Error("--ecs some parsed")
	}
}
