package render

import (
	"fmt"
	"math"
)

// UIVertex matches egui's vertex layout, which the UI pipeline reads: position, uv, then sRGB bytes premultiplied by
// alpha.
type UIVertex struct {
	Pos   [2]float32
	UV    [2]float32
	Color [4]uint8
}

// rgba is a premultiplied sRGB colour, like egui's Color32.
type rgba [4]uint8

func gray(v uint8) rgba { return rgba{v, v, v, 255} }

func blackAlpha(a uint8) rgba { return rgba{0, 0, 0, a} }

// uiPainter collects triangles in screen pixels.
type uiPainter struct {
	font     *uiFont
	Vertices []UIVertex
	Indices  []uint32
}

func (p *uiPainter) vertex(pos pt, c rgba) {
	p.Vertices = append(p.Vertices, UIVertex{Pos: [2]float32{pos.X, pos.Y}, UV: p.font.whiteUV(), Color: c})
}

func (p *uiPainter) triangle(a, b, c uint32) { p.Indices = append(p.Indices, a, b, c) }

// The panels are egui's dark-theme windows: Frame::window with the HUD's fill and inner margin, egui's default
// spacing and text styles.
const (
	panelAnchor      = 8
	panelMargin      = 10
	panelStroke      = 1
	panelWidth       = 260
	windowRadius     = 6
	itemSpacingX     = 8
	itemSpacingY     = 3
	progressHeight   = 18
	separatorSpacing = 6
)

var (
	textColor     = gray(140)
	progressText  = rgba{192, 222, 255, 255}
	strokeColor   = gray(60)
	progressBack  = gray(10)
	windowFill    = gray(27)
	hudFill       = blackAlpha(200)
	shadowColor   = blackAlpha(96)
	shadowOffset  = pt{10, 20}
	shadowBlur    = float32(15)
	healthFill    = rgba{190, 40, 40, 255}
	foodFill      = rgba{160, 110, 40, 255}
	panelStrokeOn = uiStroke{panelStroke, strokeColor}
)

type panelItem interface{ isPanelItem() }

type labelItem struct {
	text    string
	heading bool
}

type progressItem struct {
	fraction float32
	text     string
	fill     rgba
}

type separatorItem struct{}

func (labelItem) isPanelItem()     {}
func (progressItem) isPanelItem()  {}
func (separatorItem) isPanelItem() {}

func label(text string) panelItem   { return labelItem{text: text} }
func heading(text string) panelItem { return labelItem{text: text, heading: true} }

func (f *uiFont) face(heading bool) *fontFace {
	if heading {
		return f.heading
	}
	return f.body
}

// placedItem is an item with its laid-out size; text is the label's galley.
type placedItem struct {
	item          panelItem
	text          galley
	width, height float32
}

func (p *uiPainter) placeItems(items []panelItem) []placedItem {
	placed := make([]placedItem, len(items))
	for i, it := range items {
		placed[i] = placedItem{item: it, width: panelWidth}
		switch item := it.(type) {
		case labelItem:
			g := layoutText(p.font.face(item.heading), item.text, panelWidth)
			placed[i].text, placed[i].width, placed[i].height = g, g.width, g.height
		case progressItem:
			placed[i].height = progressHeight
		case separatorItem:
			placed[i].height = separatorSpacing
		}
	}
	return placed
}

