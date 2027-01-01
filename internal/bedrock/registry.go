package bedrock

import (
	"bytes"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/df-mc/dragonfly/server/world"
	// Registers the game's own biomes, whose ids a server sends without names.
	_ "github.com/df-mc/dragonfly/server/world/biome"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// What the server registers beyond the game's own content, and how large each
// kind is.
type registry struct {
	items      map[string]*itemDef
	itemsByID  map[int32]*itemDef
	biomes     map[int]biomeDef
	dimensions map[int32]dimension
	actorKinds map[string]actorKind
	recipes    map[string]int
	recipeIDs  []string
	unlocked   map[string]bool
	creative   []creativeItem
	trims      object
	shapes     map[string]uint16
	voxels     int
	commands   commandList
	rules      map[string]any
}

type biomeDef struct {
	Name        string   `json:"name"`
	Temperature float32  `json:"temperature"`
	Downfall    float32  `json:"downfall"`
	Water       uint32   `json:"water_color"`
	Rain        bool     `json:"rain"`
	Tags        []string `json:"tags,omitempty"`
}

type dimension struct {
	Name         string `json:"name"`
	Min          int    `json:"min_y"`
	Max          int    `json:"max_y"`
	Generator    int32  `json:"generator"`
	Biome        string `json:"default_biome,omitempty"`
	CloudHeight  int32  `json:"cloud_height"`
	RenderClouds bool   `json:"render_clouds"`
}

type actorKind struct {
	ID       int    `json:"id"`
	Base     string `json:"base,omitempty"`
	SpawnEgg bool   `json:"has_spawn_egg"`
	Summon   bool   `json:"summonable"`
}

type creativeItem struct {
	id    uint32
	stack protocol.ItemStack
}

// Sections are 16 blocks high and lie between these heights, the widest range
// that a dimension can have.
const (
	worldBottom   = -512
	worldTop      = 512
	worldSections = (worldTop - worldBottom) / 16
)

var vanillaDimensions = map[int32]dimension{
	0: {Name: "minecraft:overworld", Min: -64, Max: 320, Generator: 1, CloudHeight: 192, RenderClouds: true},
	1: {Name: "minecraft:nether", Min: 0, Max: 128, Generator: 3},
	2: {Name: "minecraft:the_end", Min: 0, Max: 256, Generator: 4},
}

func (r *registry) dimension(id int32) dimension {
	if d, ok := r.dimensions[id]; ok {
		return d
	}
	if d, ok := vanillaDimensions[id]; ok {
		return d
	}
	return vanillaDimensions[0]
}

func (r *registry) setDimensions(list []protocol.DimensionDefinition) {
	r.dimensions = map[int32]dimension{}
	for _, d := range list[:min(len(list), 256)] {
		id := d.DimensionType
		for vanilla, known := range vanillaDimensions {
			if d.Name == known.Name {
				id = vanilla
			}
		}
		low := max(worldBottom, min(worldTop-16, int(d.MinimumY)>>4<<4))
		high := max(int64(low)+16, min(worldTop, (int64(d.MinimumY)+int64(d.HeightRange)+15)>>4<<4))
		r.dimensions[id] = dimension{clip(d.Name, 256), low, int(high), d.Generator, clip(d.DefaultBiome, 256), d.CloudHeight, d.RenderClouds}
	}
}

func biomeName(id int, known map[int]biomeDef) string {
	if b, ok := known[id]; ok {
		return b.Name
	}
	if b, ok := world.BiomeByID(id); ok {
		return b.String()
	}
	return "unknown"
}

// An id of -1 stands for the game's own id of that biome.
func (r *registry) setBiomes(p *packet.BiomeDefinitionList) {
	r.biomes = map[int]biomeDef{}
	str := func(i int) string {
		if i < 0 || i >= len(p.StringList) {
			return ""
		}
		return clip(p.StringList[i], 256)
	}
	for _, b := range p.BiomeDefinitions[:min(len(p.BiomeDefinitions), 1<<14)] {
		def := biomeDef{Name: shortName(str(int(b.NameIndex))), Temperature: b.Temperature, Downfall: b.Downfall,
			Water: uint32(b.MapWaterColour) & 0xffffff, Rain: b.Rain}
		tags, _ := b.Tags.Value()
		for _, t := range tags[:min(len(tags), 64)] {
			def.Tags = append(def.Tags, str(int(t)))
		}
		id := int(b.BiomeID)
		if id < 0 {
			vanilla, ok := world.BiomeByName(def.Name)
			if !ok {
				continue
			}
			id = vanilla.EncodeBiome()
		}
		r.biomes[id] = def
	}
}

func (r *registry) setActorKinds(data []byte) error {
	m, err := decodeNBT(bytes.NewBuffer(data))
	if err != nil {
		return err
	}
	r.actorKinds = map[string]actorKind{}
	for _, raw := range nbtList(m["idlist"]) {
		e := nbtMap(raw)
		if id := nbtString(e["id"]); id != "" && len(r.actorKinds) < 1<<14 {
			r.actorKinds[id] = actorKind{nbtInt(e["rid"], 0), nbtString(e["bid"]), nbtBool(e["hasspawnegg"], false), nbtBool(e["summonable"], false)}
		}
	}
	return nil
}

// commandList is what the client knows of the server's commands.
type commandList struct {
	names   []string
	aliases map[string][]string
	about   map[string]string
	enums   map[string][]string
}

const maxCommands = 1 << 13

func newCommandList(p *packet.AvailableCommands) commandList {
	l := commandList{aliases: map[string][]string{}, about: map[string]string{}, enums: map[string][]string{}}
	enum := func(i uint32) []string {
		if int64(i) >= int64(len(p.Enums)) {
			return nil
		}
		var out []string
		for _, v := range p.Enums[i].ValueIndices {
			if int64(v) < int64(len(p.EnumValues)) && len(out) < 256 {
				out = append(out, clip(p.EnumValues[v], 256))
			}
		}
		return out
	}
	for _, c := range p.Commands[:min(len(p.Commands), maxCommands)] {
		name := clip(c.Name, 256)
		l.names = append(l.names, name)
		l.about[name] = clip(c.Description, 512)
		if a := enum(c.AliasesOffset); len(a) > 0 {
			l.aliases[name] = a
		}
	}
	for _, e := range p.DynamicEnums[:min(len(p.DynamicEnums), 1024)] {
		l.enums[clip(e.Type, 256)] = clipAll(e.Values, 4096, 256)
	}
	slices.Sort(l.names)
	return l
}

func (l *commandList) soft(p *packet.UpdateSoftEnum) {
	if l.enums == nil {
		l.enums = map[string][]string{}
	}
	name := clip(p.EnumType, 256)
	if _, known := l.enums[name]; !known && len(l.enums) >= 1024 {
		return
	}
	options := clipAll(p.Options, 4096, 256)
	switch p.ActionType {
	case packet.SoftEnumActionSet:
		l.enums[name] = options
	case packet.SoftEnumActionAdd:
		for _, o := range options {
			if !slices.Contains(l.enums[name], o) && len(l.enums[name]) < 4096 {
				l.enums[name] = append(l.enums[name], o)
			}
		}
	case packet.SoftEnumActionRemove:
		l.enums[name] = slices.DeleteFunc(slices.Clone(l.enums[name]), func(o string) bool { return slices.Contains(options, o) })
	}
}

func (r *registry) setRules(rules []protocol.GameRule) {
	if r.rules == nil {
		r.rules = map[string]any{}
	}
	for _, g := range rules[:min(len(rules), 1024)] {
		if len(r.rules) < 1024 {
			r.rules[strings.ToLower(clip(g.Name, 256))] = g.Value
		}
	}
}

func (s *session) ruleOn(name string) bool {
	on, _ := s.registry.rules[name].(bool)
	return on
}

func (s *session) receiveRegistry(pk packet.Packet) (bool, error) {
	r := &s.registry
	switch p := pk.(type) {
	case *packet.ItemRegistry:
		s.setItems(p.Items)
	case *packet.DimensionData:
		r.setDimensions(p.Definitions)
	case *packet.VoxelShapes:
		r.setVoxels(protocol.VoxelShapes{Shapes: p.Shapes, NameMap: p.NameMap, CustomShapeCount: p.CustomShapeCount})
		s.checkShapes("VoxelShapes")
	case *packet.BiomeDefinitionList:
		r.setBiomes(p)
	case *packet.AvailableActorIdentifiers:
		if err := r.setActorKinds(p.SerialisedEntityIdentifiers); err != nil {
			s.problem("AvailableActorIdentifiers: %v", err)
		}
	case *packet.SyncActorProperty:
		if kind, defs := parsePropertyDefs(p.PropertyData); kind != "" && len(s.propertyDefs) < 1<<14 {
			if s.propertyDefs == nil {
				s.propertyDefs = map[string][]propertyDef{}
			}
			s.propertyDefs[kind] = defs
		}
	case *packet.CraftingData:
		r.setRecipes(p)
	case *packet.UnlockedRecipes:
		r.unlock(p)
	case *packet.CreativeContent:
		r.creative = r.creative[:0]
		for _, it := range p.Items[:min(len(p.Items), 1<<15)] {
			r.creative = append(r.creative, creativeItem{it.CreativeItemNetworkID, it.Item})
		}
	case *packet.TrimData:
		patterns, materials := []string{}, []string{}
		for _, t := range p.Patterns[:min(len(p.Patterns), 1024)] {
			patterns = append(patterns, clip(t.PatternID, 256))
		}
		for _, t := range p.Materials[:min(len(p.Materials), 1024)] {
			materials = append(materials, clip(t.MaterialID, 256))
		}
		r.trims = object{"patterns": patterns, "materials": materials}
	case *packet.AvailableCommands:
		r.commands = newCommandList(p)
		s.checkCommands(p)
	case *packet.UpdateSoftEnum:
		r.commands.soft(p)
	case *packet.SetCommandsEnabled:
		s.note("SetCommandsEnabled", object{"enabled": p.Enabled})
	case *packet.SimpleEvent:
		switch p.EventType {
		case packet.SimpleEventCommandsEnabled, packet.SimpleEventCommandsDisabled:
			s.note("SetCommandsEnabled", object{"enabled": p.EventType == packet.SimpleEventCommandsEnabled})
		default:
			s.note("SimpleEvent", object{"event": p.EventType})
		}
	case *packet.GameRulesChanged:
		r.setRules(p.GameRules)
	default:
		return false, nil
	}
	return true, nil
}

func (r *registry) setVoxels(v protocol.VoxelShapes) {
	r.voxels = len(v.Shapes)
	r.shapes = map[string]uint16{}
	for _, n := range v.NameMap[:min(len(v.NameMap), 1<<14)] {
		r.shapes[clip(n.Name, 256)] = n.ID
	}
}

func (r *registry) setRecipes(p *packet.CraftingData) {
	if p.ClearRecipes || r.recipes == nil {
		r.recipes, r.recipeIDs = map[string]int{}, nil
	}
	for kind, n := range map[string]int{"shaped": len(p.ShapedRecipes), "shapeless": len(p.ShapelessRecipes), "multi": len(p.MultiRecipes),
		"user_data_shapeless": len(p.UserDataShapelessRecipes), "shapeless_chemistry": len(p.ShapelessChemistryRecipes),
		"shaped_chemistry": len(p.ShapedChemistryRecipes), "smithing_transform": len(p.SmithingTransformRecipes),
		"smithing_trim": len(p.SmithingTrimRecipes), "potion": len(p.PotionRecipes), "potion_container": len(p.PotionContainerChangeRecipes)} {
		r.recipes[kind] += n
	}
	add := func(id string) {
		if len(r.recipeIDs) < 1<<14 {
			r.recipeIDs = append(r.recipeIDs, clip(id, 256))
		}
	}
	for _, x := range p.ShapedRecipes {
		add(x.RecipeID)
	}
	for _, x := range p.ShapelessRecipes {
		add(x.RecipeID)
	}
}

func (r *registry) unlock(p *packet.UnlockedRecipes) {
	if r.unlocked == nil || p.UnlockType == packet.UnlockedRecipesTypeRemoveAllUnlocked {
		r.unlocked = map[string]bool{}
	}
	for _, id := range p.Recipes[:min(len(p.Recipes), 1<<14)] {
		if p.UnlockType == packet.UnlockedRecipesTypeRemoveUnlocked {
			delete(r.unlocked, id)
		} else if len(r.unlocked) < 1<<14 {
			r.unlocked[clip(id, 256)] = true
		}
	}
}

// registryState tells the size of each registry. registryList has the contents.
func (s *session) registryState() object {
	r := &s.registry
	custom := 0
	for _, d := range r.items {
		if d.Custom {
			custom++
		}
	}
	return object{"blocks": len(s.customBlocks()), "items": len(r.items), "custom_items": custom, "biomes": len(r.biomes), "dimensions": len(r.dimensions),
		"entities": len(r.actorKinds), "entity_properties": len(s.propertyDefs), "recipes": r.recipes, "unlocked_recipes": len(r.unlocked),
		"creative_items": len(r.creative), "commands": len(r.commands.names), "command_enums": len(r.commands.enums), "voxel_shapes": r.voxels}
}

func (s *session) customBlocks() map[string]*customBlock {
	if s.registered == nil {
		return nil
	}
	return s.registered.blocks
}

// registryList answers one registry's contents. With a name it answers that
// entry alone, or nothing where the server has none of that name.
func (s *session) registryList(kind, name string) (any, error) {
	r := &s.registry
	switch kind {
	case "blocks":
		if name == "" {
			return slices.Sorted(maps.Keys(s.customBlocks())), nil
		}
		if b := s.customBlocks()[name]; b != nil {
			return b.describe(0), nil
		}
		return nil, nil
	case "items":
		if name == "" {
			out := []string{}
			for _, id := range slices.Sorted(maps.Keys(r.items)) {
				if r.items[id].Custom {
					out = append(out, id)
				}
			}
			return out, nil
		}
		if d := r.items[name]; d != nil {
			return d, nil
		}
		return nil, nil
	case "biomes":
		out := map[string]object{}
		for id, b := range r.biomes {
			row := object{"id": id, "name": b.Name, "temperature": b.Temperature, "downfall": b.Downfall, "water_color": hexColor(b.Water), "rain": b.Rain, "tags": b.Tags}
			if name != "" && b.Name == shortName(name) {
				return row, nil
			}
			out[strconv.Itoa(id)] = row
		}
		return unlessNamed(out, name), nil
	case "dimensions":
		all := maps.Clone(vanillaDimensions)
		maps.Copy(all, r.dimensions)
		out := map[string]dimension{}
		for id, d := range all {
			if name != "" && d.Name == name {
				return d, nil
			}
			out[strconv.Itoa(int(id))] = d
		}
		return unlessNamed(out, name), nil
	case "entities":
		if name == "" {
			return r.actorKinds, nil
		}
		k, ok := r.actorKinds[name]
		defs := s.propertyDefs[name]
		if !ok && defs == nil {
			return nil, nil
		}
		properties := []object{}
		for _, d := range defs {
			row := object{"name": d.name, "type": named([]string{"int", "float", "bool", "enum"}, int(d.kind))}
			if d.enum != nil {
				row["values"] = d.enum
			}
			properties = append(properties, row)
		}
		return object{"id": k.ID, "base": k.Base, "has_spawn_egg": k.SpawnEgg, "summonable": k.Summon, "registered": ok, "properties": properties}, nil
	case "commands":
		c := &r.commands
		if name == "" {
			return object{"names": c.names, "aliases": c.aliases, "descriptions": c.about, "enums": c.enums}, nil
		}
		if !slices.Contains(c.names, name) {
			return nil, nil
		}
		return object{"name": name, "aliases": c.aliases[name], "description": c.about[name]}, nil
	case "recipes":
		return object{"counts": r.recipes, "ids": r.recipeIDs, "unlocked": slices.Sorted(maps.Keys(r.unlocked))}, nil
	case "trims":
		return r.trims, nil
	case "rules":
		return r.rules, nil
	case "shapes":
		return r.shapes, nil
	case "packets":
		return coverageTable(), nil
	}
	return nil, unknownName("registry", kind, "blocks", "items", "biomes", "dimensions", "entities", "commands", "recipes", "trims", "rules", "shapes", "packets")
}

func unlessNamed(all any, name string) any {
	if name != "" {
		return nil
	}
	return all
}
