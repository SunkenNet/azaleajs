package bedrock

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// gamePack has the parts of the game's own pack that the tests need, drawn here.
func gamePack() map[string][]byte {
	return map[string][]byte{
		"manifest.json":                 []byte(`{"format_version":2,"header":{"name":"Game","min_engine_version":[1,26,70]}}`),
		"blocks.json":                   []byte(`{"stone":{"textures":"stone"},"grass":{"textures":{"up":"lawn","down":"stone","side":"stone"}}}`),
		"textures/terrain_texture.json": []byte(`{"texture_data":{"stone":{"textures":"textures/blocks/stone"},"lawn":{"textures":"textures/blocks/lawn"}}}`),
		"textures/blocks/stone.png":     grain(0x808080, 4), "textures/blocks/lawn.png": grain(0x30c030, 4), "textures/entity/hog.png": grain(0xf09090, 4),
		"entity/Hog.entity.json": []byte(`{"format_version":"1.8.0","minecraft:client_entity":{"description":{"identifier":"minecraft:pig","materials":{"default":"pig"},"textures":{"default":"textures/entity/hog"},
			"geometry":{"default":"geometry.hog"},"animations":{"walk":"animation.hog.walk"},"animation_controllers":[{"walk":"controller.animation.hog"}],"render_controllers":["controller.render.nowhere"]}}}`),
		"models/entity/hog.geo.json":     []byte(`{"format_version":"1.12.0","minecraft:geometry":[{"description":{"identifier":"geometry.hog","texture_width":16,"texture_height":16},"bones":[{"name":"body","parent":"body","pivot":[0,0,0],"cubes":[{"origin":[-4,0,-6],"size":[8,8,12],"uv":[0,0]}]},{"name":"lid","pivot":[0,0,0]},{"name":"lid","parent":"body","pivot":[0,8,0]}]}]}`),
		"animations/hog.json":            []byte(`{"format_version":"1.8.0","animations":{"animation.hog.walk":{"loop":true,"bones":{"body":{"rotation":[{"y":"90 + 1.5E1"}]},"lid":{"rotation":[{"y":"180.0 - this"},{"x":20},{"y":5}]}}}}}`),
		"animation_controllers/hog.json": []byte(`{"format_version":"1.10.0","animation_controllers":{"controller.animation.hog":{"initial_state":"on","states":{"on":{"animations":["walk"]}}}}}`),
		"particles/puff.json":            []byte(`{"format_version":"1.10.0","particle_effect":{"description":{"identifier":"minecraft:puff","basic_render_parameters":{"material":"particles_alpha","texture":"textures/entity/hog"}},"components":{"minecraft:emitter_initialization":{"creation_expression":{"expression":"v.a = 1;","version":12}},"minecraft:emitter_rate_instant":{"num_particles":3},"minecraft:emitter_lifetime_once":{"active_time":1},"minecraft:emitter_shape_point":{},"minecraft:particle_lifetime_expression":{"max_lifetime":1},"minecraft:particle_lifetime_events":{"creation_event":"nowhere"},"minecraft:particle_appearance_billboard":{"size":[1,1],"facing_camera_mode":"lookat_xyz"}}}}`),
		"sounds/sound_definitions.json":  []byte(`{"format_version":"1.14.0","sound_definitions":{"mob.hog":{"category":"neutral","min_distance":100,"max_distance":null,"sounds":["sounds/mob/hog"]}}}`),
		"texts/en_US.lang":               []byte("tile.stone.name=Stone\n"),
	}
}

