// Package agents is `azaleajs mcp install` and `mcp uninstall`: the MCP server registered with the coding agents on
// this machine.
//
//   - Claude Code and Codex have a command for it (`claude mcp add --scope user`, `codex mcp add`), so that is run.
//   - opencode, Cursor and Claude Desktop read a JSON file, which is edited as text (package jsonc): the entry goes in,
//     the rest stays byte for byte, comments included. A file that cannot be edited that way is left alone, with what
//     to add by hand.
//
// An agent is one that is found here (its program on PATH, or its folder in the home directory) unless `--agent` names
// it. What is registered is this binary's path and `mcp`, plus whatever follows `--`. `--dry-run` says what would be
// run and shows the lines that would change.
package agents

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"

	"azaleajs/internal/assets"
	"azaleajs/internal/cli/jsonc"
	"azaleajs/internal/cli/rustcompat"
	"azaleajs/internal/js/jsonv"
)

const serverName = "azaleajs"

var Names = []string{"claude", "codex", "opencode", "cursor", "claude-desktop"}

type agent int

const (
	claude agent = iota
	codex
	opencode
	cursor
	claudeDesktop
)

var allAgents = []agent{claude, codex, opencode, cursor, claudeDesktop}

var titles = []string{"Claude Code", "Codex", "opencode", "Cursor", "Claude Desktop"}

func (a agent) title() string {
	return titles[a]
}

func parseAgents(names []string) ([]agent, error) {
	chosen := make([]agent, 0, len(names))
	for _, name := range names {
		index := slices.Index(Names, name)
		if index < 0 {
			return nil, fmt.Errorf("unknown agent %q (one of %s)", name, strings.Join(Names, ", "))
		}
		chosen = append(chosen, agent(index))
	}
	return chosen, nil
}

var (
	isWindows = runtime.GOOS == "windows"
	isMacOS   = runtime.GOOS == "darwin"
)

type places struct {
	claudeJSON  string
	codexTOML   string
	opencodeDir string
	cursorDir   string
	desktopDir  string
	programs    map[string]string
}

func envPath(name string) (string, bool) {
	value := os.Getenv(name)
	return value, value != ""
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func splitPaths(list string) []string {
	if list == "" {
		return []string{""}
	}
	if isWindows {
		return filepath.SplitList(list)
	}
	return strings.Split(list, ":")
}

func onPath(program string) (string, bool) {
	list, ok := os.LookupEnv("PATH")
	if !ok {
		return "", false
	}
	extensions := []string{""}
	if isWindows {
		extensions = []string{".exe", ".cmd", ".bat"}
	}
	for _, folder := range splitPaths(list) {
		for _, extension := range extensions {
			if candidate := rustcompat.Join(folder, program+extension); isFile(candidate) {
				return candidate, true
			}
		}
	}
	return "", false
}

func homeDir() (string, bool) {
	if isWindows {
		return envPath("USERPROFILE")
	}
	if home, ok := os.LookupEnv("HOME"); ok {
		return home, true
	}
	account, err := user.Current()
	if err != nil || account.HomeDir == "" {
		return "", false
	}
	return account.HomeDir, true
}

func placesHere() (places, error) {
	home, ok := homeDir()
	if !ok {
		return places{}, errors.New("no home directory")
	}
	found := placesUnder(home)
	// Where the agents themselves look when these are set.
	if dir, ok := envPath("CLAUDE_CONFIG_DIR"); ok {
		found.claudeJSON = rustcompat.Join(dir, ".claude.json")
	}
	if dir, ok := envPath("CODEX_HOME"); ok {
		found.codexTOML = rustcompat.Join(dir, "config.toml")
	}
	config, hasConfig := envPath("XDG_CONFIG_HOME")
	if hasConfig {
		found.opencodeDir = rustcompat.Join(config, "opencode")
	}
	if isWindows {
		if roaming, ok := envPath("APPDATA"); ok {
			found.desktopDir = rustcompat.Join(roaming, "Claude")
		}
	} else if hasConfig && !isMacOS {
		found.desktopDir = rustcompat.Join(config, "Claude")
	}
	for _, program := range []string{"claude", "codex", "opencode"} {
		if path, ok := onPath(program); ok {
			found.programs[program] = path
		}
	}
	return found, nil
}

func placesUnder(home string) places {
	config := rustcompat.Join(home, ".config")
	desktop := rustcompat.Join(config, "Claude")
	switch {
	case isMacOS:
		desktop = rustcompat.Join(home, "Library", "Application Support", "Claude")
	case isWindows:
		desktop = rustcompat.Join(home, "AppData", "Roaming", "Claude")
	}
	return places{
		claudeJSON:  rustcompat.Join(home, ".claude.json"),
		codexTOML:   rustcompat.Join(home, ".codex", "config.toml"),
		opencodeDir: rustcompat.Join(config, "opencode"),
		cursorDir:   rustcompat.Join(home, ".cursor"),
		desktopDir:  desktop,
		programs:    map[string]string{},
	}
}

type step interface {
	isStep()
}

type runStep struct {
	program string
	args    []string
}

type writeStep struct {
	path    string
	existed bool
	before  string
	after   string
}

func (runStep) isStep()   {}
func (writeStep) isStep() {}

type plan interface {
	isPlan()
}

type absentPlan struct{ why string }

type unchangedPlan struct{ how string }

type stepsPlan struct{ steps []step }

type refusedPlan struct{ why string }

func (absentPlan) isPlan()    {}
func (unchangedPlan) isPlan() {}
func (stepsPlan) isPlan()     {}
func (refusedPlan) isPlan()   {}

var errNotUTF8 = errors.New("stream did not contain valid UTF-8")

// readToString is std::fs::read_to_string, its errors worded as Rust's.
func readToString(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", assets.IOError(err)
	}
	if !utf8.Valid(data) {
		return "", errNotUTF8
	}
	return string(data), nil
}

