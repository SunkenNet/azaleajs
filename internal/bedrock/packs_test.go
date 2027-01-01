package bedrock

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func TestSubPacksAndFilesThatAreLeftOut(t *testing.T) {
	var zipped bytes.Buffer
	writeZip(t, &zipped, "", map[string][]byte{"manifest.json": []byte(`{}`), "texts/en_US.lang": []byte("a=plain"), "subpacks/High/texts/en_US.lang": []byte("a=high"),
		"textures/large.png": make([]byte, maxPackFile+1)})
	for folder, want := range map[string]string{"": "plain", "High": "high", "none": "plain"} {
		l, err := readZipLayer("pack", bytes.NewReader(zipped.Bytes()), int64(zipped.Len()))
		if err != nil {
			t.Fatal(err)
		}
		l.useSubPack(folder)
		a := loadAssets([]layer{l})
		if a.lang["a"] != want {
			t.Errorf("sub pack %q: %s", folder, a.lang["a"])
		}
		problems := strings.Join(a.problems, "\n")
		if !strings.Contains(problems, "textures/large.png: larger than 4 MiB") || strings.Contains(problems, "sub pack") != (folder == "none") {
			t.Errorf("sub pack %q: %s", folder, problems)
		}
	}
}

// everyFile is a pack with something of each kind that the client reads.
func everyFile() map[string][]byte {
	files := terrainPack(map[string][]byte{"wood": grain(0xa9774a, 30), "north": grain(0x5050ff, 30), "sign": stripes(16, opaque(0xd03030), opaque(0x30d030))},
		`{"stone":{"textures":{"up":"wood","down":"north","side":"sign"}},"dirt":{"textures":"wood"}}`, map[string][]byte{
			"models/blocks/chair.geo.json": []byte(chairGeometry), "textures/particle/dot.png": dotTexture, "texts/en_us.lang": []byte("a=b\nitem.test:sword=Sword"),
			"textures/flipbook_textures.json": []byte(`[{"flipbook_texture":"textures/blocks/sign","atlas_tile":"sign","ticks_per_frame":3,"frames":[0,1,1]}]`),
			"biomes_client.json":              []byte(`{"biomes":{"default":{"fog_identifier":"test:fog","water_surface_color":"#44aff5"},"plains":{"fog_identifier":"test:fog"}}}`),
			"biomes/plains.json":              []byte(`{"format_version":"1.21.70","minecraft:client_biome":{"description":{"identifier":"minecraft:plains"},"components":{"minecraft:sky_color":{"sky_color":"#102030"},"minecraft:grass_appearance":{"color":"#00ff00"}}}}`),
			"fogs/fog.json":                   []byte(`{"format_version":"1.16.100","minecraft:fog_settings":{"description":{"identifier":"test:fog"},"distance":{"air":{"fog_start":0.5,"fog_end":1,"fog_color":"#ABD2FF","render_distance_type":"render"}}}}`),
			"sounds/sound_definitions.json":   []byte(`{"format_version":"1.14.0","sound_definitions":{"test.ding":{"category":"ui","min_distance":1,"max_distance":20,"sounds":[{"name":"sounds/ding","volume":0.5,"pitch":1.2,"weight":2}]}}}`),
			"sounds.json":                     []byte(`{"individual_event_sounds":{"events":{"click":{"sound":"test.ding","volume":1,"pitch":[0.8,1.2]}}}}`),
			"sounds/ding.wav":                 toneWAV(440, .1, 22050, 16, 1),
			"particles/a.json": effectFile("test:a", `"minecraft:emitter_initialization":{"creation_expression":"v.a = 2;","per_update_expression":"v.b = v.a * 2;"},"minecraft:emitter_local_space":{"position":true,"rotation":true},
				"minecraft:emitter_rate_steady":{"spawn_rate":40,"max_particles":50},"minecraft:emitter_lifetime_looping":{"active_time":0.3,"sleep_time":0.1},"minecraft:emitter_shape_disc":{"radius":"1+v.a","plane_normal":"y"},
				"minecraft:particle_lifetime_expression":{"max_lifetime":"0.2+math.random(0,1)"},"minecraft:particle_initial_speed":4,"minecraft:particle_motion_dynamic":{"linear_acceleration":[0,-9,0],"linear_drag_coefficient":1},
				"minecraft:particle_motion_collision":{"collision_radius":0.1,"coefficient_of_restitution":0.5,"events":[{"event":"hit","min_speed":1}]},
				"minecraft:particle_appearance_billboard":{"size":[0.1,"v.curve"],"facing_camera_mode":"direction_x","uv":{"texture_width":8,"texture_height":8,"flipbook":{"base_UV":[0,0],"size_UV":[4,4],"step_UV":[4,0],"frames_per_second":8,"max_frame":2,"loop":true}}},
				"minecraft:particle_appearance_tinting":{"color":{"gradient":{"0.0":"#ffffffff","1.0":"#00ff0000"},"interpolant":"v.particle_age"}}`,
				`"curves":{"variable.curve":{"type":"catmull_rom","input":"v.particle_age","horizontal_range":1,"nodes":[0,0.1,0.2,0.1,0]}}`, `"events":{"hit":{"randomize":[{"weight":1,"sound_effect":{"event_name":"test.ding"}},{"weight":2,"particle_effect":{"effect":"test:b","type":"emitter"}}]}}`),
			"particles/b.json": effectFile("test:b", `"minecraft:emitter_rate_instant":{"num_particles":5},"minecraft:emitter_lifetime_once":{"active_time":1},"minecraft:particle_lifetime_expression":{"max_lifetime":0.5},"minecraft:particle_motion_parametric":{"relative_position":["math.sin(v.particle_age*360)",0,0]}`,
				`"curves":{"variable.c":{"type":"bezier_chain","input":"v.particle_age","nodes":{"0":{"value":1,"slope":0},"1":{"value":2,"slope":1}}}}`)})
	for _, v := range gadgetVariants[:1] {
		maps.Copy(files, without(gadgetFiles(v), files))
	}
	maps.Copy(files, without(itemPack(), files))
	return files
}

