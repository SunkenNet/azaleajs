package common

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"azaleajs/internal/assets"
	"azaleajs/internal/bedrock/backend"
	"azaleajs/internal/cli/jsonc"
	"azaleajs/internal/engine"
	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/render"
)

type Usage struct {
	Message string
}

func (u *Usage) Error() string { return u.Message }

func UsageError(format string, args ...any) error {
	return &Usage{Message: fmt.Sprintf(format, args...)}
}

func ExitCodeOf(err error) int {
	var usage *Usage
	if errors.As(err, &usage) {
		return 2
	}
	return 1
}

const DefaultServer = "localhost:25565"

func Connection(connect ConnectArgs) (js.Connection, error) {
	var auth js.Auth = js.AuthOffline{}
	if connect.Auth == AuthMicrosoft {
		if connect.Email == nil {
			return js.Connection{}, UsageError("--auth microsoft needs --email")
		}
		auth = js.AuthMicrosoft{Email: *connect.Email}
	}
	server := ""
	if connect.Server != nil {
		server = strings.TrimSpace(*connect.Server)
	}
	bedrock := connect.Edition == EditionBedrock
	var address string
	if bedrock {
		if connect.Auth != AuthOffline {
			return js.Connection{}, UsageError("Bedrock requires --auth offline")
		}
		target := server
		if target == "" {
			target = backend.DefaultServer
		}
		resolved, err := backend.Address(target)
		if err != nil {
			return js.Connection{}, &Usage{Message: err.Error()}
		}
		address = resolved.String()
	} else {
		address = server
		if address == "" {
			address = DefaultServer
		}
	}
	assets := ""
	if bedrock && connect.BedrockAssets != nil {
		assets = *connect.BedrockAssets
		if err := backend.CheckAssets(assets); err != nil {
			return js.Connection{}, UsageError("%v", err)
		}
	}
	return js.Connection{Bedrock: bedrock, Address: address, DefaultAddress: server == "", Auth: auth,
		ViewDistance: connect.ViewDistance, BedrockAssets: assets}, nil
}

const (
	CountMax   = 20000
	ThreadsMax = 64
	NameMax    = 16 - 5
)

func CheckUsage(args *RunArgs) error {
	if args.Spec == nil && args.Mix == nil {
		return UsageError("nothing to run: give a scenario, an archetype crowd (wanderer:3,miner:2), a file, or --mix (azaleajs list shows what there is)")
	}
	if args.Spec != nil && args.Mix != nil {
		return UsageError("give a spec or --mix, not both")
	}
	if args.Count != nil && (*args.Count == 0 || *args.Count > CountMax) {
		return UsageError("--count is 1 to %d", CountMax)
	}
	if args.Threads == 0 || args.Threads > ThreadsMax {
		return UsageError("--threads is 1 to %d", ThreadsMax)
	}
	if args.JoinRate != nil {
		rate := *args.JoinRate
		if rate != rate || rate > 1.7976931348623157e308 || rate <= 0 {
			return UsageError("--join-rate is a positive number of logins a second")
		}
	}
	if args.MaxLogins != nil && *args.MaxLogins == 0 {
		return UsageError("--max-logins is at least 1")
	}
	if args.Name != nil && !validName(*args.Name) {
		return UsageError("--name is at most %d letters, digits or _ (a player name is at most 16 characters)", NameMax)
	}
	if args.Session != nil && args.Rejoin == nil {
		return UsageError("--session needs --rejoin (how long a bot stays away)")
	}
	if args.Mix != nil && !MixIsValid(*args.Mix) {
		return UsageError("--mix is ARCHETYPE[:WEIGHT],... with weights of 0 or more, at least one above 0")
	}
	if args.Watch && len(args.Scripts) == 0 {
		return UsageError("--watch needs a --scripts folder")
	}
	for _, option := range args.Options {
		if !strings.Contains(option, "=") {
			return UsageError("-o %s: give key=value", option)
		}
	}
	return nil
}

func validName(name string) bool {
	if len(name) > NameMax {
		return false
	}
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_') {
			return false
		}
	}
	return true
}

func MixIsValid(mix string) bool {
	any := false
	for _, item := range strings.Split(mix, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		weight := uint64(1)
		if _, text, found := strings.Cut(item, ":"); found {
			parsed, ok := ParseUint(strings.TrimSpace(text), 32)
			if !ok {
				return false
			}
			weight = parsed
		}
		any = any || weight > 0
	}
	return any
}

