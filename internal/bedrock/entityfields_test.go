package bedrock

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// bearerPack has mobs of one shape with a hand and a head, and a hat to wear.
func bearerPack(mobs map[string]string) map[string][]byte {
	files := itemPack()
	for name, more := range mobs {
		files["entity/"+name+".json"] = []byte(fmt.Sprintf(`{"format_version":"1.10.0","minecraft:client_entity":{"description":{"identifier":"test:%s","materials":{"default":"entity"},
			"textures":{"default":"textures/entity/bearer"},"geometry":{"default":"geometry.test.bearer"},"render_controllers":["controller.render.test.bearer"]%s}}}`, name, more))
	}
	files["textures/entity/bearer.png"] = grain(0x8090c0, 10)
	files["models/entity/bearer.geo.json"] = []byte(`{"format_version":"1.12.0","minecraft:geometry":[
		{"description":{"identifier":"geometry.test.bearer","texture_width":16,"texture_height":16},"bones":[
			{"name":"head","pivot":[0,12,0],"cubes":[{"origin":[-4,0,-4],"size":[8,16,8],"uv":[0,0]}]},{"name":"rightItem","parent":"head","pivot":[-6,8,0]}]},
		{"description":{"identifier":"geometry.test.cap","texture_width":16,"texture_height":16},"bones":[{"name":"head","pivot":[0,12,0],"cubes":[{"origin":[-5,16,-5],"size":[10,4,10],"uv":[0,0]}]}]}]}`)
	files["render_controllers/bearer.json"] = []byte(`{"format_version":"1.8.0","render_controllers":{"controller.render.test.bearer":{"geometry":"Geometry.default","materials":[{"*":"Material.default"}],"textures":["Texture.default"]}}}`)
	files["attachables/cap.json"] = []byte(`{"format_version":"1.10.0","minecraft:attachable":{"description":{"identifier":"minecraft:iron_helmet","materials":{"default":"entity"},"textures":{"default":"textures/entity/bearer"},
		"geometry":{"default":"geometry.test.cap"},"scripts":{"parent_setup":"variable.capped = 2;"},"render_controllers":["controller.render.test.bearer"]}}}`)
	return files
}

func TestWhatAClientEntitySaysOfItsItems(t *testing.T) {
	const pre = `"scripts":{"pre_animation":["variable.before = variable.capped ?? 0;","variable.capped = 1;"]}`
	s, _ := plainsSession(t, bearerPack(map[string]string{
		"bare": "", "knight": `,"enable_attachables":true,` + pre, "monk": `,"enable_attachables":true,"hide_armor":true`, "lamp": `,"enable_attachables":true,"held_item_ignores_lighting":true`}), testItems)
	mobs := map[string]*actor{}
	for i, name := range []string{"bare", "knight", "monk", "lamp"} {
		id := uint64(10 + i)
		receive(t, s, &packet.AddActor{EntityUniqueID: int64(id), EntityRuntimeID: id, EntityType: "test:" + name, Position: vec{float32(i)*2 - 3, 4, 4}},
			&packet.MobEquipment{EntityRuntimeID: id, NewItem: stackItem(5000, 1)}, &packet.MobArmourEquipment{EntityRuntimeID: id, Helmet: stackItem(340, 1)})
		mobs[name] = s.actors[id]
	}
	stepTicks(s, 3)
	s.freeCamera = lookAt(vec{0, 6, -1}, vec{0, 4.8, 4})
	picture(t, "entity-items", s.shot(960, 540))
	for name, want := range map[string][2]bool{"bare": {false, false}, "knight": {true, true}, "monk": {true, false}, "lamp": {true, true}} {
		a := mobs[name]
		if got := [2]bool{a.items[slotMainHand] != nil, a.items[slotHead] != nil}; got != want {
			t.Errorf("%s shows its item and its helmet: %v, want %v", name, got, want)
		}
		told := strings.Contains(strings.Join(a.animator.info().Problems, ";"), "does not enable_attachables")
		if told != (name == "bare") {
			t.Error(name, a.animator.info().Problems)
		}
		lit, all := 0, 0
		for _, m := range s.wornModels(a, entityMatrix(a.Position, 0, 1), a.animator.holder(), false) {
			for _, q := range m.quads {
				all++
				lit += boolInt(q.bright)
			}
		}
		if (lit > 0) != (name == "lamp") || lit > 0 && lit != all {
			t.Errorf("%s: %d of %d sides glow", name, lit, all)
		}
	}
	// What is worn sets variables of who wears it, after the entity's own script.
	vars := mobs["knight"].animator.vars
	if vars["capped"].n != 2 || vars["before"].n != 2 {
		t.Error(vars)
	}
}

func TestScaleAlongEachAxisAndVersions(t *testing.T) {
	files := bearerPack(map[string]string{"plain": "", "wide": `,"scripts":{"scale":"0.5","scaleX":"4","scaley":"1 + 1"}`,
		"late": `,"min_engine_version":"1.26.0"`, "old": `,"min_engine_version":"1.8.0","scripts":{"scale":"3"}`, "fits": `,"min_engine_version":"1.20.0"`})
	files["entity/a_newer.json"] = []byte(strings.Replace(string(files["entity/fits.json"]), "test:fits", "test:old", 1))
	files["manifest.json"] = []byte(`{"format_version":2,"header":{"name":"p","min_engine_version":[1,21,0]}}`)
	s := newReplaySession([]layer{{name: "p", files: files}})
	size := func(name string) (w, h, d float64) {
		a := newAnimator(s.assets.entities["test:"+name], s.assets, 1)
		a.tick(s.actorView(&actor{Kind: "test:" + name}))
		m, err := a.place(vec{}, 0, 1)
		if err != nil {
			t.Fatal(name, err)
		}
		for _, q := range m.quads {
			for _, c := range q.corners {
				w, h, d = math.Max(w, float64(c[0])), math.Max(h, float64(c[1])), math.Max(d, float64(c[2]))
			}
		}
		return w, h, d
	}
	for name, want := range map[string][3]float64{"plain": {.25, 1, .25}, "wide": {.5, 1, .125}, "old": {.25, 1, .25}} {
		if w, h, d := size(name); math.Abs(w-want[0]) > 1e-6 || math.Abs(h-want[1]) > 1e-6 || math.Abs(d-want[2]) > 1e-6 {
			t.Errorf("%s is %v %v %v, want %v", name, w, h, d, want)
		}
	}
	if s.assets.entities["test:late"] != nil || s.assets.entities["test:fits"] == nil {
		t.Error("a definition for a newer game than the top pack's is left out")
	}
	if got := strings.Join(s.assets.problems, "\n"); !strings.Contains(got, "entity/late.json: made for the game 1.26.0, which is newer than the top pack's 1.21.0") {
		t.Error(got)
	}
	for text, want := range map[string]engineVersion{`"1.21.50"`: {1, 21, 50}, `[1,20,80]`: {1, 20, 80}, `"1.9"`: {1, 9, 0}, `"x"`: {}, ``: {}, `{"a":1}`: {}, `[1,2,3,4,5]`: {1, 2, 3}} {
		if got := parseEngine([]byte(text)); got != want {
			t.Errorf("%s: %v", text, got)
		}
	}
}
