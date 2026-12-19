//go:build render

package render

import (
	"errors"
	"fmt"
	"image"
	"runtime"
	"time"

	"azaleajs/internal/render/window"
)

// Available reports whether this build has the renderer (built with -tags render).
const Available = true

// Run opens the window and renders until it is closed, or until ExitAfterFrames frames were drawn (saving
// Screenshot first, if set). Without a display, or with AZALEAJS_RENDER_HEADLESS=1, a run with a screenshot or a
// frame count renders offscreen instead. Call it from the main goroutine: it locks the OS thread for the window.
func Run(h *Handle) error {
	defer h.closed.Store(true)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	assets, err := resolveAssetsDir(h.opts.AssetsDir)
	if err != nil {
		return err
	}
	exitAfter := h.opts.ExitAfterFrames
	if exitAfter == 0 && h.opts.Screenshot != "" {
		exitAfter = defaultScreenshotFrames
	}
	args := rendererArgs{debug: envFlag("AZALEAJS_RENDER_DEBUG"), timestamps: envFlag("AZALEAJS_RENDER_TIMESTAMPS"), assets: assets}
	width, height := max(h.opts.Width, 1), max(h.opts.Height, 1)

	if envFlag("AZALEAJS_RENDER_HEADLESS") || !hasDisplay() {
		if exitAfter == 0 {
			return errors.New("no display (DISPLAY and WAYLAND_DISPLAY are unset): a headless render needs a screenshot path or a frame count")
		}
		return runHeadless(h, args, width, height, exitAfter)
	}
	win, err := window.Open("azaleajs", width, height)
	if err != nil {
		return fmt.Errorf("creating the window: %w", err)
	}
	defer win.Close()
	r, err := newRenderer(win, width, height, args)
	if err != nil {
		return fmt.Errorf("creating the renderer: %w", err)
	}
	defer r.destroy()
	return runWindow(h, r, win, exitAfter)
}

func drawOne(r *renderer, h *Handle, dt time.Duration, capture bool) (*image.NRGBA, error) {
	scene := h.snapshot()
	var hud *HudInfo
	if scene.Followed != nil {
		if info, ok := h.hud.Get(scene.Followed.Name); ok {
			hud = &info
		}
	}
	r.update(dt, scene)
	if err := r.maybeRecreate(); err != nil {
		return nil, err
	}
	r.lastFrameMs = float64(dt.Microseconds()) / 1000
	captured, err := r.drawFrame(h, scene, hud, capture)
	if err != nil {
		return nil, err
	}
	return captured, r.maybeRecreate()
}

func runHeadless(h *Handle, args rendererArgs, width, height, frames uint32) error {
	r, err := newRenderer(nil, width, height, args)
	if err != nil {
		return fmt.Errorf("creating the headless renderer: %w", err)
	}
	const frameTime = 16667 * time.Microsecond
	last := time.Now()
	var captured *image.NRGBA
	for frame := uint32(1); frame <= frames; frame++ {
		now := time.Now()
		dt := now.Sub(last)
		last = now
		capture := frame == frames && h.opts.Screenshot != ""
		shot, err := drawOne(r, h, dt, capture)
		if err != nil {
			r.destroy()
			return err
		}
		if capture {
			captured = shot
		}
		if rest := frameTime - time.Since(now); rest > 0 {
			time.Sleep(rest)
		}
	}
	r.destroy()
	if h.opts.Screenshot != "" {
		return saveScreenshot(captured, h.opts.Screenshot)
	}
	return nil
}

var keys = [...]Key{
	window.KeyTab:        KeyTab,
	window.KeyEscape:     KeyEscape,
	window.KeyF1:         KeyF1,
	window.KeyF2:         KeyF2,
	window.KeyF3:         KeyF3,
	window.KeyF4:         KeyF4,
	window.KeyF5:         KeyF5,
	window.KeyW:          KeyW,
	window.KeyA:          KeyA,
	window.KeyS:          KeyS,
	window.KeyD:          KeyD,
	window.KeyUp:         KeyUp,
	window.KeyDown:       KeyDown,
	window.KeyLeft:       KeyLeft,
	window.KeyRight:      KeyRight,
	window.KeySpace:      KeySpace,
	window.KeyShiftLeft:  KeyShift,
	window.KeyShiftRight: KeyShift,
}

func translateKey(code window.KeyCode) Key {
	if code < 0 || int(code) >= len(keys) {
		return KeyOther
	}
	return keys[code]
}

func runWindow(h *Handle, r *renderer, win window.Window, exitAfter uint32) error {
	grabbed := false
	last := time.Now()
	frames := uint32(0)
	for {
		for _, event := range win.PollEvents() {
			switch ev := event.(type) {
			case window.CloseRequested:
				return nil
			case window.Resized:
				r.resize(ev.Width, ev.Height)
			case window.Key:
				key := translateKey(ev.Code)
				if ev.Pressed && !ev.Repeat {
					switch key {
					case KeyTab:
						h.NextBot()
						continue
					case KeyEscape:
						if win.SetCursorGrab(false) == nil {
							grabbed = false
						}
						continue
					}
				}
				if !ev.Repeat {
					r.processKey(key, ev.Pressed)
				}
			case window.MouseWheel:
				r.scroll(float32(ev.Lines))
			case window.MouseButton:
				if ev.Button == 0 && ev.Pressed && !grabbed && win.SetCursorGrab(true) == nil {
					grabbed = true
				}
			case window.MouseMotion:
				if grabbed {
					r.controller.HandleMouse(ev.DX, ev.DY)
				}
			}
		}
		if w, hgt := win.Size(); w == 0 || hgt == 0 {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		now := time.Now()
		dt := now.Sub(last)
		last = now
		frames++
		lastFrame := exitAfter > 0 && frames >= exitAfter
		capture := lastFrame && h.opts.Screenshot != ""
		captured, err := drawOne(r, h, dt, capture)
		if err != nil {
			return err
		}
		if lastFrame {
			if h.opts.Screenshot != "" {
				return saveScreenshot(captured, h.opts.Screenshot)
			}
			return nil
		}
	}
}