func strictJSON(text string, err error) jsonv.Value {
	if err != nil {
		return nil
	}
	value, err := jsonc.Strict(text)
	if err != nil {
		return nil
	}
	return value
}

func filePlan(path, section string, entry jsonv.Value, install bool) plan {
	before, err := readToString(path)
	existed := true
	if errors.Is(err, fs.ErrNotExist) {
		existed = false
	} else if err != nil {
		return refusedPlan{fmt.Sprintf("cannot read %s: %v", path, err)}
	}
	if !install {
		after, found, err := jsonc.Remove(before, section, serverName)
		switch {
		case err != nil:
			return refusedPlan{fmt.Sprintf("%s was left alone (%v); take \"%s\" out of its \"%s\" by hand", path, err, serverName, section)}
		case !found:
			return unchangedPlan{"not registered"}
		}
		return stepsPlan{[]step{writeStep{path: path, existed: existed, before: before, after: after}}}
	}
	if parsed, err := jsonc.Parse(before); err == nil && jsonc.Equal(jsonv.Path(parsed, section, serverName), entry) {
		return unchangedPlan{"already registered in " + path}
	}
	after, err := jsonc.Set(before, section, serverName, entry)
	if err != nil {
		return refusedPlan{fmt.Sprintf("%s was left alone (%v); add this to its \"%s\" by hand: \"%s\": %s", path, err, section, serverName, jsonv.Marshal(entry))}
	}
	return stepsPlan{[]step{writeStep{path: path, existed: existed, before: before, after: after}}}
}

func planFor(which agent, found places, command []string, named bool) plan {
	install := command != nil
	program, arguments := "", []string{}
	if len(command) > 0 {
		program, arguments = command[0], command[1:]
	}
	switch which {
	case claude, codex:
		name := Names[which]
		cli, ok := found.programs[name]
		if !ok {
			return absentPlan{name + " is not on PATH"}
		}
		var registered bool
		var remove []string
		if which == claude {
			settings := strictJSON(readToString(found.claudeJSON))
			entry := jsonv.Path(settings, "mcpServers", serverName)
			if install && jsonc.Equal(jsonv.Get(entry, "command"), program) && jsonc.Equal(jsonv.Get(entry, "args"), jsonv.From(arguments)) {
				return unchangedPlan{"already registered (user scope)"}
			}
			registered = entry != nil
			remove = []string{"mcp", "remove", "--scope", "user", serverName}
		} else {
			header := "[mcp_servers." + serverName + "]"
			if text, err := readToString(found.codexTOML); err == nil {
				for _, line := range rustcompat.Lines(text) {
					if strings.TrimSpace(line) == header {
						registered = true
						break
					}
				}
			}
			remove = []string{"mcp", "remove", serverName}
		}
		var steps []step
		if registered {
			steps = append(steps, runStep{program: cli, args: remove})
		}
		if install {
			args := []string{"mcp", "add", serverName, "--"}
			if which == claude {
				args = []string{"mcp", "add", "--scope", "user", serverName, "--"}
			}
			steps = append(steps, runStep{program: cli, args: append(args, command...)})
		}
		if len(steps) == 0 {
			return unchangedPlan{"not registered"}
		}
		return stepsPlan{steps}
	case opencode:
		dir := found.opencodeDir
		if _, onPath := found.programs["opencode"]; !named && !isDir(dir) && !onPath {
			return absentPlan{"opencode is not on PATH, and no " + dir}
		}
		path := rustcompat.Join(dir, "opencode.jsonc")
		if !isFile(path) {
			path = rustcompat.Join(dir, "opencode.json")
		}
		var entry jsonv.Value
		if install {
			entry = jsonv.Obj("type", "local", "command", jsonv.From(command), "enabled", true)
		}
		return filePlan(path, "mcp", entry, install)
	}
	dir, file := found.desktopDir, "claude_desktop_config.json"
	if which == cursor {
		dir, file = found.cursorDir, "mcp.json"
	}
	if !named && !isDir(dir) {
		return absentPlan{"no " + dir}
	}
	var entry jsonv.Value
	if install {
		entry = jsonv.Obj("command", program, "args", jsonv.From(arguments))
	}
	return filePlan(rustcompat.Join(dir, file), "mcpServers", entry, install)
}

