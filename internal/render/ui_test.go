package render

import (
	"math"
	"strings"
	"testing"
)

func nearUI(a, b float32) bool { return math.Abs(float64(a-b)) < 1e-4 }

func e2eHUD() (Scene, *HudInfo) {
	scene := Scene{Bots: []string{"bot_0"}, Followed: &FollowedBot{Name: "bot_0", World: "minecraft:overworld", Pos: [3]float64{0.5, 101, 0.5}}}
	return scene, &HudInfo{Name: "bot_0", Archetype: "idle", Step: "setup", Health: 20, Food: 20}
}

// The expected values below come from egui 0.32.3 laying out and tessellating the same HUD at one pixel per point.

func TestFontFacesMatchEpaintMetrics(t *testing.T) {
	font := newUIFont()
	for _, tc := range []struct {
		face              *fontFace
		rowHeight, ascent float32
	}{{font.body, 14.375, 11.65625}, {font.heading, 20.6875, 16.78125}} {
		if tc.face.rowHeight != tc.rowHeight || tc.face.ascent != tc.ascent {
			t.Errorf("face metrics %v %v, want %v %v", tc.face.rowHeight, tc.face.ascent, tc.rowHeight, tc.ascent)
		}
	}
	for _, tc := range []struct {
		face    *fontFace
		r       rune
		advance float32
		offset  pt
		w, h    int
	}{
		{font.body, 'a', 6.3568244, pt{0, -7}, 6, 8},
		{font.body, ' ', 2.8474576, pt{}, 0, 0},
		{font.heading, 'b', 10.401427, pt{1, -14}, 9, 15},
		{font.heading, '_', 8.742194, pt{-1, 2}, 10, 2},
	} {
		g := tc.face.glyph(tc.r)
		if !nearUI(g.advance, tc.advance) || g.offset != tc.offset || g.w != tc.w || g.h != tc.h {
			t.Errorf("%q: %+v, want advance %v offset %v size %dx%d", tc.r, g, tc.advance, tc.offset, tc.w, tc.h)
		}
	}
	if g := font.body.glyph('\u4e00'); g != font.body.replacement {
		t.Errorf("unsupported character got %+v, want the replacement glyph", g)
	}
}

func rowText(row textRow) string {
	var b strings.Builder
	for _, g := range row.glyphs {
		b.WriteRune(g.r)
	}
	return b.String()
}

func TestLayoutTextWrapsAtLastSpace(t *testing.T) {
	font := newUIFont()
	g := layoutText(font.body, "bot 1/1  ·  Tab: next bot  ·  F5: third person  ·  F1: debug", panelWidth)
	want := []string{"bot 1/1  ·  Tab: next bot  ·  F5: third person  ·  ", "F1: debug"}
	if len(g.rows) != len(want) || g.height != 28 {
		t.Fatalf("got %d rows, height %v", len(g.rows), g.height)
	}
	for i, row := range g.rows {
		if rowText(row) != want[i] || row.y != float32(14*i) || row.ascent != 11 {
			t.Errorf("row %d: %q at y %v baseline %v", i, rowText(row), row.y, row.ascent)
		}
	}
	if x := g.rows[1].glyphs[1].x; x != 6 {
		t.Errorf("glyphs advance on whole pixels: '1' at %v, want 6", x)
	}
	one := layoutText(font.heading, "bot_0", float32(math.Inf(1)))
	if len(one.rows) != 1 || one.height != 21 || one.rows[0].ascent != 17 {
		t.Errorf("heading: %+v", one)
	}
	empty := layoutText(font.body, "a\n\nb", panelWidth)
	if len(empty.rows) != 3 || empty.height != 42 {
		t.Errorf("empty line: %d rows, height %v", len(empty.rows), empty.height)
	}
}

