package bedrock

import (
	"encoding/json"
	"image"
	"math"
	"strings"

	"azaleajs/internal/bedrock/jsonui"
)

// A painter draws what the engine has laid out. Places are in pixels of the
// interface, and the picture has scale of its own for each.
type painter struct {
	im    *image.RGBA
	scale float64
	a     *assets
	s     *session
	tick  uint64
	// spent counts the pixels that were painted, as a pack can lay any number of
	// pictures over each other.
	spent int
}

// maxPaints is how many times a screen may paint the whole picture.
const maxPaints = 150

func (p *painter) spend(r image.Rectangle) bool {
	p.spent += r.Dx() * r.Dy()
	return p.spent <= maxPaints*p.im.Rect.Dx()*p.im.Rect.Dy()
}

func (p *painter) area(b jsonui.Box) image.Rectangle {
	at := func(v float64) int { return int(math.Floor(max(-1e6, min(1e6, v*p.scale)) + .5)) }
	return image.Rect(at(b.X), at(b.Y), at(b.X+b.W), at(b.Y+b.H))
}

// A uiTexture is a picture with what its side file says: how large the client
// takes it for, and how much of each side keeps its size when it is stretched.
// One with a slice fills its place, also when nothing is kept.
type uiTexture struct {
	im     *image.NRGBA
	base   [2]float64
	slice  [4]float64
	sliced bool
	tiled  any
}

var whitePicture = func() *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	for i := range im.Pix {
		im.Pix[i] = 255
	}
	return im
}()

// missingPicture is the client's sign for a texture that is not there.
var missingPicture = func() *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	for i := range 4 {
		copy(im.Pix[i*4:], []uint8{0, 0, 0, 255})
		if i == 0 || i == 3 {
			copy(im.Pix[i*4:], []uint8{255, 0, 255, 255})
		}
	}
	return im
}()

func (a *assets) uiTexture(name string) (*uiTexture, error) {
	key := strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(name, ".png"), ".tga"))
	if t := a.uiTextures[key]; t != nil {
		return t, nil
	}
	im, err := a.texture(key)
	if err != nil {
		if key != "textures/ui/white" {
			return nil, err
		}
		im = whitePicture
	}
	t := &uiTexture{im: im, base: [2]float64{float64(im.Rect.Dx()), float64(im.Rect.Dy())}}
	var side struct {
		Slice any   `json:"nineslice_size"`
		Base  []any `json:"base_size"`
		Tiled any
	}
	if data := a.read(key + ".json"); data != nil && decodeJSON(data, &side) == nil {
		if len(side.Base) == 2 {
			w, okW := side.Base[0].(float64)
			h, okH := side.Base[1].(float64)
			if okW && okH && w > 0 && h > 0 {
				t.base = [2]float64{w, h}
			}
		}
		t.slice, t.sliced, t.tiled = sliceOf(side.Slice), side.Slice != nil, side.Tiled
	}
	if len(a.uiTextures) > 4096 {
		clear(a.uiTextures)
	}
	a.uiTextures[key] = t
	return t, nil
}

// sliceOf reads how much of the left, top, right and bottom is kept.
func sliceOf(v any) (out [4]float64) {
	switch x := v.(type) {
	case float64:
		return [4]float64{x, x, x, x}
	case json.Number:
		n, _ := x.Float64()
		return [4]float64{n, n, n, n}
	case []any:
		for i := range out {
			if len(x) == 2 {
				out[i], _ = x[i%2].(float64)
			} else if i < len(x) {
				out[i], _ = x[i].(float64)
			}
		}
	}
	for i := range out {
		out[i] = max(0, out[i])
	}
	return out
}

// tintOf is a control's colour and the alpha that it may have as a fourth part.
func tintOf(c *jsonui.Control, name string) ([3]float64, float64) {
	out, alpha := [3]float64{1, 1, 1}, 1.
	list := c.Numbers(name)
	if len(list) < 3 {
		return out, 1
	}
	copy(out[:], list)
	if len(list) > 3 {
		alpha = max(0, min(1, list[3]))
	}
	return out, alpha
}

// A stamp is how a picture is put down.
type stamp struct {
	tint  [3]float64
	alpha float64
	gray  bool
	// tile repeats the picture along an axis instead of stretching it. It has
	// the size of one of them in pixels of the interface.
	tile [2]float64
	clip image.Rectangle
}