func isAlphanumeric(char rune) bool {
	return unicode.IsLetter(char) || unicode.IsNumber(char) || unicode.Is(unicode.Other_Alphabetic, char)
}

func quoted(word string) string {
	plain := word != ""
	for _, char := range word {
		if !isAlphanumeric(char) && !strings.ContainsRune("-_./:=@,+\\", char) {
			plain = false
			break
		}
	}
	if plain {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

func isSeparator(char byte) bool {
	return char == '/' || (isWindows && char == '\\')
}

// fileStem is Rust's Path::file_stem, or the whole path when it has no file name.
func fileStem(path string) string {
	name := ""
	for _, part := range strings.FieldsFunc(path, func(char rune) bool { return char < utf8.RuneSelf && isSeparator(byte(char)) }) {
		if part != "." {
			name = part
		}
	}
	if isWindows && len(name) == 2 && name[1] == ':' && name == strings.TrimRight(path, `\/`) {
		name = ""
	}
	if name == "" || name == ".." {
		return path
	}
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 {
		return name
	}
	return name[:dot]
}

func shown(program string, args []string) string {
	words := []string{rustcompat.Lossy([]byte(fileStem(program)))}
	for _, arg := range args {
		words = append(words, quoted(arg))
	}
	return strings.Join(words, " ")
}

func diff(before, after string) []string {
	oldLines, newLines := rustcompat.Lines(before), rustcompat.Lines(after)
	head := 0
	for head < len(oldLines) && head < len(newLines) && oldLines[head] == newLines[head] {
		head++
	}
	tail := 0
	for tail < len(oldLines)-head && tail < len(newLines)-head && oldLines[len(oldLines)-1-tail] == newLines[len(newLines)-1-tail] {
		tail++
	}
	var out []string
	for _, line := range oldLines[max(head-2, 0):head] {
		out = append(out, "  "+line)
	}
	for _, line := range oldLines[head : len(oldLines)-tail] {
		out = append(out, "- "+line)
	}
	for _, line := range newLines[head : len(newLines)-tail] {
		out = append(out, "+ "+line)
	}
	for _, line := range newLines[len(newLines)-tail:][:min(tail, 2)] {
		out = append(out, "  "+line)
	}
	return out
}

func parentOf(path string) (string, bool) {
	trimmed := path
	for len(trimmed) > 1 && isSeparator(trimmed[len(trimmed)-1]) {
		trimmed = trimmed[:len(trimmed)-1]
	}
	parent := filepath.Dir(trimmed)
	if parent == trimmed {
		return "", false
	}
	return parent, true
}

// createDirAll is std::fs::create_dir_all, so that its errors are the ones Rust gave.
func createDirAll(path string) error {
	if path == "" {
		return nil
	}
	err := os.Mkdir(path, 0o777)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrNotExist):
	case isDir(path):
		return nil
	default:
		return err
	}
	parent, ok := parentOf(path)
	if !ok {
		return errors.New("failed to create whole tree")
	}
	if err := createDirAll(parent); err != nil {
		return err
	}
	if err := os.Mkdir(path, 0o777); err != nil && !isDir(path) {
		return err
	}
	return nil
}

func canonical(path string) string {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path
	}
	if absolute, err := filepath.Abs(resolved); err == nil {
		return absolute
	}
	return resolved
}

