package bedrock

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// A generated pack exercises locators, poly meshes, TGA textures, tints,
// uv_anim, alpha blending, animation events and eased blends. Two variants
// with different identifiers catch hardcoded names.
type gadgetVariant struct {
	name, locator, tip string
	tga                bool
	hurt               string
	pitchHz            float64
}

var gadgetVariants = []gadgetVariant{
	{name: "gadget", locator: "muzzle", tip: "tip", tga: true, hurt: `"is_hurt_color":{"r":0,"g":1,"b":0,"a":0.5},`, pitchHz: 440},
	{name: "widget", locator: "nozzle", tip: "crown", tga: false, hurt: `"is_hurt_color":{},`, pitchHz: 660},
}

// Box UV region blue, the same region shifted down half the texture yellow,
// and the poly region translucent green over translucent red.
func gadgetTexture() *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, 64, 32))
	for y := range 32 {
		for x := range 64 {
			c := color.NRGBA{0, 0, 255, 255}
			switch {
			case x >= 32 && y < 16:
				c = color.NRGBA{0, 255, 0, 128}
			case x >= 32:
				c = color.NRGBA{255, 0, 0, 128}
			case y >= 16:
				c = color.NRGBA{255, 255, 0, 255}
			}
			im.SetNRGBA(x, y, c)
		}
	}
	return im
}

func encodeTGA(im *image.NRGBA, bits int, rle, topDown, rightToLeft bool) []byte {
	w, h := im.Rect.Dx(), im.Rect.Dy()
	gray := bits == 8 || bits == 16
	kind := byte(2)
	if gray {
		kind = 3
	}
	if rle {
		kind += 8
	}
	header := make([]byte, tgaHeader+3)
	header[0] = 3
	header[2] = kind
	binary.LittleEndian.PutUint16(header[12:], uint16(w))
	binary.LittleEndian.PutUint16(header[14:], uint16(h))
	header[16] = byte(bits)
	if topDown {
		header[17] |= 0x20
	}
	if rightToLeft {
		header[17] |= 0x10
	}
	var pixels [][]byte
	for y := range h {
		row := y
		if !topDown {
			row = h - 1 - y
		}
		for x := range w {
			col := x
			if rightToLeft {
				col = w - 1 - x
			}
			c := im.NRGBAAt(col, row)
			switch bits {
			case 8:
				pixels = append(pixels, []byte{c.R})
			case 16:
				pixels = append(pixels, []byte{c.R, c.A})
			case 24:
				pixels = append(pixels, []byte{c.B, c.G, c.R})
			default:
				pixels = append(pixels, []byte{c.B, c.G, c.R, c.A})
			}
		}
	}
	out := append([]byte(nil), header...)
	if !rle {
		for _, p := range pixels {
			out = append(out, p...)
		}
		return out
	}
	for i := 0; i < len(pixels); {
		run := 1
		for i+run < len(pixels) && run < 128 && bytes.Equal(pixels[i+run], pixels[i]) {
			run++
		}
		if run > 1 {
			out = append(out, byte(0x80|(run-1)))
			out = append(out, pixels[i]...)
			i += run
			continue
		}
		raw := 1
		for i+raw < len(pixels) && raw < 128 && (i+raw+1 >= len(pixels) || !bytes.Equal(pixels[i+raw], pixels[i+raw+1])) {
			raw++
		}
		out = append(out, byte(raw-1))
		for _, p := range pixels[i : i+raw] {
			out = append(out, p...)
		}
		i += raw
	}
	return out
}

func pngBytes(im image.Image) []byte {
	var b bytes.Buffer
	png.Encode(&b, im)
	return b.Bytes()
}

