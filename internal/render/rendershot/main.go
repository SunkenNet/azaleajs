// Command rendershot joins one idle bot to a server and renders what it sees, as `azaleajs run idle:1 --render`
// does: a development tool for comparing the Go renderer with the Rust one. Build it with -tags render.
package main

import (
	"flag"
	"fmt"
	"os"

	"azaleajs/internal/engine"
	"azaleajs/internal/js"
	"azaleajs/internal/render"
)

type discard struct{}

func (discard) Send(js.BotMsg) {}

func main() {
	server := flag.String("server", "127.0.0.1:25565", "server address")
	name := flag.String("name", "bot_0", "bot username")
	assets := flag.String("assets", "", "client assets folder")
	screenshot := flag.String("screenshot", "", "PNG path for the last frame")
	frames := flag.Uint("exit-after-frames", 0, "frames to draw before closing")
	width := flag.Uint("width", 1280, "window width")
	height := flag.Uint("height", 720, "window height")
	archetype := flag.String("archetype", "idle", "archetype the HUD shows")
	step := flag.String("step", "setup", "step the HUD shows")
	flag.Parse()

	eng := engine.Start()
	defer eng.Close()
	hud := render.NewHudBoard()
	hud.Set(*name, render.HudInfo{Name: *name, Archetype: *archetype, Step: *step, Health: 20, Food: 20})
	h := render.NewHandle(render.Options{
		AssetsDir: *assets, Screenshot: *screenshot, ExitAfterFrames: uint32(*frames), Width: uint32(*width), Height: uint32(*height),
	}, hud, eng)
	eng.Spawn(eng.NextBotID(), js.BotSpec{Username: *name, Address: *server, Auth: js.AuthOffline{}, ViewDistance: 4}, discard{})
	if err := render.Run(h); err != nil {
		fmt.Fprintln(os.Stderr, "rendershot:", err)
		os.Exit(1)
	}
}
