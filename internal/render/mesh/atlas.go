package mesh

import (
	"cmp"
	"fmt"
	"image"
	"slices"

	"azaleajs/internal/assets"
)

type PlacedSprite struct{ X, Y, Width, Height uint32 }

type Atlas struct {
	Width, Height uint32
	Sprites       map[string]PlacedSprite
}

type StitchError struct{ MaxWidth, MaxHeight uint32 }

func (e *StitchError) Error() string {
	return fmt.Sprintf("Cannot fit sprites into atlas of size %dx%d", e.MaxWidth, e.MaxHeight)
}

type rect struct{ x, y, w, h uint32 }

func (r rect) right() uint32  { return r.x + r.w }
func (r rect) bottom() uint32 { return r.y + r.h }

func (r rect) contains(o rect) bool {
	return r.x <= o.x && r.y <= o.y && r.right() >= o.right() && r.bottom() >= o.bottom()
}

func (r rect) intersects(o rect) bool {
	return !(o.x >= r.right() || o.right() <= r.x || o.y >= r.bottom() || o.bottom() <= r.y)
}

func compareRects(a, b rect) int {
	if c := cmp.Compare(a.x, b.x); c != 0 {
		return c
	}
	if c := cmp.Compare(a.y, b.y); c != 0 {
		return c
	}
	if c := cmp.Compare(a.w, b.w); c != 0 {
		return c
	}
	return cmp.Compare(a.h, b.h)
}

func splitAndPrune(free []rect, used rect) []rect {
	next := make([]rect, 0, len(free)+4)
	for _, fr := range free {
		if !fr.intersects(used) {
			next = append(next, fr)
			continue
		}
		if used.x > fr.x {
			next = append(next, rect{fr.x, fr.y, used.x - fr.x, fr.h})
		}
		if used.right() < fr.right() {
			next = append(next, rect{used.right(), fr.y, fr.right() - used.right(), fr.h})
		}
		if used.y > fr.y {
			next = append(next, rect{fr.x, fr.y, fr.w, used.y - fr.y})
		}
		if used.bottom() < fr.bottom() {
			next = append(next, rect{fr.x, used.bottom(), fr.w, fr.bottom() - used.bottom()})
		}
	}
	next = slices.DeleteFunc(next, func(r rect) bool { return r.w == 0 || r.h == 0 })
	slices.SortFunc(next, compareRects)
	next = slices.Compact(next)

	pruned := make([]rect, 0, len(next))
outer:
	for i, candidate := range next {
		for j, other := range next {
			if i != j && other.contains(candidate) {
				continue outer
			}
		}
		pruned = append(pruned, candidate)
	}
	return pruned
}

func choosePosition(free []rect, w, h uint32) (rect, bool) {
	var best rect
	var bestShort, bestLong int64
	found := false
	for _, fr := range free {
		if w > fr.w || h > fr.h {
			continue
		}
		dw, dh := int64(fr.w)-int64(w), int64(fr.h)-int64(h)
		short, long := min(dw, dh), max(dw, dh)
		cand := rect{fr.x, fr.y, w, h}
		if !found || short < bestShort || (short == bestShort && (long < bestLong ||
			(long == bestLong && (cand.y < best.y || (cand.y == best.y && cand.x < best.x))))) {
			best, bestShort, bestLong, found = cand, short, long, true
		}
	}
	return best, found
}

type namedSize struct {
	name string
	w, h uint32
}

func StitchSprites(textures map[string]assets.TextureEntry, maxWidth, maxHeight uint32) (Atlas, error) {
	if len(textures) == 0 {
		return Atlas{Sprites: map[string]PlacedSprite{}}, nil
	}
	list := make([]namedSize, 0, len(textures))
	for name, entry := range textures {
		w, h := entry.Size()
		if w == 0 || h == 0 || w > maxWidth || h > maxHeight {
			return Atlas{}, &StitchError{maxWidth, maxHeight}
		}
		list = append(list, namedSize{name, w, h})
	}
	// Rust sorts a HashMap's entries, so equal sizes land in arbitrary order; the name makes it repeatable.
	slices.SortFunc(list, func(a, b namedSize) int {
		if c := cmp.Compare(uint64(b.w)*uint64(b.h), uint64(a.w)*uint64(a.h)); c != 0 {
			return c
		}
		if c := cmp.Compare(b.h, a.h); c != 0 {
			return c
		}
		if c := cmp.Compare(b.w, a.w); c != 0 {
			return c
		}
		return cmp.Compare(a.name, b.name)
	})

	free := []rect{{0, 0, maxWidth, maxHeight}}
	placed := make(map[string]PlacedSprite, len(list))
	var usedRight, usedBottom uint32
	for _, sprite := range list {
		at, ok := choosePosition(free, sprite.w, sprite.h)
		if !ok {
			return Atlas{}, &StitchError{maxWidth, maxHeight}
		}
		placed[sprite.name] = PlacedSprite{X: at.x, Y: at.y, Width: at.w, Height: at.h}
		usedRight = max(usedRight, at.right())
		usedBottom = max(usedBottom, at.bottom())
		free = splitAndPrune(free, at)
	}
	return Atlas{Width: usedRight, Height: usedBottom, Sprites: placed}, nil
}

func InitialAtlasImage(atlas Atlas, textures map[string]assets.TextureEntry) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, int(atlas.Width), int(atlas.Height)))
	for name, placed := range atlas.Sprites {
		tex, ok := textures[name]
		if !ok || tex.Data == nil {
			continue
		}
		copyFrame(out, placed, tex.Data, 0, 0)
	}
	return out
}

func copyFrame(dst *image.NRGBA, placed PlacedSprite, src *image.NRGBA, fx, fy uint32) {
	bounds := src.Bounds()
	w := min(int(placed.Width), bounds.Dx()-int(fx))
	h := min(int(placed.Height), bounds.Dy()-int(fy))
	if w <= 0 || h <= 0 {
		return
	}
	for y := range h {
		from := src.PixOffset(bounds.Min.X+int(fx), bounds.Min.Y+int(fy)+y)
		to := dst.PixOffset(int(placed.X), int(placed.Y)+y)
		copy(dst.Pix[to:to+w*4], src.Pix[from:from+w*4])
	}
}

func framePixels(src *image.NRGBA, fx, fy, w, h uint32) []byte {
	out := make([]byte, int(w)*int(h)*4)
	bounds := src.Bounds()
	cw := min(int(w), bounds.Dx()-int(fx))
	ch := min(int(h), bounds.Dy()-int(fy))
	if cw <= 0 || ch <= 0 {
		return out
	}
	for y := range ch {
		from := src.PixOffset(bounds.Min.X+int(fx), bounds.Min.Y+int(fy)+y)
		copy(out[y*int(w)*4:y*int(w)*4+cw*4], src.Pix[from:from+cw*4])
	}
	return out
}