func ParseUint(text string, bits int) (uint64, bool) {
	value, err := strconv.ParseUint(strings.TrimPrefix(text, "+"), 10, bits)
	return value, err == nil
}

func FileLimitWarning(count int) (string, bool) {
	limit, ok := FileLimit()
	if !ok || limit >= uint64(count)+64 {
		return "", false
	}
	return fmt.Sprintf("warning: the open-file limit (%d) is under %d bots; raise it with ulimit -n", limit, count), true
}

const JoinTimeoutMillis = 30000

func Settings(args *RunArgs, hud bool) *jsonv.Object {
	options := jsonv.NewObject()
	var session jsonv.Value
	if args != nil {
		if args.Seed != nil {
			options.Set("seed", jsonv.Uint(*args.Seed))
		}
		for _, pair := range args.Options {
			key, value, found := strings.Cut(pair, "=")
			if !found {
				continue
			}
			parsed, err := jsonc.Strict(value)
			if err != nil {
				parsed = value
			}
			options.Set(strings.TrimSpace(key), parsed)
		}
		if args.Session != nil || args.Rejoin != nil {
			seconds := func(d *time.Duration) jsonv.Value {
				if d == nil {
					return jsonv.Float(0)
				}
				return jsonv.Float(d.Seconds())
			}
			session = jsonv.Obj("seconds", seconds(args.Session), "rejoinSeconds", seconds(args.Rejoin))
		}
	}
	return jsonv.Obj("options", options, "session", session, "hud", hud,
		"joinTimeoutMillis", jsonv.Uint(JoinTimeoutMillis))
}

type RenderRequest struct {
	Assets          *string
	Screenshot      *string
	ExitAfterFrames *uint32
}

type Started struct {
	Host    *js.Host
	Engines []*engine.Engine
	Render  *render.Handle
	HUD     *render.HudBoard
}

func (s *Started) Close() {
	s.Host.Stop()
	for _, e := range s.Engines {
		e.Close()
	}
}

// One engine per runtime thread, all adding to the same stats: one engine's tick loop alone falls behind on a big run.
func Start(threads int, scriptDirs []string, cwd string, request *RenderRequest) (*Started, error) {
	threads = max(threads, 1)
	if request != nil {
		return startRendered(threads, scriptDirs, cwd, request)
	}
	first := engine.Start()
	engines := []*engine.Engine{first}
	for range threads - 1 {
		engines = append(engines, engine.StartSharing(first.EngineStats()))
	}
	host, err := startHost(engines, threads, scriptDirs, cwd)
	if err != nil {
		return nil, err
	}
	return &Started{Host: host, Engines: engines}, nil
}

// startHost starts the scripts' host on the engines, and closes them when it cannot.
func startHost(engines []*engine.Engine, threads int, scriptDirs []string, cwd string) (*js.Host, error) {
	hostEngines := make([]js.Engine, len(engines))
	for index, e := range engines {
		hostEngines[index] = e
	}
	host, err := js.StartHostWith(hostEngines, js.HostConfig{Threads: threads, ScriptDirs: scriptDirs, Cwd: cwd,
		Scenario: "run", Game: engine.HostGameData{}, Bedrock: backend.Bedrock{}, Diag: engine.NewDiag()})
	if err != nil {
		for _, e := range engines {
			e.Close()
		}
	}
	return host, err
}

func ReportPath(report *string, name string) string {
	if report != nil {
		return *report
	}
	stamp := js.IsoTime(time.Now().UnixMilli())
	if len(stamp) > 19 {
		stamp = stamp[:19]
	}
	stamp = strings.ReplaceAll(stamp, ":", "-")
	safe := []rune(name)
	for index, c := range safe {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			safe[index] = '-'
		}
	}
	return filepath.Join(".azaleajs", "reports", string(safe)+"-"+stamp+".json")
}

func ScriptFolders(folders []string) ([]string, error) {
	out := make([]string, 0, len(folders))
	for _, dir := range folders {
		path, err := Canonicalize(dir)
		if err != nil {
			return nil, fmt.Errorf("no scripts folder %s: %w", dir, err)
		}
		out = append(out, path)
	}
	return out, nil
}

func Canonicalize(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", assets.IOError(err)
	}
	if _, err := os.Stat(absolute); err != nil {
		return "", assets.IOError(err)
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", assets.IOError(err)
	}
	return resolved, nil
}