func writeFiles(t testing.TB, dir string, files map[string][]byte) {
	t.Helper()
	for name, data := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// gameFiles opens a game's pack with these files.
func gameFiles(t testing.TB, files map[string][]byte) *vanillaPack {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, files)
	v, err := openVanilla(dir)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestTheGamesOwnPackLiesBelowTheServers(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, filepath.Join(dir, "samples", "resource_pack"), gamePack())
	zipOf := func(name string, files map[string][]byte) string {
		t.Helper()
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		z := zip.NewWriter(f)
		for name, data := range files {
			w, _ := z.Create("samples-main/resource_pack/" + name)
			w.Write(data)
		}
		if z.Close() != nil || f.Close() != nil {
			t.Fatal("the zip")
		}
		return f.Name()
	}
	packed := zipOf("samples.zip", gamePack())
	// Windows deletes no file that is open.
	t.Cleanup(func() {
		vanillaPacks.Lock()
		defer vanillaPacks.Unlock()
		if v := vanillaPacks.open[packed]; v != nil {
			v.files.(io.Closer).Close()
			delete(vanillaPacks.open, packed)
		}
	})
	server := []layer{{name: "server", files: map[string][]byte{"blocks.json": []byte(`{"stone":{"textures":"red"}}`), "textures/terrain_texture.json": []byte(`{"texture_data":{"red":{"textures":"textures/blocks/red"}}}`),
		"textures/blocks/red.png": grain(0xd02020, 2), "textures/blocks/lawn.png": grain(0x2020d0, 2)}}}
	for _, from := range []string{filepath.Join(dir, "samples"), filepath.Join(dir, "samples", "resource_pack"), packed} {
		v, err := openVanilla(from)
		if err != nil {
			t.Fatal(err)
		}
		if again, _ := openVanilla(from); again != v {
			t.Error("opened twice")
		}
		plain, over := loadAssetsOver(v, nil), loadAssetsOver(v, server)
		if c, ok := plain.blockColor("minecraft:stone", 0); !ok || c>>16&255 != c&255 {
			t.Errorf("stone of the game is %06x", c)
		}
		if c, _ := over.blockColor("minecraft:stone", 0); c>>16&255 < 150 || c&255 > 90 {
			t.Errorf("the server's stone is %06x", c)
		}
		if im, err := over.texture("textures/blocks/lawn"); err != nil || im.Pix[2] < 150 {
			t.Error("a texture of the server replaces the game's", err)
		}
		if _, ok := plain.blockColor("minecraft:grass_block", 0); !ok {
			t.Error("a block that the file has under its older name")
		}
		if plain.lang["tile.stone.name"] != "Stone" || plain.sounds["mob.hog"] == nil || plain.sounds["mob.hog"].minDist != 100 {
			t.Error("texts and sounds")
		}
		if len(plain.problems) != 0 {
			t.Error("the game's pack is no fault of the server:", plain.problems)
		}
		if e := plain.loadEffects(); e.programs["minecraft:puff"] == nil || len(e.broken) != 0 {
			t.Error("particles", e.broken)
		}
	}
	v, _ := openVanilla(packed)
	s, _ := plainsSession(t, nil, nil)
	s.usePacks(loadAssetsOver(v, nil))
	receive(t, s, &packet.AddActor{EntityUniqueID: 5, EntityRuntimeID: 5, EntityType: "minecraft:pig", Position: vec{0, 4, 3}})
	stepTicks(s, 2)
	a := s.actors[5]
	if a.posed == nil || a.Model.Quads == 0 {
		t.Fatal("the pig has no model", a.Model)
	}
	if r := bonePose(t, a, "body").rotation; r[1] != -105 {
		t.Error("an old turn about one axis", r)
	}
	if r := bonePose(t, a, "lid").rotation; r[0] != -20 || r[1] != -185 {
		t.Error("old turns about several axes", r)
	}
	if got := strings.Join(a.Model.Problems, ";"); got != "render controller controller.render.nowhere not found, so the plain one draws it" {
		t.Error(got)
	}
	// A server's file at the same path takes the place of the game's.
	mine := loadAssetsOver(v, []layer{{name: "server", files: map[string][]byte{"entity/hog.entity.json": []byte(`{"format_version":"1.10.0","minecraft:client_entity":{"description":{"identifier":"test:other"}}}`)}}})
	if mine.entities["minecraft:pig"] != nil || mine.entities["test:other"] == nil {
		t.Error("the game's file is still there")
	}
	for _, wrong := range []string{filepath.Join(dir, "nowhere"), t.TempDir(), zipOf("other.zip", map[string][]byte{"pack.png": {1}})} {
		if err := CheckVanilla(wrong); err == nil || !strings.Contains(err.Error(), "the vanilla pack") {
			t.Error(wrong, err)
		}
	}
	if CheckVanilla("") != nil {
		t.Error("none is fine")
	}
}

func TestAListOfStringsIsOneScript(t *testing.T) {
	list, err := compileList(rawStrings(`v.on = 1;`, `(v.on) ? {`, `  t.x = 4;`, `  v.y = t.x;`, `} : {`, `  v.y = 9;`, `};`))
	if err != nil {
		t.Fatal(err)
	}
	s := &scope{variables: map[string]value{}}
	evalList(list, s)
	if s.variables["y"].n != 4 {
		t.Error(s.variables)
	}
	if _, err := compileList(rawStrings(`v.on = ;`, `v.y = 2;`)); err == nil {
		t.Error("a mistake is still one")
	}
}
