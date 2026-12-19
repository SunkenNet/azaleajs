package data

import (
	"errors"
	"reflect"
	"testing"

	"azaleajs/internal/core"
	"azaleajs/internal/nbt"
	"azaleajs/internal/nbt/jsonvalue"
	"azaleajs/internal/registry"
)

func fromJSON(t *testing.T, text string) nbt.Compound {
	t.Helper()
	v, err := jsonvalue.Unmarshal([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return jsonToNBT(v).(nbt.Compound)
}

func entry(t *testing.T, key, text string) RegistryEntry {
	t.Helper()
	c := fromJSON(t, text)
	return RegistryEntry{Key: core.NewIdentifier(key), Value: &c}
}

func id(s string) core.Identifier { return core.NewIdentifier(s) }

func get(c nbt.Compound, name string) nbt.Tag {
	for _, e := range c {
		if e.Name == name {
			return e.Value
		}
	}
	return nil
}

func TestDimensionTypesSentWithoutDataFallBackToVanilla(t *testing.T) {
	var h RegistryHolder
	names := []string{"overworld", "overworld_caves", "the_end", "the_nether"}
	var entries []RegistryEntry
	for _, name := range names {
		entries = append(entries, RegistryEntry{Key: id("minecraft:" + name)})
	}
	if err := h.Append(id("minecraft:dimension_type"), entries); err != nil {
		t.Fatal(err)
	}
	type height struct {
		minY   int32
		height uint32
	}
	var got []height
	for _, name := range names {
		e, ok := h.DimensionType.Get(id("minecraft:" + name))
		if !ok {
			t.Fatalf("%s missing", name)
		}
		got = append(got, height{e.MinY, e.Height})
	}
	want := []height{{-64, 384}, {-64, 384}, {0, 256}, {0, 256}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestDimensionTypeWithoutDataNotVanillaIsRemoved(t *testing.T) {
	var h RegistryHolder
	if err := h.Append(id("minecraft:dimension_type"), []RegistryEntry{
		{Key: id("custom:moon"), Value: func() *nbt.Compound { c, _ := Vanilla(id("overworld")); return &c }()},
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.Append(id("minecraft:dimension_type"), []RegistryEntry{{Key: id("custom:moon")}}); err != nil {
		t.Fatal(err)
	}
	if h.DimensionType.Len() != 0 {
		t.Fatal("an entry without data that vanilla lacks is removed")
	}
}

func TestVanillaDimensionTypes(t *testing.T) {
	if _, ok := Vanilla(id("custom:overworld")); ok {
		t.Fatal("only minecraft dimension types are vanilla")
	}
	if _, ok := Vanilla(id("minecraft:moon")); ok {
		t.Fatal("unknown dimension type")
	}
	type summary struct {
		skylight, ceiling, dragon, fixed bool
		scale                            float32
		minY                             int32
		height, logical                  uint32
		infiniburn                       string
		ambient                          float32
		blockLimit                       uint8
		cardinal                         *CardinalLighting
		clock                            string
		timelines                        string
	}
	nether := CardinalLightingNether
	want := map[string]summary{
		"overworld":       {true, false, false, false, 1, -64, 384, 384, "#minecraft:infiniburn_overworld", 0, 0, nil, "minecraft:overworld", "#minecraft:in_overworld"},
		"overworld_caves": {true, true, false, false, 1, -64, 384, 384, "#minecraft:infiniburn_overworld", 0, 0, nil, "minecraft:overworld", "#minecraft:in_overworld"},
		"the_end":         {true, false, true, true, 1, 0, 256, 256, "#minecraft:infiniburn_end", 0.25, 0, nil, "minecraft:the_end", "#minecraft:in_end"},
		"the_nether":      {false, true, false, true, 8, 0, 256, 128, "#minecraft:infiniburn_nether", 0.1, 15, &nether, "", "#minecraft:in_nether"},
	}
	for name, w := range want {
		data, ok := Vanilla(id(name))
		if !ok {
			t.Fatalf("no vanilla %s", name)
		}
		e, err := DecodeDimensionType(data, nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := summary{
			e.HasSkylight, e.HasCeiling, e.HasEnderDragonFight, e.HasFixedTime,
			e.CoordinateScale, e.MinY, e.Height, e.LogicalHeight,
			e.Infiniburn.Key.String(), e.AmbientLight, e.MonsterSettings.MonsterSpawnBlockLightLimit,
			e.CardinalLight, "", "",
		}
		if !e.Infiniburn.Named {
			t.Errorf("%s: infiniburn not a tag", name)
		}
		if e.DefaultClock != nil {
			got.clock = e.DefaultClock.String()
		}
		if e.Timelines != nil {
			got.timelines = e.Timelines.Key.String()
		}
		if !reflect.DeepEqual(got, w) {
			t.Errorf("%s:\n got %+v\nwant %+v", name, got, w)
		}
		if len(e.Attributes) == 0 || e.MonsterSettings.MonsterSpawnLightLevel == nil {
			t.Errorf("%s: attributes %d, spawn light %v", name, len(e.Attributes), e.MonsterSettings.MonsterSpawnLightLevel)
		}
	}
	end, _ := Vanilla(id("the_end"))
	e, _ := DecodeDimensionType(end, nil)
	if e.Skybox == nil || *e.Skybox != "end" || e.MonsterSettings.MonsterSpawnLightLevel != nbt.Int(15) {
		t.Fatalf("the end %+v", e)
	}
}

func TestDimensionTypeCapturedSample(t *testing.T) {
	sample := nbt.Compound{
		{Name: "ambient_light", Value: nbt.Float(0)},
		{Name: "attributes", Value: nbt.Compound{
			{Name: "minecraft:visual/cloud_height", Value: nbt.Float(192.33)},
			{Name: "minecraft:visual/sky_color", Value: nbt.String("#78a7ff")},
		}},
		{Name: "coordinate_scale", Value: nbt.Double(1)},
		{Name: "has_ceiling", Value: nbt.Byte(0)},
		{Name: "has_ender_dragon_fight", Value: nbt.Byte(0)},
		{Name: "has_skylight", Value: nbt.Byte(1)},
		{Name: "height", Value: nbt.Int(384)},
		{Name: "infiniburn", Value: nbt.String("#minecraft:infiniburn_overworld")},
		{Name: "logical_height", Value: nbt.Int(384)},
		{Name: "min_y", Value: nbt.Int(-64)},
		{Name: "monster_spawn_block_light_limit", Value: nbt.Int(0)},
		{Name: "monster_spawn_light_level", Value: nbt.Compound{
			{Name: "type", Value: nbt.String("minecraft:uniform")},
			{Name: "min_inclusive", Value: nbt.Int(0)},
			{Name: "max_inclusive", Value: nbt.Int(7)},
		}},
		{Name: "skybox", Value: nbt.String("overworld")},
		{Name: "timelines", Value: nbt.List{ElementID: nbt.StringID, Elements: []nbt.Tag{nbt.String("minecraft:day")}}},
		{Name: "custom_key", Value: nbt.List{ElementID: nbt.IntID, Elements: []nbt.Tag{nbt.Int(1)}}},
	}
	var h RegistryHolder
	if err := h.Append(id("minecraft:timeline"), []RegistryEntry{{Key: id("minecraft:early_game"), Value: &nbt.Compound{}}, {Key: id("minecraft:day"), Value: &nbt.Compound{}}}); err != nil {
		t.Fatal(err)
	}
	e, err := DecodeDimensionType(sample, &h)
	if err != nil {
		t.Fatal(err)
	}
	if e.MinY != -64 || e.Height != 384 || !e.HasSkylight || e.HasFixedTime || e.CardinalLight != nil || *e.Skybox != "overworld" {
		t.Fatalf("decoded %+v", e)
	}
	if len(e.Attributes) != 2 || e.Attributes[0].Key != mustAttribute(t, "visual/cloud_height") || e.Attributes[1].Value != nbt.String("#78a7ff") {
		t.Fatalf("attributes %+v", e.Attributes)
	}
	if e.Timelines == nil || e.Timelines.Named || !reflect.DeepEqual(e.Timelines.Contents, []Timeline{1}) {
		t.Fatalf("timelines %+v", e.Timelines)
	}
	if !reflect.DeepEqual(e.Extra, map[string]nbt.Tag{"custom_key": nbt.List{ElementID: nbt.IntID, Elements: []nbt.Tag{nbt.Int(1)}}}) {
		t.Fatalf("extra %v", e.Extra)
	}

	if _, err := DecodeDimensionType(sample, nil); err == nil {
		t.Fatal("timelines need the registry holder to resolve")
	}

	var without nbt.Compound
	for _, e := range sample {
		if e.Name != "monster_spawn_block_light_limit" {
			without = append(without, e)
		}
	}
	if _, err := DecodeDimensionType(without, &h); err == nil {
		t.Fatal("a flattened required key should be required")
	}
}

func mustAttribute(t *testing.T, name string) registry.EnvironmentAttribute {
	t.Helper()
	a, ok := registry.EnvironmentAttributeByName(name)
	if !ok {
		t.Fatalf("no attribute %s", name)
	}
	return a
}

func TestRegistryHolderAppend(t *testing.T) {
	var h RegistryHolder
	painting := id("minecraft:painting_variant")
	err := h.Append(painting, []RegistryEntry{
		entry(t, "minecraft:kebab", `{"asset_id":"minecraft:kebab","author":{"color":"gray","translate":"painting.minecraft.kebab.author"},"height":1,"title":{"color":"yellow","translate":"painting.minecraft.kebab.title"},"width":1}`),
		entry(t, "minecraft:aztec", `{"asset_id":"minecraft:aztec","height":1,"width":1}`),
		entry(t, "minecraft:alban", `{"asset_id":"minecraft:alban","height":1,"width":1}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if k, ok := h.ProtocolIDToIdentifier(painting, 1); !ok || k != id("minecraft:aztec") {
		t.Fatalf("id 1 is %v", k)
	}
	if n, ok := h.IdentifierToProtocolID("painting_variant", id("minecraft:alban")); !ok || n != 2 {
		t.Fatalf("alban is %d", n)
	}
	if k, ok := Key(&h, PaintingVariant(0)); !ok || k != id("minecraft:kebab") {
		t.Fatalf("key 0 is %v", k)
	}
	key, kebab, ok := Resolve(&h, PaintingVariant(0))
	if !ok || key != id("minecraft:kebab") || get(kebab, "width") != nbt.Int(1) {
		t.Fatalf("resolve %v %v", key, kebab)
	}

	err = h.Append(painting, []RegistryEntry{
		{Key: id("minecraft:kebab")},
		entry(t, "minecraft:alban", `{"asset_id":"minecraft:alban2","height":2,"width":1}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := h.Extra[painting].Keys(); !reflect.DeepEqual(got, []core.Identifier{id("minecraft:aztec"), id("minecraft:alban")}) {
		t.Fatalf("keys after removal %v", got)
	}
	if _, alban, _ := Resolve(&h, PaintingVariant(1)); get(alban, "height") != nbt.Int(2) {
		t.Fatalf("alban not replaced: %v", alban)
	}
	if _, ok := h.ProtocolIDToIdentifier(painting, 2); ok {
		t.Fatal("id 2 should be gone")
	}
	if _, ok := h.ProtocolIDToIdentifier(id("minecraft:cat_variant"), 0); ok {
		t.Fatal("unsent registry")
	}
}

func TestRegistryHolderSkipsEntriesThatFail(t *testing.T) {
	var h RegistryHolder
	err := h.Append(id("minecraft:world_clock"), []RegistryEntry{
		entry(t, "minecraft:overworld", `{}`),
		entry(t, "minecraft:broken", `{"a":1}`),
		entry(t, "minecraft:the_end", `{}`),
	})
	var entryErr *EntryError
	if !errors.As(err, &entryErr) || entryErr.Key != id("minecraft:broken") {
		t.Fatalf("err %v", err)
	}
	if got := h.WorldClock.Keys(); !reflect.DeepEqual(got, []core.Identifier{id("minecraft:overworld"), id("minecraft:the_end")}) {
		t.Fatalf("keys %v", got)
	}
	if n, ok := h.IdentifierToProtocolID("world_clock", id("minecraft:the_end")); !ok || n != 1 {
		t.Fatal(n)
	}
}

func TestExtendAndClone(t *testing.T) {
	var a, b RegistryHolder
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(a.Append(id("minecraft:world_clock"), []RegistryEntry{entry(t, "minecraft:overworld", `{}`)}))
	must(a.Append(id("minecraft:cat_variant"), []RegistryEntry{entry(t, "minecraft:tabby", `{"asset_id":"minecraft:entity/cat/cat_tabby"}`)}))
	must(b.Append(id("minecraft:wolf_variant"), []RegistryEntry{entry(t, "minecraft:pale", `{"assets":{}}`)}))
	c := a.Clone()
	must(c.Append(id("minecraft:cat_variant"), []RegistryEntry{entry(t, "minecraft:black", `{"asset_id":"minecraft:entity/cat/cat_black"}`)}))
	if a.Extra[id("minecraft:cat_variant")].Len() != 1 || c.Extra[id("minecraft:cat_variant")].Len() != 2 {
		t.Fatal("clone shares state")
	}
	a.Extend(&b)
	if a.WorldClock.Len() != 0 || a.Extra[id("minecraft:wolf_variant")].Len() != 1 || a.Extra[id("minecraft:cat_variant")].Len() != 1 {
		t.Fatal("extend")
	}
}

func TestOtherRegistriesStayNBT(t *testing.T) {
	var h RegistryHolder
	samples := map[string][]RegistryEntry{
		"minecraft:chat_type":        {entry(t, "minecraft:chat", `{"chat":{"parameters":["sender","content"],"translation_key":"chat.type.text"},"narration":{"parameters":["sender","content"],"translation_key":"chat.type.text.narrate"}}`)},
		"minecraft:damage_type":      {entry(t, "minecraft:arrow", `{"exhaustion":0.1,"message_id":"arrow","scaling":"when_caused_by_living_non_player"}`)},
		"minecraft:trim_material":    {entry(t, "minecraft:gold", `{"description":{"color":"#DEB12D","translate":"trim_material.minecraft.gold"},"palette_id":"minecraft:trim/gold"}`)},
		"minecraft:trim_pattern":     {entry(t, "minecraft:coast", `{"asset_id":"minecraft:coast","decal":false,"description":{"translate":"trim_pattern.minecraft.coast"}}`)},
		"minecraft:wolf_variant":     {entry(t, "minecraft:pale", `{"assets":{"angry":"minecraft:entity/wolf/wolf_angry","tame":"minecraft:entity/wolf/wolf_tame","wild":"minecraft:entity/wolf/wolf"},"spawn_conditions":[{"priority":0}]}`)},
		"minecraft:cat_variant":      {entry(t, "minecraft:tabby", `{"asset_id":"minecraft:entity/cat/cat_tabby","baby_asset_id":"minecraft:entity/cat/cat_tabby_baby","spawn_conditions":[{"priority":0}]}`)},
		"minecraft:worldgen/biome":   {entry(t, "minecraft:plains", `{"downfall":0.4,"effects":{"water_color":"#3f76e4"},"has_precipitation":true,"temperature":0.8}`)},
		"minecraft:painting_variant": {entry(t, "minecraft:kebab", `{"asset_id":"minecraft:kebab","height":1,"width":1}`)},
	}
	for registryName, entries := range samples {
		if err := h.Append(id(registryName), entries); err != nil {
			t.Fatalf("%s: %v", registryName, err)
		}
		r := h.Extra[id(registryName)]
		if r == nil || r.Len() != 1 {
			t.Fatalf("%s not kept", registryName)
		}
		_, got, _ := r.GetIndex(0)
		if !reflect.DeepEqual(got, *entries[0].Value) {
			t.Errorf("%s: %v", registryName, got)
		}
	}
	if _, plains, ok := Resolve(&h, Biome(0)); !ok || get(plains, "temperature") != nbt.Double(0.8) {
		t.Fatalf("biome %v", plains)
	}
	if n, ok := h.IdentifierToProtocolID("worldgen/biome", id("plains")); !ok || n != 0 {
		t.Fatal("biome id")
	}
}

func TestJSONToNBT(t *testing.T) {
	got := fromJSON(t, `{"b":true,"i":3,"l":5000000000,"d":1.5,"s":"x","list":[1,2],"mixed":[1,"a"],"o":{"z":1,"a":2}}`)
	want := nbt.Compound{
		{Name: "b", Value: nbt.Byte(1)},
		{Name: "i", Value: nbt.Int(3)},
		{Name: "l", Value: nbt.Long(5000000000)},
		{Name: "d", Value: nbt.Double(1.5)},
		{Name: "s", Value: nbt.String("x")},
		{Name: "list", Value: nbt.List{ElementID: nbt.IntID, Elements: []nbt.Tag{nbt.Int(1), nbt.Int(2)}}},
		{Name: "mixed", Value: nbt.Homogenize([]nbt.Tag{nbt.Int(1), nbt.String("a")})},
		{Name: "o", Value: nbt.Compound{{Name: "z", Value: nbt.Int(1)}, {Name: "a", Value: nbt.Int(2)}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}
