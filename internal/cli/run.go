package cli

import (
	"fmt"
	"os"
	"time"

	"azaleajs/internal/assets"
	"azaleajs/internal/cli/common"
	"azaleajs/internal/cli/prometheus"
	"azaleajs/internal/cli/watch"
	"azaleajs/internal/engine"
	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/mcp"
	"azaleajs/internal/render"
)

// On stderr, so stdout has only the summary or the JSON.
func printRunLine(line string) {
	fmt.Fprintln(os.Stderr, line)
}

func runCommand(args common.RunArgs) (int, error) {
	if err := common.CheckUsage(&args); err != nil {
		return 1, err
	}
	connection, err := common.Connection(args.Connect)
	if err != nil {
		return 1, err
	}
	if args.Count != nil {
		if warning, ok := common.FileLimitWarning(*args.Count); ok {
			fmt.Fprintln(os.Stderr, warning)
		}
	}
	scriptDirs, err := common.ScriptFolders(args.Scripts)
	if err != nil {
		return 1, err
	}
	if connection.Bedrock && args.ExitAfterFrames != nil {
		return 1, common.UsageError("--exit-after-frames is Java-only")
	}
	var request *common.RenderRequest
	if args.Render && !connection.Bedrock {
		request = &common.RenderRequest{Assets: args.Assets, Screenshot: args.Screenshot,
			ExitAfterFrames: args.ExitAfterFrames}
	}
	engine.SetPingEverySeconds(args.PingEvery.Seconds())
	if args.Rcvbuf != nil {
		engine.SetReceiveBuffer(*args.Rcvbuf)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return 1, assets.IOError(err)
	}
	started, err := common.Start(args.Threads, scriptDirs, cwd, request)
	if err != nil {
		return 1, err
	}
	defer started.Close()
	host := started.Host
	host.Shared.SetConnection(connection)
	settings := common.Settings(&args, args.Render)
	if connection.Bedrock {
		var screenshot jsonv.Value
		if args.Screenshot != nil {
			screenshot = *args.Screenshot
		}
		settings.Set("bedrockScreenshot", screenshot)
	}
	host.Shared.SetSettings(settings)
	stopSignals := installSignals(host.Shared)
	defer stopSignals()
	spec := common.RunSpecOf(&args)
	if args.McpPort != nil {
		scripts := "scripts"
		if len(scriptDirs) > 0 {
			scripts = scriptDirs[0]
		}
		description := ""
		if args.Mix != nil {
			description = *args.Mix
		} else if args.Spec != nil {
			description = *args.Spec
		}
		server, err := mcp.ServeTCP(*args.McpPort, host, args.Connect, scripts, description)
		if err != nil {
			return 1, fmt.Errorf("--mcp-port %d: %w", *args.McpPort, assets.IOError(err))
		}
		defer server.Stop()
		fmt.Fprintf(os.Stderr, "mcp: listening on port %d\n", server.Port)
	}
	if args.PrometheusPort != nil {
		exporter, err := prometheus.Start(*args.PrometheusPort, started.Engines[0].EngineStats())
		if err != nil {
			return 1, fmt.Errorf("--prometheus-port %d: %w", *args.PrometheusPort, assets.IOError(err))
		}
		defer exporter.Stop()
		fmt.Fprintf(os.Stderr, "metrics: http://0.0.0.0:%d/metrics\n", exporter.Port)
	}
	if args.Watch {
		watcher := watch.Watch(scriptDirs, func(changes watch.Changes) {
			brains, err := watch.ReloadInto(host, changes)
			if err != nil {
				fmt.Fprintf(os.Stderr, "scripts: reload failed: %s\n", err)
				return
			}
			fmt.Fprintln(os.Stderr, watch.AppliedLine(changes, brains))
		})
		defer watcher.Stop()
	}
	if started.Render == nil {
		outcome, err := js.Run(host, spec, printRunLine)
		if err != nil {
			return 1, err
		}
		return finishRun(&args, outcome, host)
	}
	stopHUD := make(chan struct{})
	defer close(stopHUD)
	go render.BridgeHUD(host.Shared, started.HUD, stopHUD)
	type ran struct {
		outcome *js.RunOutcome
		err     error
	}
	worker := make(chan ran, 1)
	go func() {
		outcome, err := js.Run(host, spec, printRunLine)
		worker <- ran{outcome, err}
	}()
	window := render.Run(started.Render)
	if window != nil {
		fmt.Fprintf(os.Stderr, "render: %s\n", window)
	}
	if args.Screenshot != nil || args.ExitAfterFrames != nil {
		host.Shared.Stopping.Store(true)
	}
	result := <-worker
	if result.err != nil {
		return 1, result.err
	}
	if window != nil {
		return 1, fmt.Errorf("the renderer failed: %w", window)
	}
	return finishRun(&args, result.outcome, host)
}

func finishRun(args *common.RunArgs, outcome *js.RunOutcome, host *js.Host) (int, error) {
	js.PrintOpStats()
	name, ok := jsonv.AsString(jsonv.Get(outcome.Plan, "name"))
	if !ok {
		name = "run"
	}
	path := common.ReportPath(args.Report, name)
	if err := common.WriteReport(path, outcome.Report); err != nil {
		return 1, err
	}
	curve, written, err := common.WriteCurve(path, outcome.Curve)
	if err != nil {
		return 1, err
	}
	if written {
		printRunLine("curve: " + curve)
	}
	if args.JSON {
		fmt.Println(jsonv.MarshalPretty(outcome.Report))
	} else {
		fmt.Println(outcome.Summary)
		fmt.Println()
		fmt.Println("report: " + path)
	}
	requested := host.Shared.ExitCode.Load()
	if kind, _ := jsonv.AsString(jsonv.Get(outcome.Plan, "kind")); requested >= 0 && kind == "script" {
		return int(requested), nil
	}
	if outcome.Passed {
		return 0, nil
	}
	return 1, nil
}

func listCommand(args common.ListArgs) (int, error) {
	var scriptDirs []string
	for _, dir := range args.Scripts {
		path, err := common.Canonicalize(dir)
		if err != nil {
			return 1, err
		}
		scriptDirs = append(scriptDirs, path)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return 1, assets.IOError(err)
	}
	started, err := common.Start(1, scriptDirs, cwd, nil)
	if err != nil {
		return 1, err
	}
	defer started.Close()
	host := started.Host
	host.Shared.SetSettings(common.Settings(nil, false))
	if err := js.Prepare(host); err != nil {
		return 1, err
	}
	catalog, err := host.Call(0, "__azaleajs_catalog", jsonv.NewObject(), 60*time.Second)
	if err != nil {
		return 1, err
	}
	if args.JSON {
		fmt.Println(jsonv.MarshalPretty(catalog))
		return 0, nil
	}
	fmt.Print(common.CatalogText(catalog))
	return 0, nil
}
