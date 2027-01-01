package bedrock

import (
	"math"
	"slices"
	"strings"

	"azaleajs/internal/bedrock/jsonui"
)

// A letterer sets the texts of screens for the engine that lays them out.
type letterer struct{ s *session }

// setText is a text in its lines. size is how many pixels of the interface one
// of a letter takes, step how far the lines are apart, and top where the letters
// of the first begin.
type setText struct {
	lines           [][]styled
	size, step, top float64
}

func (t setText) String() string {
	var out strings.Builder
	for i, line := range t.lines {
		if i > 0 {
			out.WriteByte('\n')
		}
		for _, s := range line {
			out.WriteRune(s.r)
		}
	}
	return out.String()
}

var fontSizes = map[string]float64{"small": .5, "normal": 1, "medium": 1, "large": 2, "extra_large": 4}

// The letters of a line begin a pixel below its top, however large they are.
const lineTop = 1

func (l letterer) Localize(text string) string {
	if v, ok := l.s.lookup(text); ok {
		return v
	}
	return l.s.keys(text)
}

// Set breaks a text into lines. What is higher than it may be loses its last
// lines and ends with dots.
func (l letterer) Set(text string, style jsonui.Style, width, height float64) jsonui.Block {
	a := l.s.assets
	size := fontSizes[style.Size]
	if size == 0 {
		size = 1
	}
	if style.Scale > 0 {
		size *= min(style.Scale, 64)
	}
	lines := splitLines(clip(text, maxFormText))
	markPages(lines...)
	if width >= 0 {
		lines = a.wrap(lines, width/size, style.Hyphen)
	}
	// What lines have between them is half above and half below each.
	out := setText{size: size, step: lineHeight*size + style.Padding, top: lineTop + style.Padding/2}
	cut := false
	if height >= 0 {
		if room := max(1, int(height/max(.01, out.step)+1e-3)); len(lines) > room {
			after := lines[room]
			lines = slices.Clone(lines[:room])
			lines[room-1] = a.dotted(lines[room-1], after, width/size)
			cut = true
		}
	}
	out.lines = lines
	w := 0.
	for _, line := range lines {
		w = math.Max(w, a.lineWidth(line))
	}
	return jsonui.Block{W: w * size, H: float64(len(lines)) * out.step, Cut: cut, Data: out}
}

// dotted ends a line with dots, in the looks of what would follow. Words go
// until there is room for them.
func (a *assets) dotted(line, after []styled, width float64) []styled {
	dot := styled{r: '.'}
	if len(after) > 0 {
		dot = after[0]
	} else if len(line) > 0 {
		dot = line[len(line)-1]
	}
	dot.r = '.'
	dots := []styled{dot, dot, dot}
	for width >= 0 && len(line) > 0 && a.lineWidth(line)+a.lineWidth(dots) > width+1e-6 {
		end := len(line) - 1
		for end > 0 && line[end].r != ' ' {
			end--
		}
		if end == 0 {
			// One word takes all the room, so its letters go.
			end = len(line) - 1
		}
		line = line[:end]
	}
	return append(slices.Clone(line), dots...)
}

// label draws a text that the engine placed.
func (p *painter) label(it jsonui.Item) {
	block := it.Lines()
	text, ok := block.Data.(setText)
	if !ok {
		return
	}
	align := map[string]float64{"center": .5, "right": 1}[it.Style().Align]
	color, alpha := tintOf(it.Control, "color")
	if alpha *= it.Alpha; alpha <= 0 {
		return
	}
	ink := uint32(channel(color[0]*255+.5))<<16 | uint32(channel(color[1]*255+.5))<<8 | uint32(channel(color[2]*255+.5))
	shadow := it.Flag("shadow", false)
	clip := p.area(it.Clip).Intersect(p.im.Rect)
	if !p.spend(clip.Intersect(p.area(it.Box))) {
		return
	}
	for i, line := range text.lines {
		if at := (it.Box.Y + float64(i)*text.step) * p.scale; text.step > 0 && (at > float64(clip.Max.Y) || at+2*lineHeight*text.size*p.scale < float64(clip.Min.Y)) {
			continue
		}
		x := it.Box.X + (it.Box.W-p.a.lineWidth(line)*text.size)*align
		top := it.Box.Y + text.top + float64(i)*text.step
		p.a.write(line, math.Floor(x*p.scale+.5), math.Floor(top*p.scale+.5), p.scale*text.size, ink, p.tick, shadow, clip, func(px, py int, c [3]uint8, share float64) {
			mix(p.im.Pix[p.im.PixOffset(px, py):], c, share*alpha, false)
		})
	}
}