// put draws a part of a picture, in its pixels, into a place.
func (p *painter) put(im *image.NRGBA, x0, y0, x1, y1 float64, to jsonui.Box, s stamp) {
	r := p.area(to)
	in := r.Intersect(s.clip).Intersect(p.im.Rect)
	if in.Empty() || s.alpha <= 0 || !p.spend(in) {
		return
	}
	pick := func(at, from, size int, low, high, tile float64, limit int) int {
		share := (float64(at-from) + .5) / float64(size)
		if tile > 0 {
			share = math.Mod((float64(at-from)+.5)/(tile*p.scale), 1)
		}
		return max(0, min(limit-1, int(math.Floor(low+share*(high-low)))))
	}
	columns := make([]int, in.Dx())
	for i := range columns {
		columns[i] = 4 * pick(in.Min.X+i, r.Min.X, r.Dx(), x0, x1, s.tile[0], im.Rect.Dx())
	}
	plain := s.tint == [3]float64{1, 1, 1} && !s.gray
	for y := in.Min.Y; y < in.Max.Y; y++ {
		from := im.Pix[im.PixOffset(im.Rect.Min.X, im.Rect.Min.Y+pick(y, r.Min.Y, r.Dy(), y0, y1, s.tile[1], im.Rect.Dy())):]
		to := p.im.Pix[p.im.PixOffset(in.Min.X, y):]
		for i, c := range columns {
			t := from[c : c+4 : c+4]
			if t[3] == 0 {
				continue
			}
			ink := [3]uint8{t[0], t[1], t[2]}
			if !plain {
				ink = s.shade(ink)
			}
			if d := to[4*i:]; t[3] == 255 && s.alpha >= 1 {
				d[0], d[1], d[2] = ink[0], ink[1], ink[2]
			} else {
				mix(d, ink, float64(t[3])/255*s.alpha, false)
			}
		}
	}
}

func (s stamp) shade(c [3]uint8) [3]uint8 {
	if s.gray {
		g := uint8(.299*float64(c[0]) + .587*float64(c[1]) + .114*float64(c[2]))
		c = [3]uint8{g, g, g}
	}
	for k := range c {
		c[k] = channel(float64(c[k])*s.tint[k] + .5)
	}
	return c
}

// sliced stretches the middle of a picture and keeps its rim as it is.
func (p *painter) sliced(t *uiTexture, slice [4]float64, x0, y0, x1, y1 float64, to jsonui.Box, s stamp) {
	kx, ky := float64(t.im.Rect.Dx())/t.base[0], float64(t.im.Rect.Dy())/t.base[1]
	cuts := func(low, high, before, behind, at, size float64) (from, place [4]float64) {
		if whole := before + behind; whole > size && whole > 0 {
			before, behind = before*size/whole, behind*size/whole
		}
		return [4]float64{low, low + before, high - behind, high}, [4]float64{at, at + before, at + size - behind, at + size}
	}
	fx, px := cuts(x0, x1, slice[0], slice[2], to.X, to.W)
	fy, py := cuts(y0, y1, slice[1], slice[3], to.Y, to.H)
	for j := range 3 {
		for i := range 3 {
			p.put(t.im, fx[i]*kx, fy[j]*ky, fx[i+1]*kx, fy[j+1]*ky, jsonui.Box{X: px[i], Y: py[j], W: px[i+1] - px[i], H: py[j+1] - py[j]}, s)
		}
	}
}