func gadgetFiles(v gadgetVariant) map[string][]byte {
	n := v.name
	files := map[string][]byte{
		"entity/" + n + ".entity.json": []byte(fmt.Sprintf(`{"format_version":"1.10.0","minecraft:client_entity":{"description":{
			"identifier":"azaleajs:%[1]s",
			"materials":{"default":"entity_alphatest","glass":"entity_alphablend"},
			"textures":{"default":"textures/entity/%[1]s"},
			"geometry":{"default":"geometry.azaleajs.%[1]s"},
			"animations":{"pulse":"animation.azaleajs.%[1]s.pulse","state":"controller.animation.azaleajs.%[1]s"},
			"particle_effects":{"spark":"azaleajs:%[1]s_spark"},
			"sound_effects":{"chirp":"mob.%[1]s.chirp"},
			"scripts":{"animate":["state"]},
			"render_controllers":["controller.render.azaleajs.%[1]s"]}}}`, n)),
		"models/entity/" + n + ".geo.json": []byte(fmt.Sprintf(`{"format_version":"1.12.0","minecraft:geometry":[{
			"description":{"identifier":"geometry.azaleajs.%[1]s","texture_width":64,"texture_height":32},
			"bones":[
				{"name":"base","pivot":[0,0,0],"cubes":[{"origin":[-4,0,-4],"size":[8,8,8],"uv":[0,0]}],
				 "locators":{"%[2]s":[0,4,-6]}},
				{"name":"fin","parent":"base","pivot":[0,8,0],
				 "locators":{"%[3]s":{"offset":[0,16,0],"rotation":[0,90,0]}},
				 "poly_mesh":{"normalized_uvs":true,
					"positions":[[-4,8,0],[4,8,0],[4,16,0],[-4,16,0],[0,16,0],[2,20,0],[-2,20,0]],
					"normals":[[0,0,-1]],
					"uvs":[[0.5,0],[1,0],[1,1],[0.5,1]],
					"polys":[[[0,0,0],[1,0,1],[2,0,2],[3,0,3]],[[4,0,0],[5,0,1],[6,0,2]]]}}]}]}`, n, v.locator, v.tip)),
		"render_controllers/" + n + ".render_controllers.json": []byte(fmt.Sprintf(`{"format_version":"1.8.0","render_controllers":{
			"controller.render.azaleajs.%[1]s":{
				"geometry":"Geometry.default","textures":["Texture.default"],
				"materials":[{"*":"Material.default"},{"fin":"Material.glass"}],
				"color":{"r":1,"g":1,"b":"q.skin_id == 1 ? 0.5 : 1","a":1},
				"overlay_color":{"r":1,"g":1,"b":1,"a":"q.mark_variant * 0.5"},
				%[2]s"on_fire_color":{"r":1,"g":0.5,"b":0,"a":"q.is_on_fire * 0.5"},
				"uv_anim":{"offset":[0,"q.skin_id == 2 ? 0.5 : 0"],"scale":[1,1]}}}}`, n, v.hurt)),
		"animations/" + n + ".animation.json": []byte(fmt.Sprintf(`{"format_version":"1.8.0","animations":{
			"animation.azaleajs.%[1]s.pulse":{"loop":true,"animation_length":1,
				"bones":{"fin":{"rotation":[0,0,"q.anim_time * 90"]}},
				"timeline":{"0.0":"v.pulses = v.pulses + 1;","0.5":["v.half = q.anim_time;","v.halves = v.halves + 1;"]},
				"particle_effects":{"0.25":{"effect":"spark","locator":"%[2]s","pre_effect_script":"v.size = q.variant * 0.2;"},"0.75":[{"effect":"missing"}]},
				"sound_effects":{"0.5":{"effect":"chirp"}}}}}`, n, v.locator)),
		"animation_controllers/" + n + ".animation_controllers.json": []byte(fmt.Sprintf(`{"format_version":"1.10.0","animation_controllers":{
			"controller.animation.azaleajs.%[1]s":{"initial_state":"idle","states":{
				"idle":{"transitions":[{"active":"q.variant == 1"}]},
				"active":{"animations":["pulse"],"transitions":[{"idle":"q.variant == 0"}],
					"blend_transition":{"0.0":1,"0.2":0.25,"0.4":0}}}}}}`, n)),
		"particles/" + n + "_spark.json": []byte(fmt.Sprintf(`{"format_version":"1.10.0","particle_effect":{
			"description":{"identifier":"azaleajs:%[1]s_spark"},
			"components":{"minecraft:emitter_rate_instant":{"num_particles":4},"minecraft:particle_lifetime_expression":{"max_lifetime":1},
				"minecraft:emitter_local_space":{"position":true},
				"minecraft:particle_appearance_billboard":{"size":["v.size","v.size"]}}}}`, n)),
	}
	files["sounds/sound_definitions.json"] = []byte(fmt.Sprintf(`{"format_version":"1.20.20","sound_definitions":{
		"mob.%[1]s.chirp":{"category":"neutral","sounds":[{"name":"sounds/mob/%[1]s/chirp","volume":0.8},{"name":"sounds/mob/%[1]s/missing","weight":0}]}}}`, n))
	files["sounds/mob/"+n+"/chirp.wav"] = toneWAV(v.pitchHz, .25, 22050, 16, 2)
	if v.tga {
		files["textures/entity/"+n+".tga"] = encodeTGA(gadgetTexture(), 32, true, false, false)
	} else {
		files["textures/entity/"+n+".png"] = pngBytes(gadgetTexture())
	}
	return files
}