func without(from, known map[string][]byte) map[string][]byte {
	out := map[string][]byte{}
	for name, data := range from {
		if known[name] == nil {
			out[name] = data
		}
	}
	return out
}

// mutate changes a few places of a JSON document.
func (h hostile) mutate(v any, chance float64) any {
	if h.Float64() < chance {
		return []any{h.float2(), h.text(), nil, true, []any{}, map[string]any{}, []any{h.float2(), h.float2(), h.float2()}, map[string]any{"0.0": h.float2(), "-1": h.text()}, v}[h.IntN(9)]
	}
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for _, k := range slices.Sorted(maps.Keys(x)) {
			if h.Float64() < chance/2 {
				continue
			}
			key := k
			if h.Float64() < chance/2 {
				key = h.text()
			}
			out[key] = h.mutate(x[k], chance)
		}
		return out
	case []any:
		out := []any{}
		for _, item := range x {
			if h.Float64() < chance/2 {
				continue
			}
			out = append(out, h.mutate(item, chance))
			if h.Float64() < chance/4 {
				for range h.IntN(300) {
					out = append(out, item)
				}
			}
		}
		return out
	}
	return v
}

// float2 is a number that JSON can hold.
func (h hostile) float2() float64 { return finite(h.float()) * float64(1+h.IntN(3)*1000) }