func RunSpecOf(args *RunArgs) js.RunSpec {
	spec := js.DefaultRunSpec()
	spec.Spec = args.Spec
	spec.Mix = args.Mix
	spec.Count = args.Count
	if spec.Count == nil && args.Mix != nil {
		one := 1
		spec.Count = &one
	}
	spec.Duration = args.Duration
	spec.Ramp = args.Ramp
	spec.Hold = args.Hold
	spec.CurveEvery = args.CurveEvery
	spec.JoinRate = args.JoinRate
	spec.NamePrefix = args.Name
	spec.Progress = !args.Quiet
	spec.ProgressEvery = args.ProgressEvery
	spec.MaxLogins = args.MaxLogins
	if args.Sprint {
		on := true
		spec.Sprint = &on
	}
	return spec
}

func WriteReport(path string, report jsonv.Value) error {
	if parent := filepath.Dir(path); parent != "." && parent != "" {
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return fmt.Errorf("cannot write the report to %s: %w", path, assets.IOError(err))
		}
	}
	if err := os.WriteFile(path, []byte(jsonv.MarshalPretty(report)+"\n"), 0o644); err != nil {
		return fmt.Errorf("cannot write the report to %s: %w", path, assets.IOError(err))
	}
	return nil
}

func CurvePath(report string) string {
	base := filepath.Base(report)
	if extension := filepath.Ext(base); extension != "" && extension != base {
		return report[:len(report)-len(extension)] + ".csv"
	}
	return report + ".csv"
}

func WriteCurve(report string, curve []js.Sample) (string, bool, error) {
	if len(curve) == 0 {
		return "", false, nil
	}
	if info, err := os.Stat(report); err == nil && !info.Mode().IsRegular() {
		return "", false, nil
	}
	path := CurvePath(report)
	if err := os.WriteFile(path, []byte(js.CurveCSV(curve)), 0o644); err != nil {
		return "", false, fmt.Errorf("cannot write the curve to %s: %w", path, assets.IOError(err))
	}
	return path, true, nil
}

func CatalogText(catalog jsonv.Value) string {
	var out strings.Builder
	out.WriteString("archetypes:\n")
	text := func(value jsonv.Value) string {
		s, _ := jsonv.AsString(value)
		return s
	}
	archetypes, _ := jsonv.AsArray(jsonv.Get(catalog, "archetypes"))
	for _, archetype := range archetypes {
		fmt.Fprintf(&out, "  %s %s\n", pad(text(jsonv.Get(archetype, "id")), 14), text(jsonv.Get(archetype, "description")))
	}
	out.WriteString("\nscenarios:\n")
	scenarios, _ := jsonv.AsArray(jsonv.Get(catalog, "scenarios"))
	if len(scenarios) == 0 {
		out.WriteString("  none\n")
	}
	for _, scenario := range scenarios {
		described := ""
		if description := text(jsonv.Get(scenario, "description")); description != "" {
			described = ": " + description
		}
		fmt.Fprintf(&out, "  %s %s bot(s)%s\n", pad(text(jsonv.Get(scenario, "name")), 14),
			jsonv.Marshal(jsonv.Get(scenario, "bots")), described)
	}
	return out.String()
}

func pad(text string, width int) string {
	if n := len([]rune(text)); n < width {
		return text + strings.Repeat(" ", width-n)
	}
	return text
}

// With --render there is one engine, the one the window draws.
func startRendered(threads int, scriptDirs []string, cwd string, request *RenderRequest) (*Started, error) {
	if !render.Available {
		return nil, errors.New("this build has no renderer: rebuild with `--features azaleajs-cli/render`")
	}
	var assetsDir string
	if request.Assets != nil {
		assetsDir = *request.Assets
	} else {
		fetched, err := assets.Fetch(assets.MCVersion, assets.DefaultAssetsRoot())
		if err != nil {
			return nil, err
		}
		assetsDir = fetched
	}
	options := render.Options{AssetsDir: assetsDir, Width: 1280, Height: 720}
	if request.Screenshot != nil {
		options.Screenshot = *request.Screenshot
	}
	if request.ExitAfterFrames != nil {
		options.ExitAfterFrames = *request.ExitAfterFrames
	}
	e := engine.Start()
	board := render.NewHudBoard()
	handle := render.NewHandle(options, board, e)
	host, err := startHost([]*engine.Engine{e}, threads, scriptDirs, cwd)
	if err != nil {
		return nil, err
	}
	return &Started{Host: host, Engines: []*engine.Engine{e}, Render: handle, HUD: board}, nil
}