// panel paints an egui window at (x, y) around the items: shadow, frame, an optional title bar, then the items
// top-down, sized to its contents.
func (p *uiPainter) panel(x, y float32, title string, fill rgba, items []panelItem) {
	placed := p.placeItems(items)
	width, height := float32(0), float32(0)
	for i, it := range placed {
		if i > 0 {
			height += itemSpacingY
		}
		width, height = max(width, it.width), height+it.height
	}
	inset := float32(panelMargin + panelStroke)
	var titleText galley
	titleHeight := float32(0)
	if title != "" {
		titleText = layoutText(p.font.heading, title, float32(math.Inf(1)))
		titleHeight = titleText.height + 2*panelMargin
		width = max(width, titleText.width)
	}
	frame := uiRect{pt{x, y}, pt{x + width + 2*inset, y + titleHeight + height + 2*inset}}
	p.rectShape(rectShape{rect: frame.translate(shadowOffset), radius: windowRadius, fill: shadowColor, kind: strokeOutside, blur: shadowBlur})
	p.rectShape(rectShape{rect: frame, radius: windowRadius, fill: fill, stroke: panelStrokeOn, kind: strokeInside})
	if title != "" {
		p.text(pt{x + inset, y + inset}, titleText, textColor)
		line := y + inset + titleText.height + panelMargin
		p.lineSegment(pt{frame.min.X + panelStroke, line}, pt{frame.max.X - panelStroke, line}, panelStrokeOn)
	}
	cx, cy := x+inset, y+inset+titleHeight
	for i, it := range placed {
		if i > 0 {
			cy += itemSpacingY
		}
		switch item := it.item.(type) {
		case labelItem:
			p.text(pt{cx, cy}, it.text, textColor)
		case progressItem:
			p.progressBar(uiRect{pt{cx, cy}, pt{cx + it.width, cy + it.height}}, item)
		case separatorItem:
			p.lineSegment(pt{cx, cy + it.height/2}, pt{cx + it.width, cy + it.height/2}, panelStrokeOn)
		}
		cy += it.height
	}
}

// progressBar is egui's ProgressBar: fully rounded, filled from the left, its text left-aligned in the bar.
func (p *uiPainter) progressBar(outer uiRect, item progressItem) {
	half := outer.height() / 2
	radius := uint8(math.Round(float64(half)))
	p.rectShape(rectShape{rect: outer, radius: radius, fill: progressBack, kind: strokeOutside})
	filled := max(outer.width()*min(max(item.fraction, 0), 1), 2*min(float32(radius), half))
	p.rectShape(rectShape{rect: uiRect{outer.min, pt{outer.min.X + filled, outer.max.Y}}, radius: radius, fill: item.fill, kind: strokeOutside})
	text := layoutText(p.font.body, item.text, float32(math.Inf(1)))
	p.text(pt{outer.min.X + itemSpacingX, outer.min.Y + half - text.height/2}, text, progressText)
}

// ViewMode is how the camera follows the bot; F5 cycles it.
type ViewMode int

const (
	ThirdPerson ViewMode = iota
	FirstPerson
	FreeCamera
)

func (m ViewMode) next() ViewMode { return (m + 1) % 3 }

func (m ViewMode) String() string {
	switch m {
	case FirstPerson:
		return "first person"
	case FreeCamera:
		return "free camera"
	}
	return "third person"
}

// hudItems is the bot panel: the followed bot's HudInfo, falling back to what the client knows.
func hudItems(scene Scene, hud *HudInfo, mode ViewMode) []panelItem {
	bot := scene.Followed
	if bot == nil {
		return []panelItem{heading("no bot yet"), label("waiting for a bot to join")}
	}
	items := []panelItem{heading(bot.Name)}
	if hud != nil && hud.Archetype != "" {
		items = append(items, label("archetype: "+hud.Archetype))
	}
	if hud != nil && hud.Step != "" {
		items = append(items, label("step: "+hud.Step))
	}
	var health float32
	var food uint32
	switch {
	case hud != nil:
		health, food = hud.Health, hud.Food
	default:
		if bot.HasHealth {
			health = bot.Health
		}
		if bot.HasFood {
			food = bot.Food
		}
	}
	items = append(items,
		progressItem{fraction: health / 20, text: fmt.Sprintf("health %.1f", health), fill: healthFill},
		progressItem{fraction: float32(food) / 20, text: fmt.Sprintf("food %d", food), fill: foodFill},
		label(fmt.Sprintf("pos %.1f %.1f %.1f  %s", bot.Pos[0], bot.Pos[1], bot.Pos[2], bot.World)),
	)
	if hud != nil {
		if len(hud.Perception) > 0 {
			items = append(items, separatorItem{}, label("perception"))
			for _, line := range hud.Perception {
				items = append(items, label(line))
			}
		}
		if len(hud.Path) > 0 {
			items = append(items, label(fmt.Sprintf("path: %d nodes", len(hud.Path))))
		}
	}
	index := 0
	for i, name := range scene.Bots {
		if name == bot.Name {
			index = i + 1
			break
		}
	}
	items = append(items, separatorItem{},
		label(fmt.Sprintf("bot %d/%d  ·  Tab: next bot  ·  F5: %s  ·  F1: debug", index, len(scene.Bots), mode)))
	return items
}