func TestHostilePacks(t *testing.T) {
	good := everyFile()
	names := slices.Sorted(maps.Keys(good))
	if a := loadAssets([]layer{{name: "p", files: good}}); len(a.problems) > 0 {
		t.Fatal("the pack is good before it is changed", a.problems)
	}
	first, rounds := fuzzRounds(25)
	for seed := first; seed < first+rounds; seed++ {
		h := hostile{rand.New(rand.NewPCG(uint64(seed), 99))}
		files := maps.Clone(good)
		var changed []string
		for range 1 + h.IntN(4) {
			name := names[h.IntN(len(names))]
			changed = append(changed, name)
			var doc any
			if json.Unmarshal(files[name], &doc) == nil {
				files[name], _ = json.Marshal(h.mutate(doc, .06))
				continue
			}
			data := bytes.Clone(files[name])
			for range 1 + h.IntN(20) {
				data[h.IntN(len(data))] = byte(h.IntN(256))
			}
			files[name] = data[:len(data)-h.IntN(len(data)/2+1)*h.IntN(2)]
		}
		func() {
			what := "load"
			start := time.Now()
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("seed %d, %s with %v: %v\n%s", seed, what, changed, r, debug.Stack())
				}
				if took := time.Since(start); took > 5*time.Second {
					t.Fatalf("seed %d with %v took %v", seed, changed, took)
				}
			}()
			d := minecraft.GameData{EntityRuntimeID: ownID, EntityUniqueID: -ownID, UseBlockNetworkIDHashes: true, CustomBlocks: []protocol.BlockEntry{chairBlock()}}
			testItems(&d)
			s := startSession(d, loadAssets([]layer{{name: "p", files: files}}), plainSkin)
			s.sent = func(packet.Packet) {}
			land(s, 1)
			fillBlocks(t, s, [3]int{-8, 3, -8}, [3]int{8, 3, 8}, "minecraft:stone", nil)
			put(t, s, 2, 4, 3, "test:chair", nil)
			s.pos = vec{.5, 4 + eyeHeight, -4}
			what = "packets"
			entity := "azaleajs:" + gadgetVariants[0].name
			for _, pk := range []packet.Packet{
				&packet.AddActor{EntityUniqueID: 1, EntityRuntimeID: 1, EntityType: entity, Position: vec{0, 4, 2}},
				&packet.AnimateEntity{Animation: "animation.test.sword.third", EntityRuntimeIDs: []uint64{1}},
				&packet.SetActorData{EntityRuntimeID: 1, EntityMetadata: protocol.EntityMetadata{protocol.EntityDataKeyVariant: int32(1)}},
				&packet.InventorySlot{NewItem: stackItem(5000, 1)}, &packet.SpawnParticleEffect{EntityUniqueID: -1, Position: vec{0, 6, 3}, ParticleName: "test:a"},
				&packet.SpawnParticleEffect{EntityUniqueID: 1, ParticleName: "test:b"}, &packet.PlaySound{SoundName: "test.ding", Volume: 1, Pitch: 1}, &packet.LevelSoundEvent{SoundType: "click"},
				&packet.PlayerFog{Stack: []string{"test:fog"}}, &packet.AddItemActor{EntityUniqueID: 3, EntityRuntimeID: 3, Item: stackItem(5001, 1), Position: vec{2, 4, 0}}} {
				if err := s.receive(pk); err != nil {
					t.Fatal(err)
				}
			}
			joinPlayer(t, s, 9, "Other", vec{-2, 4, 2}, 180, skinOf(markedSkin(0x604020), nil), flagsOf())
			s.receive(&packet.MobEquipment{EntityRuntimeID: 9, NewItem: stackItem(5000, 1)})
			what = "steps"
			for range 12 {
				_ = s.step()
			}
			what = "state"
			if _, err := encode(s.state()); err != nil {
				t.Fatal(err)
			}
			what = "drawing"
			s.renderView(96, 54, defaults, true)
			s.freeCamera = lookAt(vec{0, 7, -3}, vec{0, 4, 2})
			s.renderView(96, 54, defaults, false)
		}()
		if t.Failed() {
			t.Fatal(fmt.Sprint(seed))
		}
	}
}