func write(path, text string) error {
	if folder, ok := parentOf(path); ok {
		if err := createDirAll(folder); err != nil {
			return assets.IOError(err)
		}
	}
	target := canonical(path)
	staged := target + ".azaleajs-tmp"
	if err := os.WriteFile(staged, []byte(text), 0o666); err != nil {
		return assets.IOError(err)
	}
	if info, err := os.Stat(target); err == nil {
		_ = os.Chmod(staged, info.Mode())
	}
	if err := os.Rename(staged, target); err != nil {
		_ = os.Remove(staged)
		return assets.IOError(err)
	}
	return nil
}

func carryOut(current step) (string, error) {
	switch typed := current.(type) {
	case runStep:
		var stdout, stderr bytes.Buffer
		command := exec.Command(typed.program, typed.args...)
		command.Stdout = &stdout
		command.Stderr = &stderr
		if err := command.Run(); err != nil {
			var exit *exec.ExitError
			if errors.Is(err, exec.ErrNotFound) {
				return "", assets.IOError(syscall.ENOENT)
			}
			if !errors.As(err, &exit) {
				return "", assets.IOError(err)
			}
			said := rustcompat.Lossy(stderr.Bytes())
			if strings.TrimSpace(said) == "" {
				said = rustcompat.Lossy(stdout.Bytes())
			}
			return "", fmt.Errorf("%s failed: %s", shown(typed.program, typed.args), strings.TrimSpace(said))
		}
		return "ran " + shown(typed.program, typed.args), nil
	case writeStep:
		if err := write(typed.path, typed.after); err != nil {
			return "", err
		}
		if typed.existed {
			return "changed " + typed.path, nil
		}
		return "wrote " + typed.path, nil
	}
	panic(fmt.Sprintf("agents: unknown step %T", current))
}

func apply(chosen []agent, found places, command []string, named, dryRun bool) ([]string, bool) {
	var out []string
	ok := true
	present := 0
	for _, which := range chosen {
		title := which.title()
		switch typed := planFor(which, found, command, named).(type) {
		case absentPlan:
			out = append(out, fmt.Sprintf("%s: not here (%s)", title, typed.why))
		case unchangedPlan:
			present++
			out = append(out, title+": "+typed.how)
		case refusedPlan:
			present++
			ok = false
			out = append(out, title+": "+typed.why)
		case stepsPlan:
			present++
			for _, current := range typed.steps {
				if !dryRun {
					done, err := carryOut(current)
					if err != nil {
						ok = false
						out = append(out, title+": "+err.Error())
						break
					}
					out = append(out, title+": "+done)
					continue
				}
				switch shownStep := current.(type) {
				case runStep:
					out = append(out, title+": would run "+shown(shownStep.program, shownStep.args))
				case writeStep:
					verb := "write"
					if shownStep.existed {
						verb = "change"
					}
					out = append(out, fmt.Sprintf("%s: would %s %s", title, verb, shownStep.path))
					for _, line := range diff(shownStep.before, shownStep.after) {
						out = append(out, "    "+line)
					}
				}
			}
		}
	}
	switch {
	case present == 0:
		out = append(out, "no agent found; name one with --agent claude,codex,opencode,cursor,claude-desktop")
	case dryRun:
		out = append(out, "--dry-run: nothing was changed")
	case ok && command != nil:
		out = append(out, "the agents start it with their next session; it does nothing until a tool is called")
	}
	return out, ok
}

func run(names []string, command []string, dryRun bool, out io.Writer) (int, error) {
	chosen, err := parseAgents(names)
	if err != nil {
		return 0, err
	}
	found, err := placesHere()
	if err != nil {
		return 0, err
	}
	named := len(chosen) > 0
	if !named {
		chosen = allAgents
	}
	printed, ok := apply(chosen, found, command, named, dryRun)
	for _, line := range printed {
		if _, err := fmt.Fprintln(out, line); err != nil {
			return 0, err
		}
	}
	if ok {
		return 0, nil
	}
	return 1, nil
}

func Install(agents []string, mcpArgs []string, dryRun bool, out io.Writer) (int, error) {
	exe, err := os.Executable()
	if err != nil {
		return 0, fmt.Errorf("finding this binary: %w", assets.IOError(err))
	}
	words := append([]string{rustcompat.Lossy([]byte(exe)), "mcp"}, mcpArgs...)
	return run(agents, words, dryRun, out)
}

func Uninstall(agents []string, dryRun bool, out io.Writer) (int, error) {
	return run(agents, nil, dryRun, out)
}