func TestHUDTessellatesLikeEgui(t *testing.T) {
	scene, hud := e2eHUD()
	p := buildUI(newUIFont(), 1280, 720, scene, hud, ThirdPerson, nil)
	if len(p.Vertices) != 976 || len(p.Indices) != 3*1006 {
		t.Fatalf("got %d vertices, %d triangles; egui makes 976 and 1006", len(p.Vertices), len(p.Indices)/3)
	}
	for _, tc := range []struct {
		i     int
		pos   pt
		color rgba
	}{
		{0, pt{292.5, 189.73155}, blackAlpha(96)},
		{1, pt{307.5, 190.46846}, rgba{}},
		{72, pt{290.5, 177.62456}, rgba{}},
		{73, pt{289.5, 177.57544}, gray(60)},
		{75, pt{288.5, 177.52632}, blackAlpha(200)},
	} {
		v := p.Vertices[tc.i]
		if !nearUI(v.Pos[0], tc.pos.X) || !nearUI(v.Pos[1], tc.pos.Y) || rgba(v.Color) != tc.color {
			t.Errorf("vertex %d: %v %v, want %v %v", tc.i, v.Pos, v.Color, tc.pos, tc.color)
		}
	}
}

func TestPanelSizesToItsContent(t *testing.T) {
	font := newUIFont()
	p := &uiPainter{font: font}
	placed := p.placeItems([]panelItem{heading("no bot yet"), label("waiting for a bot to join")})
	if placed[0].height != 21 || placed[1].height != 14 || placed[0].width >= panelWidth {
		t.Errorf("placed %+v", placed)
	}
	bars := p.placeItems([]panelItem{progressItem{fraction: 0.5}, separatorItem{}})
	if bars[0].width != panelWidth || bars[0].height != progressHeight || bars[1].height != separatorSpacing {
		t.Errorf("placed %+v", bars)
	}
}

func TestProgressBarKeepsItsRoundedEnd(t *testing.T) {
	p := &uiPainter{font: newUIFont()}
	p.progressBar(uiRect{pt{0, 0}, pt{260, 18}}, progressItem{fraction: 0, fill: healthFill})
	right := float32(0)
	for _, v := range p.Vertices {
		if rgba(v.Color) == healthFill {
			right = max(right, v.Pos[0])
		}
	}
	if right < 17.4 || right > 17.6 {
		t.Errorf("empty bar fill reaches %v, want the 18 px end cap", right)
	}
}

func TestRoundedRectangleClampsRadius(t *testing.T) {
	path := roundedRectangle(uiRect{pt{0, 0}, pt{100, 18}}, 9.4)
	for _, p := range path {
		if p.Y < 0 || p.Y > 18 || p.X < 0 || p.X > 100 {
			t.Fatalf("point %v outside the rect", p)
		}
	}
	if len(path) != 4*8+2 {
		t.Errorf("got %d points; the shared ends of the half circles are dropped", len(path))
	}
	if square := roundedRectangle(uiRect{pt{0, 0}, pt{4, 4}}, 0); len(square) != 4 {
		t.Errorf("no radius: %v", square)
	}
}

func TestRasterizerCoverage(t *testing.T) {
	r := newRasterizer(2, 2)
	corners := []pt{{0.5, 0.5}, {1.5, 0.5}, {1.5, 1.5}, {0.5, 1.5}}
	for i := range corners {
		r.drawLine(corners[i], corners[(i+1)%4])
	}
	for i, c := range r.coverage() {
		if !nearUI(c, 0.25) {
			t.Errorf("pixel %d coverage %v, want 0.25", i, c)
		}
	}
	if alphaFromCoverage(0.5) != 191 || alphaFromCoverage(2) != 255 || alphaFromCoverage(-1) != 0 {
		t.Errorf("alpha from coverage: %d %d %d", alphaFromCoverage(0.5), alphaFromCoverage(2), alphaFromCoverage(-1))
	}
}

func TestFontFallsBackWithoutGlyphs(t *testing.T) {
	if _, err := parseTTF([]byte("not a font")); err == nil {
		t.Error("garbage parsed as a font")
	}
	blank := &fontFace{rowHeight: 14.375, ascent: 11.65625}
	g := layoutText(blank, "abc", panelWidth)
	if g.height != 14 || g.width != 0 {
		t.Errorf("blank face: %+v", g)
	}
	p := &uiPainter{font: newUIFont()}
	p.text(pt{0, 0}, g, textColor)
	if len(p.Vertices) != 0 {
		t.Errorf("blank face drew %d vertices", len(p.Vertices))
	}
}