// DebugInfo is what the F1 panel shows.
type DebugInfo struct {
	FrameTimeMs       float64
	Timings           *Timings
	Wireframe         bool
	WireframeEnabled  bool
	AABBs             bool
	VisibilityOff     bool
	RenderDistance    int32
	Workers           int
	AverageMeshTimeMs float32
}

func checkbox(on bool, text string) panelItem {
	mark := "[ ]"
	if on {
		mark = "[x]"
	}
	return label(mark + " " + text)
}

func debugItems(d DebugInfo) []panelItem {
	items := []panelItem{
		label(fmt.Sprintf("Frame time: %.2fms", d.FrameTimeMs)),
		label("azaleajs-render (azalea-graphics)"),
		separatorItem{},
	}
	if t := d.Timings; t != nil {
		items = append(items,
			label(fmt.Sprintf("Upload Dirty: %.2fms", t.UploadDirty)),
			label(fmt.Sprintf("Terrain Pass: %.2fms", t.Terrain)),
			label(fmt.Sprintf("HiZ Compute: %.2fms", t.HiZ)),
			label(fmt.Sprintf("Visibility Compute: %.2fms", t.Visibility)),
			label(fmt.Sprintf("UI Pass: %.2fms", t.UI)),
			label(fmt.Sprintf("Total GPU: %.2fms", t.Total)))
	} else {
		items = append(items, label("GPU timings: Not enabled"))
	}
	wire := "Wireframe mode (F3)"
	aabbs := "Render aabbs (F2)"
	if !d.WireframeEnabled {
		wire += " - unsupported"
		aabbs += " - unsupported"
	}
	items = append(items, separatorItem{},
		checkbox(d.Wireframe, wire),
		checkbox(d.AABBs, aabbs),
		checkbox(d.VisibilityOff, "Disable visibility calculation (F4)"),
		label(fmt.Sprintf("Render distance: %d", d.RenderDistance)),
		label(fmt.Sprintf("Worker threads: %d", d.Workers)),
		label(fmt.Sprintf("Average mesh time: %gms", d.AverageMeshTimeMs)))
	return items
}

// Timings are GPU times in milliseconds, from timestamp queries (AZALEAJS_RENDER_TIMESTAMPS=1).
type Timings struct {
	UploadDirty, Terrain, HiZ, Visibility, UI, Total float64
}

const (
	stampStartFrame = iota
	stampStartUploadDirty
	stampEndUploadDirty
	stampStartTerrain
	stampEndTerrain
	stampStartHiZ
	stampEndHiZ
	stampStartVisibility
	stampEndVisibility
	stampStartUI
	stampEndUI
	stampEndFrame
	stampCount
)

func timingsFromTicks(ticks [stampCount]uint64, periodNs float32) Timings {
	ms := func(start, end int) float64 {
		if ticks[end] < ticks[start] {
			return 0
		}
		return float64(ticks[end]-ticks[start]) * float64(periodNs) / 1e6
	}
	return Timings{
		UploadDirty: ms(stampStartUploadDirty, stampEndUploadDirty),
		Terrain:     ms(stampStartTerrain, stampEndTerrain),
		HiZ:         ms(stampStartHiZ, stampEndHiZ),
		Visibility:  ms(stampStartVisibility, stampEndVisibility),
		UI:          ms(stampStartUI, stampEndUI),
		Total:       ms(stampStartFrame, stampEndFrame),
	}
}

// buildUI paints the HUD panel, and the debug panel when shown, for a screen of the given size.
func buildUI(font *uiFont, width, height uint32, scene Scene, hud *HudInfo, mode ViewMode, debug *DebugInfo) *uiPainter {
	p := &uiPainter{font: font}
	p.panel(panelAnchor, panelAnchor, "", hudFill, hudItems(scene, hud, mode))
	if debug != nil {
		x := max(float32(width)-panelAnchor-panelWidth-2*(panelMargin+panelStroke), panelAnchor)
		p.panel(x, panelAnchor, "Debug Info", windowFill, debugItems(*debug))
	}
	return p
}
