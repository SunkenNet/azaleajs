package bedrock

import (
	"image"
	"math"
	"strings"

	"azaleajs/internal/bedrock/jsonui"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// With a copy of the game's own pack the screen is drawn from its UI files, as
// far as they describe it and with what the server's packs change in them.
// Without one there is the plain overlay.
type interfaceState struct {
	hud, front, toasts *openScreen
	// cursor is where the mouse is, in pixels of the interface.
	cursor [2]float64
	// size is that of the last picture, in pixels of the interface.
	size [2]float64
	// stale tells that the HUD has not seen the latest texts.
	stale bool
	// failed are the screens that no pack here describes.
	failed map[string]bool
}

// An openScreen is a screen of the client with what it shows.
type openScreen struct {
	*jsonui.Screen
	name string
	// of is the form, window or dialogue that it is open for.
	of    any
	model *uiModel
	// fill brings the model up to date.
	fill func(*uiModel)
}

// A uiModel is what bindings read: single values, those of the entries of
// collections, and what factories have made.
type uiModel struct {
	globals     map[string]any
	collections map[string]func(i int, name string) (any, bool)
	// within are the collections whose entries are those of an entry of another.
	within   map[string]func(in map[string]int, i int, name string) (any, bool)
	products map[string][]jsonui.Product
	// slots tells for collections of items where their first one is.
	slots map[string]slotItem
}

func (m *uiModel) Global(name string) (any, bool) {
	if v, ok := m.globals[name]; ok {
		return v, true
	}
	v, ok := quietBindings[name]
	return v, ok
}

// quietBindings are parts of the client's screens that never show here: room for
// the rims of televisions, arranging the HUD, hints for touch and controllers,
// and bundles.
var quietBindings = func() map[string]any {
	out := map[string]any{"#layout_customization_main_panel_offset_y": 0., "#layout_customization_sub_panel_offset_y": 0., "#bundle_tooltip_grid_dimensions": pair(0, 0),
		"#layout_customization_dimension": pair(0, 0), "#bundle_weight_bar_ratio": 1., "#toast_icon_section_content": []any{}, "#not_data_bound": true}
	for _, name := range strings.Fields(`safezone_outer_left safezone_outer_top safezone_outer_right safezone_outer_bottom safezone_inner_left safezone_inner_top
		safezone_inner_right safezone_inner_bottom layout_customization_main_panel_visible layout_customization_sub_panel_visible wysiwyg_no_control_selected
		wysiwyg_reset_button_enabled wysiwyg_control_selected hotbar_elipses_left_visible hotbar_elipses_right_visible auto_save_animation_visible is_container_screen
		show_bundle_tooltip_hover show_bundle_tooltip_pocket bundle_has_selected_item is_selected_bundle_empty is_selected_bundle_full gamepad_helper_visible
		gamepad_cursor_visible is_using_touch tts_enabled inventory_selected_icon_visible item_lock_notification_visible progress_icon_visible`) {
		out["#"+name] = false
	}
	for _, name := range strings.Fields("bundle_name bundle_empty_description selected_bundle_item_text inventory_touch_button") {
		out["#"+name] = ""
	}
	return out
}()

func (m *uiModel) Item(collection string, i int, name string, in map[string]int) (any, bool) {
	if read := m.collections[collection]; read != nil && i >= 0 {
		return read(i, name)
	}
	if read := m.within[collection]; read != nil && i >= 0 {
		return read(in, i, name)
	}
	return nil, false
}

func (m *uiModel) Products(factory string) []jsonui.Product { return m.products[factory] }

// uiPack lets the engine read the files of a pack.
type uiPack struct {
	name string
	read func(string) []byte
}

func (p uiPack) Name() string            { return p.name }
func (p uiPack) Read(name string) []byte { return p.read(name) }

// uiFiles keeps the UI files of every pack, as they are merged and do not
// replace each other.
func uiFiles(layers []layer) []jsonui.Pack {
	var out []jsonui.Pack
	for _, l := range layers {
		files := map[string][]byte{}
		for name, data := range l.files {
			if strings.HasPrefix(name, "ui/") && strings.HasSuffix(name, ".json") {
				files[name] = data
			}
		}
		if len(files) > 0 {
			out = append(out, uiPack{l.name, func(name string) []byte { return files[name] }})
		}
	}
	return out
}

// library has the UI of all packs, or is nil without the game's own.
func (a *assets) library() *jsonui.Library {
	if a == nil || !a.vanilla.has("ui/_ui_defs.json") {
		return nil
	}
	if a.ui == nil {
		a.ui = jsonui.Load(append(append([]jsonui.Pack(nil), a.uiPacks...), uiPack{"vanilla", a.vanilla.read}))
		for _, p := range a.ui.Problems() {
			// One file of the game itself cannot be read.
			if !strings.HasPrefix(p, "vanilla: ") {
				a.problem("%s", p)
			}
		}
	}
	return a.ui
}

// guiScale is how many pixels one of the interface takes: the most that leave
// the interface at least this large.
const (
	leastWidth  = 376
	leastHeight = 250
)

func guiScale(w, h int) int { return max(1, min(w/leastWidth, h/leastHeight)) }

func (s *session) uiCursor() [2]float64 { return s.ui.cursor }

func (s *session) seconds() float64 { return float64(s.tick) * tickSeconds }

// What the client tells every screen about itself: a player at a desktop
// computer with mouse and keys.
func clientVars(more map[string]any) map[string]any {
	out := map[string]any{"$desktop_screen": true, "$pocket_screen": false, "$education_edition": false, "$is_editor_mode_enabled": false, "$is_ps4": false, "$is_ps5": false,
		"$is_desktop": true, "$is_console": false, "$is_ios": false, "$is_android": false, "$is_publish": true, "$is_holographic": false, "$touch": false, "$mouse": true,
		"$gamepad_supported": true, "$is_low_memory_device": false, "$is_berwick": false, "$is_settings_screen": false, "$console_edition": false, "$compress_hud_width": false,
		"$win10_edition": true, "$game_pad": false, "$trial": false, "$is_worldbuilder": false, "$ignore_3rd_party_servers": false, "$nx_os": false, "$apple_os": false, "$google_os": false,
		"$bottom_vertical_safezone_size": 0.}
	for k, v := range more {
		out[k] = v
	}
	return out
}

// open builds a screen of the client, or gives nil when it cannot.
func (s *session) openUI(name string, of any, vars map[string]any, fill func(*uiModel)) *openScreen {
	library := s.assets.library()
	if library == nil || s.ui.failed[name] {
		return nil
	}
	o := &openScreen{name: name, of: of, model: &uiModel{}, fill: fill}
	fill(o.model)
	screen, err := library.Open(name, clientVars(vars), o.model, letterer{s})
	if err != nil {
		s.problem("the screen %s: %v", name, err)
		if s.ui.failed == nil {
			s.ui.failed = map[string]bool{}
		}
		s.ui.failed[name] = true
		return nil
	}
	o.Screen = screen
	return o
}

// update brings a screen up to date with the session.
func (o *openScreen) update(s *session) {
	o.model.products, o.model.collections, o.model.globals = nil, nil, nil
	o.fill(o.model)
	o.Update(s.seconds(), s.ui.size[0], s.ui.size[1])
	for _, p := range o.Problems() {
		if !strings.Contains(p, "no binding gives it") {
			s.assets.problem("%s: %s", o.name, p)
		}
	}
}

// frontUI is the screen of the client that covers the game, if its files
// describe it.
func (s *session) frontUI() *openScreen {
	of, open := s.frontScreen()
	if of == nil {
		s.ui.front = nil
		return nil
	}
	if f := s.ui.front; f != nil && f.of == of {
		return f
	}
	if s.ui.front = open(); s.ui.front != nil {
		// The client puts the mouse in the middle when a screen opens.
		s.ui.cursor = [2]float64{s.ui.size[0] / 2, s.ui.size[1] / 2}
	}
	return s.ui.front
}

// frontScreen tells what is in front, and how to open its screen.
func (s *session) frontScreen() (any, func() *openScreen) {
	x := &s.screen
	f := x.form
	if f == nil {
		f = x.settings
	}
	switch {
	case f != nil:
		return f, func() *openScreen { return s.formScreen(f) }
	case s.life.dead:
		return &s.life, s.deathScreen
	case x.sign != nil:
		return nil, nil
	case x.dialogue != nil:
		return x.dialogue, func() *openScreen { return s.npcScreen(x.dialogue) }
	case s.window != nil:
		return s.window, func() *openScreen { return s.windowScreen(s.window) }
	}
	return nil, nil
}

func (s *session) hudUI() *openScreen {
	if s.ui.hud == nil {
		s.ui.hud = s.openUI("hud.hud_screen", nil, nil, s.fillHUD)
	}
	return s.ui.hud
}

// drawInterface draws the client's own screen, and tells whether it could.
func (s *session) drawInterface(im *image.RGBA) bool {
	if s.assets.library() == nil {
		return false
	}
	scale := guiScale(im.Rect.Dx(), im.Rect.Dy())
	// The client lays out whole pixels, of which the last may be cut off.
	s.ui.size = [2]float64{math.Ceil(float64(im.Rect.Dx()) / float64(scale)), math.Ceil(float64(im.Rect.Dy()) / float64(scale))}
	p := &painter{im: im, scale: float64(scale), a: s.assets, s: s, tick: s.tick}
	if s.coveredPlainly() {
		return false
	}
	if front := s.frontUI(); front != nil {
		front.update(s)
		if front.Point(s.ui.cursor[0], s.ui.cursor[1]) {
			front.update(s)
		}
		p.draw(front.Screen)
	} else if of, _ := s.frontScreen(); of != nil {
		return false
	} else if hud := s.hudUI(); hud != nil {
		hud.update(s)
		s.ui.stale = false
		p.draw(hud.Screen)
		if s.freeCamera == nil && !s.screen.hides(packet.HudElementCrosshair) {
			p.crosshair()
		}
	} else {
		return false
	}
	s.drawPopups(p)
	return true
}

// crosshair turns the colours around behind two lines of nine pixels.
func (p *painter) crosshair() {
	x, y := math.Floor((p.s.ui.size[0]-15)/2)+3, math.Floor((p.s.ui.size[1]-15)/2)+3
	for _, line := range []jsonui.Box{{X: x, Y: y + 4, W: 9, H: 1}, {X: x + 4, Y: y, W: 1, H: 4}, {X: x + 4, Y: y + 5, W: 1, H: 4}} {
		r := p.area(line).Intersect(p.im.Rect)
		for py := r.Min.Y; py < r.Max.Y; py++ {
			for px := r.Min.X; px < r.Max.X; px++ {
				c := p.im.Pix[p.im.PixOffset(px, py):]
				c[0], c[1], c[2] = 255-c[0], 255-c[1], 255-c[2]
			}
		}
	}
}

// coveredPlainly tells whether something is open that the UI files do not
// describe.
func (s *session) coveredPlainly() bool {
	x := &s.screen
	return x.sign != nil && !s.life.dead && x.form == nil && x.settings == nil || len(x.screens) > 0 && x.form == nil && x.settings == nil && x.dialogue == nil && s.window == nil && !s.life.dead
}

// touchHUD lets the HUD see texts that the next picture would miss, as packs
// keep some of them.
func (s *session) touchHUD() {
	if !s.ui.stale || s.assets.library() == nil {
		return
	}
	s.ui.stale = false
	if s.ui.size == [2]float64{} {
		s.ui.size = [2]float64{480, 270}
	}
	_ = s.guard("the HUD", func() error {
		if hud := s.hudUI(); hud != nil {
			hud.update(s)
		}
		return nil
	})
}

func pair(a, b float64) []any { return []any{a, b} }