func gadgetSession(t *testing.T, v gadgetVariant) *session {
	t.Helper()
	s := newReplaySession([]layer{{name: v.name, files: gadgetFiles(v)}})
	s.hideBody = true
	for _, p := range s.assets.problems {
		t.Error(p)
	}
	return s
}

func TestTGADecodesEveryLayout(t *testing.T) {
	src := gadgetTexture()
	for _, bits := range []int{24, 32, 8, 16} {
		for _, rle := range []bool{false, true} {
			for _, topDown := range []bool{false, true} {
				for _, rtl := range []bool{false, true} {
					im, err := decodeTGA(encodeTGA(src, bits, rle, topDown, rtl))
					if err != nil {
						t.Fatal(bits, rle, topDown, rtl, err)
					}
					for _, p := range []image.Point{{0, 0}, {40, 3}, {40, 20}, {5, 20}, {63, 31}} {
						want := src.NRGBAAt(p.X, p.Y)
						switch bits {
						case 24:
							want.A = 255
						case 8:
							want = color.NRGBA{want.R, want.R, want.R, 255}
						case 16:
							want = color.NRGBA{want.R, want.R, want.R, want.A}
						}
						if got := im.NRGBAAt(p.X, p.Y); got != want {
							t.Fatalf("%d-bit rle=%t topDown=%t rtl=%t at %v: %v, want %v", bits, rle, topDown, rtl, p, got, want)
						}
					}
				}
			}
		}
	}
	// Colour-mapped: the four texture colours as a 32-bit palette with an
	// index offset, raw and run-length encoded.
	colors := []color.NRGBA{}
	index := map[color.NRGBA]byte{}
	for i := 0; i < len(src.Pix); i += 4 {
		c := color.NRGBA{src.Pix[i], src.Pix[i+1], src.Pix[i+2], src.Pix[i+3]}
		if _, ok := index[c]; !ok {
			index[c] = byte(len(colors) + 3)
			colors = append(colors, c)
		}
	}
	for _, rle := range []bool{false, true} {
		gray := image.NewNRGBA(src.Rect)
		for i := 0; i < len(src.Pix); i += 4 {
			k := index[color.NRGBA{src.Pix[i], src.Pix[i+1], src.Pix[i+2], src.Pix[i+3]}]
			gray.Pix[i], gray.Pix[i+3] = k, 255
		}
		data := encodeTGA(gray, 8, rle, true, false)
		data[1], data[2] = 1, 1
		if rle {
			data[2] = 9
		}
		binary.LittleEndian.PutUint16(data[3:], 3)
		binary.LittleEndian.PutUint16(data[5:], uint16(len(colors)))
		data[7] = 32
		var palette []byte
		for _, c := range colors {
			palette = append(palette, c.B, c.G, c.R, c.A)
		}
		data = append(data[:tgaHeader+3:tgaHeader+3], append(palette, data[tgaHeader+3:]...)...)
		im, err := decodeTGA(data)
		if err != nil {
			t.Fatal("colour-mapped", rle, err)
		}
		if !bytes.Equal(im.Pix, src.Pix) {
			t.Fatal("colour-mapped pixels differ", rle)
		}
	}
	good := encodeTGA(src, 32, true, false, false)
	mapped := encodeTGA(src, 8, false, false, false)
	mapped[2] = 1
	wide := append([]byte(nil), good...)
	binary.LittleEndian.PutUint16(wide[12:], 4096)
	for name, data := range map[string][]byte{
		"short header":     good[:10],
		"bad colour map":   mapped,
		"truncated run":    good[:len(good)-3],
		"out of range":     wide,
		"truncated pixels": encodeTGA(src, 24, false, false, false)[:200],
	} {
		if _, err := decodeTGA(data); err == nil || !strings.Contains(err.Error(), "tga:") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The highest pack providing a texture wins whatever its format; within a
// pack PNG beats TGA.
func TestTGAPackPrecedence(t *testing.T) {
	red := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	blue := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	for i := 0; i < len(red.Pix); i += 4 {
		copy(red.Pix[i:], []byte{255, 0, 0, 255})
		copy(blue.Pix[i:], []byte{0, 0, 255, 255})
	}
	high := layer{name: "high", files: map[string][]byte{"textures/entity/a.tga": encodeTGA(blue, 24, false, false, false),
		"textures/entity/b.png": pngBytes(blue), "textures/entity/b.tga": encodeTGA(red, 24, false, false, false)}}
	low := layer{name: "low", files: map[string][]byte{"textures/entity/a.png": pngBytes(red)}}
	a := loadAssets([]layer{high, low})
	for _, ref := range []string{"textures/entity/a", "textures/entity/b"} {
		im, err := a.texture(ref)
		if err != nil {
			t.Fatal(err)
		}
		if c := im.NRGBAAt(0, 0); c != (color.NRGBA{0, 0, 255, 255}) {
			t.Errorf("%s resolved to %v", ref, c)
		}
	}
	if file, _ := a.packFile("textures/entity/a", ".png", ".tga"); a.origin[file] != "high" {
		t.Error("texture source", file, a.origin[file])
	}
}

func TestLocatorsFollowBonesFromTwoAngles(t *testing.T) {
	for _, v := range gadgetVariants {
		s := gadgetSession(t, v)
		a := spawnActor(s, 1, "azaleajs:"+v.name, vec{.5, 0, .5}, 180)
		stepTicks(s, 1)
		if a.Model == nil || a.Model.Fallback != "" {
			t.Fatal(v.name, a.Model)
		}
		// Facing north the front is -Z; facing west (yaw 90) it is -X.
		if got := a.Model.Landmarks[v.locator]; !near(got, vec{.5, .25, .5 - 6./16}, 1e-4) {
			t.Fatal(v.name, "locator facing north", got)
		}
		if got := a.Model.Landmarks[v.tip]; !near(got, vec{.5, 1, .5}, 1e-4) {
			t.Fatal(v.name, "fin locator at rest", got)
		}
		// Facing north, a plain locator faces -Z; the fin locator is turned
		// a quarter about Y, so it faces along X.
		if got := a.Model.Facing[v.locator]; !near(got, vec{0, 0, -1}, 1e-4) {
			t.Fatal(v.name, "locator facing", got)
		}
		if got := a.Model.Facing[v.tip]; math.Abs(float64(got[0])) < .999 || math.Abs(float64(got[2])) > 1e-3 {
			t.Fatal(v.name, "rotated locator facing", got)
		}
		a.Yaw = 90
		a.placed = false
		stepTicks(s, 1)
		if got := a.Model.Landmarks[v.locator]; !near(got, vec{.5 - 6./16, .25, .5}, 1e-4) {
			t.Fatal(v.name, "locator facing west", got)
		}
		// The pulse turns the fin about its pivot: the fin locator swings
		// around it and keeps its distance.
		a.Variant = 1
		stepTicks(s, 11)
		pivot, tip := a.Model.Landmarks["fin"], a.Model.Landmarks[v.tip]
		if d := tip.Sub(pivot); math.Abs(float64(d.Len())-.5) > 1e-4 || math.Abs(float64(d[1])-.5*math.Cos(math.Pi/4)) > 1e-3 {
			t.Fatal(v.name, "animated fin locator", pivot, tip)
		}
	}
}

func TestPolyMeshQuadsTrianglesAndValidation(t *testing.T) {
	s := gadgetSession(t, gadgetVariants[0])
	g := s.assets.geometries["geometry.azaleajs.gadget"]
	fin := g.bones[g.index["fin"]]
	if len(fin.polys) != 2 || fin.polys[1].corners[3] != fin.polys[1].corners[2] {
		t.Fatal("poly mesh", len(fin.polys))
	}
	// V runs down from the top of the texture, as for cube UVs.
	if fin.polys[0].uv[0] != [2]float64{32, 32} || fin.polys[0].uv[2] != [2]float64{64, 0} {
		t.Fatal("poly uv", fin.polys[0].uv)
	}
	for name, mesh := range map[string]string{
		"index past":   `{"positions":[[0,0,0]],"polys":[[[0,0,0],[1,0,0],[0,0,0]]]}`,
		"two vertices": `{"positions":[[0,0,0],[1,0,0]],"polys":[[[0,0,0],[1,0,0]]]}`,
		"unknown list": `{"positions":[[0,0,0]],"polys":"fan_list"}`,
	} {
		geo := `{"format_version":"1.12.0","minecraft:geometry":[{"description":{"identifier":"geometry.bad"},"bones":[{"name":"b","poly_mesh":` + mesh + `}]}]}`
		if err := (&assets{geometries: map[string]*geometry{}}).parseGeometry([]byte(geo)); err == nil || !strings.Contains(err.Error(), "poly_mesh") {
			t.Error(name, err)
		}
	}
	clash := `{"format_version":"1.12.0","minecraft:geometry":[{"description":{"identifier":"geometry.bad"},"bones":[{"name":"b","locators":{"b":[0,0,0]}}]}]}`
	if err := (&assets{geometries: map[string]*geometry{}}).parseGeometry([]byte(clash)); err == nil || !strings.Contains(err.Error(), "locator") {
		t.Error("locator clash", err)
	}
	list := `{"format_version":"1.12.0","minecraft:geometry":[{"description":{"identifier":"geometry.tris"},"bones":[{"name":"b","poly_mesh":{"positions":[[0,0,0],[1,0,0],[0,1,0],[0,0,0],[1,0,0],[0,1,0],[5,5,5]],"uvs":[[0,0],[1,0],[0,1],[0,0],[1,0],[0,1],[0,0]],"polys":"tri_list"}}]}]}`
	a := &assets{geometries: map[string]*geometry{}}
	if err := a.parseGeometry([]byte(list)); err != nil || len(a.geometries["geometry.tris"].bones[0].polys) != 2 {
		t.Fatal("tri_list", err)
	}
}

func renderAt(s *session, eye, target vec) (*image.RGBA, camera) {
	s.freeCamera = lookAt(eye, target)
	e, yaw, pitch := s.eye()
	return s.render(320, 180, defaults), newCamera(e, yaw, pitch, 320, 180, defaults.FOV)
}

func TestTintsUVAnimAndAlphaBlend(t *testing.T) {
	for _, v := range gadgetVariants {
		s := gadgetSession(t, v)
		a := spawnActor(s, 1, "azaleajs:"+v.name, vec{.5, 0, .5}, 180)
		stepTicks(s, 1)
		front := vec{.5, .25, .25}
		faceColor := func() [3]int {
			stepTicks(s, 1)
			im, cam := renderAt(s, vec{.5, .25, -1.5}, front)
			return sample(im, front, cam)
		}
		plain := faceColor()
		if dominant(plain) != "blue" {
			t.Fatal(v.name, "untinted face", plain)
		}
		a.Skin = 1
		if c := faceColor(); math.Abs(float64(c[2])-float64(plain[2])/2) > 3 || c[0] != plain[0] {
			t.Fatal(v.name, "color multiplies", c, plain)
		}
		a.Skin = 2
		if c := faceColor(); dominant(c) != "yellow" {
			t.Fatal(v.name, "uv_anim shifts the texture half its height", c)
		}
		a.Skin, a.MarkVariant = 0, 1
		if c := faceColor(); c[0] < 100 || c[2] < plain[2] {
			t.Fatal(v.name, "overlay mixes toward white", c)
		}
		quads := len(a.posed.quads)
		a.MarkVariant = 0
		a.flags = 1 << protocol.EntityDataFlagOnFire
		if c := faceColor(); c[0] < 100 || c[1] < 40 || c[0] < c[1] {
			t.Fatal(v.name, "on_fire_color mixes toward orange", c)
		}
		a.flags = 0
		a.hurtUntil = s.tick + 1 + hurtTicks
		hurt := faceColor()
		if v.name == "gadget" && (hurt[1] < 100 || hurt[0] > 10) || v.name == "widget" && hurt != plain {
			t.Fatal(v.name, "is_hurt_color", hurt, plain)
		}
		stepTicks(s, hurtTicks)
		if c := faceColor(); c != plain {
			t.Fatal(v.name, "hurt flash did not end", c)
		}
		stepTicks(s, 1)
		if len(a.posed.quads) != quads {
			t.Fatal("tint changed geometry")
		}

		// The fin is translucent: its blue channel is the sky's scaled by
		// 1 - alpha. V=0 is the texture's bottom edge, so the fin's lower half
		// shows the texture's red bottom and its upper half the green top.
		center, top, bottom, tri := vec{.5, .75, .5}, vec{.5, .95, .5}, vec{.5, .55, .5}, vec{.5, 18.5 / 16, .5}
		eye := vec{.5, .75, -1.5}
		im, cam := renderAt(s, eye, center)
		delete(s.actors, 1)
		bg, _ := renderAt(s, eye, center)
		s.actors[1] = a
		alpha := 128. / 255
		for _, p := range []vec{top, bottom, tri} {
			got, sky := sample(im, p, cam), sample(bg, p, cam)
			if math.Abs(float64(got[2])-float64(sky[2])*(1-alpha)) > 3 {
				t.Fatal(v.name, "blend at", p, got, sky)
			}
		}
		if up, down, sky := sample(im, top, cam), sample(im, bottom, cam), sample(bg, top, cam); up[1] < sky[1]/2+40 || down[0] < sky[0]/2+40 || up[0] > down[0] {
			t.Fatal(v.name, "poly uv orientation", up, down, sky)
		}
		blended := 0
		for _, q := range a.posed.quads {
			if q.blend {
				blended++
			}
		}
		if blended != 2 {
			t.Fatal(v.name, "entity_alphablend applies to the fin's two polys", blended)
		}
	}
}

func eventNames(events []firedEvent) []string {
	var out []string
	for _, e := range events {
		out = append(out, e.Kind+":"+e.Name)
	}
	return out
}

func TestAnimationEventsAndEasedBlend(t *testing.T) {
	for _, v := range gadgetVariants {
		run := func() (*session, *actor, *actor) {
			s := gadgetSession(t, v)
			a := spawnActor(s, 1, "azaleajs:"+v.name, vec{.5, 0, .5}, 180)
			b := spawnActor(s, 2, "azaleajs:"+v.name, vec{4.5, 0, .5}, 180)
			a.Variant = 1
			return s, a, b
		}
		s, a, b := run()
		particle, sound := "azaleajs:"+v.name+"_spark", "mob."+v.name+".chirp"
		stepTicks(s, 1)
		if got := eventNames(a.Model.Events); !reflect.DeepEqual(got, []string{"timeline:"}) || a.animator.vars["pulses"].n != 1 {
			t.Fatal(v.name, "start of pulse", got, a.animator.vars)
		}
		stepTicks(s, 5)
		events := a.Model.Events
		if last := events[len(events)-1]; last.Kind != "particle" || last.Name != particle || last.Time != .25 {
			t.Fatal(v.name, "particle at 0.25 s", events)
		}
		if len(s.active) != 1 || s.active[0].name != particle || !near(s.active[0].origin, a.Model.Landmarks[v.locator], 1e-5) {
			t.Fatal(v.name, "particle emitted at the locator", s.active)
		}
		// pre_effect_script wrote the emitter's variable, not the actor's,
		// and the particle's size expression reads it.
		em := s.active[0]
		if em.vars["size"].n != .2 || a.animator.vars["size"].n != 0 {
			t.Fatal(v.name, "pre_effect_script scope", em.vars, a.animator.vars)
		}
		if size := em.program.billboard.size[0].number(em.particles[0].scope(s, em)); size != .2 {
			t.Fatal(v.name, "particle reads emitter variable", size)
		}
		// Bound in local space: the emitter follows the locator as the actor moves.
		a.Position = a.Position.Add(vec{1, 0, 0})
		a.placed = false
		stepTicks(s, 1)
		if !near(s.active[0].origin, a.Model.Landmarks[v.locator], 1e-5) || s.active[0].origin[0] < 1 {
			t.Fatal(v.name, "bound emitter did not follow", s.active[0].origin, a.Model.Landmarks[v.locator])
		}
		a.Position = a.Position.Sub(vec{1, 0, 0})
		a.placed = false
		stepTicks(s, 4)
		if got := eventNames(a.Model.Events)[2:]; !reflect.DeepEqual(got, []string{"timeline:", "sound:" + sound}) {
			t.Fatal(v.name, "events at 0.5 s", got)
		}
		if e := a.Model.Events[len(a.Model.Events)-1]; e.File != "sounds/mob/"+v.name+"/chirp" || !e.Present || !e.Played {
			t.Fatal(v.name, "sound resolved through sound_definitions.json and played", e)
		}
		// The definition's volume reaches the mixer, and the tone's pitch is
		// the variant's own.
		if s.audio.played != 1 || len(s.audio.voices) != 1 || s.audio.peak < .5 || s.audio.peak > .8 {
			t.Fatal(v.name, "mixer after the chirp", s.audio.state())
		}
		if hz := dominantHz(s.audio.voices[0].samples); math.Abs(hz-v.pitchHz) > 15 {
			t.Fatal(v.name, "chirp frequency", hz)
		}
		if a.animator.vars["half"].n != .5 || a.animator.vars["halves"].n != 1 {
			t.Fatal(v.name, "timeline reads the event time", a.animator.vars)
		}
		stepTicks(s, 5)
		if !strings.Contains(strings.Join(a.Model.Problems, ";"), "particle effect missing is not defined") {
			t.Fatal(v.name, "unknown effect alias", a.Model.Problems)
		}
		stepTicks(s, 5)
		if a.animator.vars["pulses"].n != 2 || a.animator.vars["halves"].n != 1 {
			t.Fatal(v.name, "loop restarts the timeline", a.animator.vars)
		}
		if len(b.Model.Events) != 0 || b.animator.vars["pulses"].n != 0 {
			t.Fatal(v.name, "idle actor fired events", b.Model.Events)
		}

		// Eased exit: the outgoing weight follows the 1 -> 0.25 -> 0 curve
		// rather than a linear fade over 0.4 s.
		fired := len(a.animator.fired)
		a.Variant = 0
		for _, want := range []float64{.8125, .625, .4375, .25, .1875} {
			stepTicks(s, 1)
			if c := state(a, "state"); c.State != "idle" || c.Blending != "active" {
				t.Fatal(v.name, c)
			}
			if len(a.Model.Animations) != 1 || math.Abs(a.Model.Animations[0].Weight-want) > 1e-3 {
				t.Fatal(v.name, "eased blend weight", a.Model.Animations, want)
			}
		}
		stepTicks(s, 4)
		if c := state(a, "state"); c.Blending != "" || len(a.Model.Animations) != 0 || len(a.animator.fired) != fired {
			t.Fatal(v.name, "blend finished without firing events", c, a.Model.Animations)
		}

		// Same inputs, same events and particles.
		emitters := func(s *session) []string {
			var out []string
			for _, e := range s.active {
				row := fmt.Sprint(e.name, e.start, e.origin, e.vars)
				for _, x := range e.particles {
					row += fmt.Sprint(x.position, x.velocity, x.vars)
				}
				out = append(out, row)
			}
			return out
		}
		again, a2, _ := run()
		stepTicks(again, 30)
		s2, a3, _ := run()
		stepTicks(s2, 30)
		if !reflect.DeepEqual(a2.Model.Events, a3.Model.Events) || !reflect.DeepEqual(emitters(again), emitters(s2)) || len(emitters(s2)) == 0 {
			t.Fatal(v.name, "events are not deterministic")
		}

		// Respawning starts a fresh animator.
		delete(s.actors, 1)
		stepTicks(s, 1)
		fresh := spawnActor(s, 1, "azaleajs:"+v.name, vec{.5, 0, .5}, 180)
		fresh.Variant = 1
		stepTicks(s, 1)
		if fresh.animator.vars["pulses"].n != 1 || len(fresh.Model.Events) != 1 {
			t.Fatal(v.name, "respawn kept event state", fresh.Model.Events)
		}
	}
}

func TestAnimationEventValidation(t *testing.T) {
	for name, def := range map[string]string{
		"bad time":       `"timeline":{"soon":"v.x = 1;"}`,
		"bad script":     `"timeline":{"0.1":"v.x = ;"}`,
		"missing effect": `"particle_effects":{"0.1":{"locator":"a"}}`,
		"bad pre script": `"sound_effects":{"0.1":{"effect":"a","pre_effect_script":"1 +"}}`,
	} {
		data := `{"animations":{"animation.bad":{` + def + `}}}`
		a := &assets{animations: map[string]*animation{}}
		if err := a.parseAnimations([]byte(data)); err == nil {
			t.Error(name, "accepted")
		}
	}
	for name, blend := range map[string]string{"text": `"soon"`, "bad key": `{"x":1}`} {
		data := `{"animation_controllers":{"c":{"states":{"default":{"blend_transition":` + blend + `}}}}}`
		a := &assets{controllers: map[string]*animController{}}
		if err := a.parseControllers([]byte(data)); err == nil {
			t.Error(name, "accepted")
		}
	}
}

// Without is_hurt_color a hurt actor flashes the default red.
func TestDefaultHurtFlash(t *testing.T) {
	s := fixtureSession(t, "lantern")
	a := spawnActor(s, 3, "labtest:lantern", vec{.5, 0, .5}, 180)
	a.Properties = map[string]any{"labtest:phase": 0.0}
	stepTicks(s, 2)
	target := vec{.5, .1, .5 - 6./16}
	look := func() [3]int {
		im, cam := renderAt(s, vec{.5, .1, -1.5}, target)
		return sample(im, target, cam)
	}
	before := look()
	a.hurtUntil = s.tick + 1 + hurtTicks
	stepTicks(s, 1)
	if c := look(); c[0] < before[0]+60 || a.Model == nil || c[2] > before[2] {
		t.Fatal("default hurt colour", before, c)
	}
	if h := (&actorHost{a: s.actorView(a)}).query("hurt_time", nil).n; h != hurtTicks {
		t.Fatal("hurt_time", h)
	}
}

// Two translucent fins overlap: the nearer one is mixed last whichever
// actor id is lower.
func TestTranslucencySortsAcrossActors(t *testing.T) {
	s := gadgetSession(t, gadgetVariants[0])
	near := spawnActor(s, 1, "azaleajs:gadget", vec{.5, 0, 1.5}, 180)
	far := spawnActor(s, 2, "azaleajs:gadget", vec{.5, 0, 3.5}, 180)
	stepTicks(s, 1)
	eye, p := vec{.5, .95, -1.5}, vec{.5, .95, 1.5}
	s.freeCamera = lookAt(eye, p)
	e, yaw, pitch := s.eye()
	cam := newCamera(e, yaw, pitch, 320, 180, defaults.FOV)
	x, y := cam.screen(cam.view(p))
	px := int(math.Round(float64(x))) + int(math.Round(float64(y)))*320
	im, _ := s.renderFrame(320, 180, defaults)
	got := im.Pix[4*px : 4*px+3]
	// Swap ids: the far fin now belongs to the lower id and draws first
	// in actor order, which must not change the mix.
	delete(s.actors, 1)
	delete(s.actors, 2)
	near.ID, far.ID = 2, 1
	s.actors[2], s.actors[1] = near, far
	stepTicks(s, 1)
	again, _ := s.renderFrame(320, 180, defaults)
	if !bytes.Equal(got, again.Pix[4*px:4*px+3]) {
		t.Fatal("blend order depends on actor ids", got, again.Pix[4*px:4*px+3])
	}
}

// get_nearby_entities and -> reach other modelled actors' queries and
// variables, nearest first, within the radius and type asked for.
func TestEntityReferencesAcrossActors(t *testing.T) {
	s := gadgetSession(t, gadgetVariants[1])
	kind := "azaleajs:widget"
	self := spawnActor(s, 1, kind, vec{.5, 0, .5}, 180)
	near := spawnActor(s, 2, kind, vec{3.5, 0, .5}, 180)
	far := spawnActor(s, 3, kind, vec{.5, 0, 8.5}, 180)
	near.Variant, far.Variant = 1, 1
	stepTicks(s, 1)
	h := &actorHost{m: self.animator, a: self.animator.view}
	eval := func(src string) float64 { return mustMolang(src).number(h.scope()) }
	sum := "t.n = 0; for_each(t.e, q.get_nearby_entities_except_self(%s), { t.n = t.n + t.e->v.pulses * 10 + t.e->q.variant; }); return t.n;"
	if got := eval(fmt.Sprintf(sum, "16")); got != 22 {
		t.Fatal("both neighbours", got)
	}
	if got := eval(fmt.Sprintf(sum, "5")); got != 11 {
		t.Fatal("radius", got)
	}
	if got := eval(fmt.Sprintf(sum, "16, 'minecraft:pig'")); got != 0 {
		t.Fatal("type filter", got)
	}
	if got := eval("t.n = 0; for_each(t.e, q.get_nearby_entities(16), { t.n = t.n + 1; }); return t.n;"); got != 3 {
		t.Fatal("self included", got)
	}
	if got := eval("t.first = 0; for_each(t.e, q.get_nearby_entities_except_self(16), { t.first = t.e; break; }); return t.first->q.position(0);"); got != 3.5 {
		t.Fatal("nearest first", got)
	}
	if self.animator.vars["pulses"].n != 0 {
		t.Fatal("reading another actor wrote this one", self.animator.vars)
	}
}

func TestSoundDefinitionsPickByWeight(t *testing.T) {
	a := loadAssets([]layer{{name: "p", files: map[string][]byte{
		"sounds/sound_definitions.json": []byte(`{"sound_definitions":{"x.ping":{"sounds":["sounds/a",{"name":"sounds/b","weight":3}]},"x.gone":{"sounds":["sounds/none"]}}}`),
		"sounds/a.ogg":                  []byte("OggS"), "sounds/b.fsb": []byte("FSB5")}}})
	if len(a.problems) > 0 {
		t.Fatal(a.problems)
	}
	counts := map[string]int{}
	rng := rand.New(rand.NewPCG(1, 2))
	for range 4000 {
		f, ok := a.sounds["x.ping"].pick(rng)
		if !ok || !f.present {
			t.Fatal("pick", f)
		}
		counts[f.name]++
	}
	if r := float64(counts["sounds/b"]) / float64(counts["sounds/a"]); r < 2.6 || r > 3.4 {
		t.Fatal("weights", counts)
	}
	if f, _ := a.sounds["x.gone"].pick(rng); f.present {
		t.Fatal("missing file reported present")
	}
	bad := loadAssets([]layer{{name: "p", files: map[string][]byte{"sounds/sound_definitions.json": []byte(`{"sound_definitions":{"x":{"sounds":[{"volume":1}]}}}`)}}})
	if len(bad.problems) != 1 {
		t.Fatal("unnamed sound accepted", bad.problems)
	}
}