// picture draws an image as the engine placed it.
func (p *painter) picture(it jsonui.Item) {
	name := it.Text("texture")
	if name == "" || it.Alpha <= 0 {
		return
	}
	t, err := p.a.uiTexture(name)
	if err != nil {
		if p.a.problem("%s: %v", it.Name, err); !it.Flag("allow_debug_missing_texture", true) {
			return
		}
		t = &uiTexture{im: missingPicture, base: [2]float64{2, 2}}
	}
	st := stamp{alpha: it.Alpha, gray: it.Flag("grayscale", false), clip: p.area(it.Clip)}
	tint, alpha := tintOf(it.Control, "color")
	st.tint, st.alpha = tint, st.alpha*alpha
	base := t.base
	if own := it.Numbers("base_size"); len(own) == 2 && own[0] > 0 && own[1] > 0 {
		base = [2]float64{own[0], own[1]}
		t = &uiTexture{im: t.im, base: base, slice: t.slice, sliced: t.sliced, tiled: t.tiled}
	}
	x0, y0, x1, y1 := 0., 0., base[0], base[1]
	if uv := it.Numbers("uv"); len(uv) == 2 {
		x0, y0 = uv[0], uv[1]
	}
	if size := it.Numbers("uv_size"); len(size) == 2 {
		x1, y1 = x0+size[0], y0+size[1]
	}
	slice, sliced := t.slice, t.sliced
	if own := it.Prop("nineslice_size"); own != nil {
		slice, sliced = sliceOf(own), true
	}
	to := it.Box
	w, h := x1-x0, y1-y0
	tiled := it.Prop("tiled")
	if tiled == nil {
		tiled = t.tiled
	}
	along := [2]float64{}
	switch tiled {
	case true:
		along = [2]float64{1, 1}
	case "x":
		along = [2]float64{1, 0}
	case "y":
		along = [2]float64{0, 1}
	}
	switch {
	case w == 0 || h == 0:
		return
	case sliced:
		if ratio, side := it.Number("clip_ratio", 0), it.Text("clip_direction"); ratio > 0 {
			st.clip = st.clip.Intersect(p.area(clipped(to, side, ratio)))
		}
		p.sliced(t, slice, x0, y0, x1, y1, to, st)
		return
	case along != [2]float64{}:
		by := [2]float64{1, 1}
		if own := it.Numbers("tiled_scale"); len(own) == 2 {
			by = [2]float64{own[0], own[1]}
		}
		st.tile = [2]float64{along[0] * math.Abs(w) * by[0], along[1] * math.Abs(h) * by[1]}
	case it.Flag("keep_ratio", true):
		wide, high := to.W/math.Abs(w), to.H/math.Abs(h)
		if it.Flag("fill", false) {
			// It covers all of its place, and what is too much is cut off.
			by := max(wide, high)
			cutX, cutY := (math.Abs(w)-to.W/by)/2*math.Copysign(1, w), (math.Abs(h)-to.H/by)/2*math.Copysign(1, h)
			x0, x1, y0, y1 = x0+cutX, x1-cutX, y0+cutY, y1-cutY
		} else {
			by := min(wide, high)
			to = jsonui.Box{X: to.X + (to.W-math.Abs(w)*by)/2, Y: to.Y + (to.H-math.Abs(h)*by)/2, W: math.Abs(w) * by, H: math.Abs(h) * by}
		}
	}
	if ratio, side := it.Number("clip_ratio", 0), it.Text("clip_direction"); ratio > 0 {
		st.clip = st.clip.Intersect(p.area(clipped(to, side, ratio)))
	}
	kx, ky := float64(t.im.Rect.Dx())/base[0], float64(t.im.Rect.Dy())/base[1]
	p.put(t.im, x0*kx, y0*ky, x1*kx, y1*ky, to, st)
}

// clipped is what is left of a place. The side is where the picture starts, and
// a ratio of 1 leaves nothing.
func clipped(b jsonui.Box, side string, ratio float64) jsonui.Box {
	keep := 1 - min(1, ratio)
	switch side {
	case "right":
		b.X, b.W = b.X+b.W*(1-keep), b.W*keep
	case "up":
		b.H *= keep
	case "down":
		b.Y, b.H = b.Y+b.H*(1-keep), b.H*keep
	case "center":
		b.X, b.Y, b.W, b.H = b.X+b.W*(1-keep)/2, b.Y+b.H*(1-keep)/2, b.W*keep, b.H*keep
	default:
		b.W *= keep
	}
	return b
}

// icon draws a texture of the interface at its own size, or at another one.
func (p *painter) icon(name string, to jsonui.Box, st stamp) bool {
	t, err := p.a.uiTexture(name)
	if err != nil {
		p.a.problem("%v", err)
		return false
	}
	if t.sliced {
		p.sliced(t, t.slice, 0, 0, t.base[0], t.base[1], to, st)
	} else {
		p.put(t.im, 0, 0, float64(t.im.Rect.Dx()), float64(t.im.Rect.Dy()), to, st)
	}
	return true
}

// draw puts a whole screen on the picture.
func (p *painter) draw(screen *jsonui.Screen) {
	for _, it := range screen.Items() {
		if it.Clip.W <= 0 || it.Clip.H <= 0 {
			continue
		}
		switch it.Type {
		case "image":
			p.picture(it)
		case "label":
			p.label(it)
		case "edit_box":
		case "custom":
			if render := renderers[it.Text("renderer")]; render != nil {
				render(p, it)
			} else {
				p.a.problem("%s: nothing here draws a %s", it.Name, it.Text("renderer"))
			}
		}
	}
}
