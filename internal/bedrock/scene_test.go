package bedrock

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// picture saves a frame for a person to look at, when BEDROCK_PICTURES names a folder.
func picture(t *testing.T, name string, im image.Image) {
	t.Helper()
	dir := os.Getenv("BEDROCK_PICTURES")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, im); err != nil {
		t.Fatal(err)
	}
}

func drawn(w, h int, at func(x, y int) color.NRGBA) *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			im.SetNRGBA(x, y, at(x, y))
		}
	}
	return im
}

func opaque(c uint32) color.NRGBA { return color.NRGBA{uint8(c >> 16), uint8(c >> 8), uint8(c), 255} }

// lettered is a tile with a letter on it and a white mark at its top left.
func lettered(letter string, back uint32) []byte {
	ink := loadAssets(nil).textImage(letter, 0xffffff, 0, 0).im
	return pngBytes(drawn(16, 16, func(x, y int) color.NRGBA {
		if x < 3 && y < 3 {
			return opaque(0xffffff)
		}
		if p := image.Pt(x-4, y-3); p.In(ink.Rect) && ink.NRGBAAt(p.X, p.Y).A > 0 {
			return opaque(0x101010)
		}
		if x == 0 || y == 0 || x == 15 || y == 15 {
			return opaque(back >> 1 & 0x7f7f7f)
		}
		return opaque(back)
	}))
}

// grain is a tile of one colour with some noise.
func grain(c uint32, strength int) []byte {
	return pngBytes(drawn(16, 16, func(x, y int) color.NRGBA {
		h := uint32(x*374761393 + y*668265263)
		h = (h ^ h>>13) * 1274126177
		d := int(h>>16&15)*strength/15 - strength/2
		out := opaque(c)
		for _, p := range []*uint8{&out.R, &out.G, &out.B} {
			*p = uint8(max(0, min(255, int(*p)+d)))
		}
		return out
	}))
}

// land makes chunks of air around the origin.
func land(s *session, chunks int32) {
	for x := -chunks; x < chunks; x++ {
		for z := -chunks; z < chunks; z++ {
			s.columns[protocol.ChunkPos{x, z}] = new(column)
		}
	}
}

func put(t testing.TB, s *session, x, y, z int, name string, props map[string]any) {
	t.Helper()
	raw, ok := s.registered.network(name, full(name, props), s.hashed)
	if !ok {
		t.Fatalf("no state %s", stateName(name, props))
	}
	s.update(protocol.BlockPos{int32(x), int32(y), int32(z)}, raw)
}

// full adds the properties that a test does not care about.
func full(name string, props map[string]any) map[string]any {
	out := map[string]any{}
	if def, ok := defaultProperties(name); ok {
		for k, v := range def {
			out[k] = v
		}
	}
	for k, v := range props {
		out[k] = v
	}
	return out
}

func fillBlocks(t testing.TB, s *session, from, to [3]int, name string, props map[string]any) {
	t.Helper()
	for x := from[0]; x <= to[0]; x++ {
		for y := from[1]; y <= to[1]; y++ {
			for z := from[2]; z <= to[2]; z++ {
				put(t, s, x, y, z, name, props)
			}
		}
	}
}

func terrainPack(tiles map[string][]byte, blocks string, files map[string][]byte) map[string][]byte {
	out := map[string][]byte{"blocks.json": []byte(blocks)}
	data := ""
	for name, tile := range tiles {
		out["textures/blocks/"+name+".png"] = tile
		if data != "" {
			data += ","
		}
		data += fmt.Sprintf(`%q:{"textures":"textures/blocks/%s"}`, name, name)
	}
	out["textures/terrain_texture.json"] = []byte(`{"texture_data":{` + data + `}}`)
	for name, file := range files {
		out[name] = file
	}
	return out
}

// renderAtSize looks from one place at another.
func (s *session) renderAtSize(eye, target vec, w, h int) (*image.RGBA, camera) {
	s.freeCamera = lookAt(eye, target)
	s.hideBody = true
	return s.render(w, h, defaults), s.viewFor(w, h, defaults)
}

// maskOf is who owns each pixel of the same view.
func (s *session) maskOf(w, h int) []uint32 {
	cam := s.viewFor(w, h, defaults)
	f := newFrame(w, h, cam, s.skyNow(cam.eye, defaults.Sky))
	light := s.lightingNow(cam.eye)
	s.drawTerrain(f, light, defaults)
	s.drawActors(f, light, defaults, sortedActorIDs(s.actors))
	return f.mask
}

func rawStrings(list ...string) []json.RawMessage {
	out := make([]json.RawMessage, len(list))
	for i, text := range list {
		out[i], _ = json.Marshal(text)
	}
	return out
}
