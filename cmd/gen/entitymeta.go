package main

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

const entityMetadataPath = "internal/entity/metadata_gen.go"

// metaBit is one flag of a byte that the game reads bit by bit. The game's
// accessors (isOnFire and the like) are code, not data, so the masks and
// names are hand-ported from azalea's metadata.rs, in its order.
type metaBit struct {
	mask uint8
	name string
}

// metaBitfields is keyed by the declaring class and the field. azalea gives
// Panda's bits to MAIN_GENE_ID, the first byte of the class; they belong to
// DATA_ID_FLAGS, as the game's Panda.getFlag reads them.
var metaBitfields = map[string][]metaBit{
	"Entity.DATA_SHARED_FLAGS_ID": {
		{0x1, "on_fire"}, {0x2, "shift_key_down"}, {0x8, "sprinting"}, {0x10, "swimming"},
		{0x40, "currently_glowing"}, {0x20, "invisible"}, {0x80, "fall_flying"},
	},
	"AbstractArrow.ID_FLAGS":                {{0x1, "crit_arrow"}, {0x2, "no_physics"}},
	"LivingEntity.DATA_LIVING_ENTITY_FLAGS": {{0x4, "auto_spin_attack"}, {0x1, "using_item"}},
	"ArmorStand.DATA_CLIENT_FLAGS": {
		{0x1, "small"}, {0x4, "show_arms"}, {0x8, "show_base_plate"}, {0x10, "marker"},
	},
	"Mob.DATA_MOB_FLAGS_ID":     {{0x1, "no_ai"}, {0x2, "left_handed"}, {0x4, "aggressive"}},
	"Bat.DATA_ID_FLAGS":         {{0x1, "resting"}},
	"IronGolem.DATA_FLAGS_ID":   {{0x1, "player_created"}},
	"SnowGolem.DATA_PUMPKIN_ID": {{0x10, "has_pumpkin"}},
	"Bee.DATA_FLAGS_ID":         {{0x8, "has_nectar"}, {0x4, "has_stung"}, {0x2, "rolling"}},
	"Fox.DATA_FLAGS_ID": {
		{0x1, "sitting"}, {0x40, "faceplanted"}, {0x80, "defending"}, {0x20, "sleeping"},
		{0x10, "pouncing"}, {0x4, "crouching"}, {0x8, "interested"},
	},
	"Panda.DATA_ID_FLAGS": {{0x2, "sneezing"}, {0x8, "sitting"}, {0x10, "on_back"}, {0x4, "rolling"}},
	"Sheep.DATA_WOOL_ID":  {{0x10, "sheared"}},
	"AbstractHorse.DATA_ID_FLAGS": {
		{0x2, "tamed"}, {0x10, "eating"}, {0x20, "standing"}, {0x8, "bred"},
	},
	"TamableAnimal.DATA_FLAGS_ID": {{0x4, "tame"}, {0x1, "in_sitting_pose"}},
	"Blaze.DATA_FLAGS_ID":         {{0x1, "charged"}},
	"Spider.DATA_FLAGS_ID":        {{0x1, "climbing"}},
}

// metaNodeNames are azalea's names for the game's classes, which prefix a
// field name that several classes declare (azalea's codegen does the same
// with the names burger gives).
var metaNodeNames = map[string]string{
	"Entity":                  "AbstractEntity",
	"LivingEntity":            "AbstractLiving",
	"Mob":                     "AbstractInsentient",
	"PathfinderMob":           "AbstractCreature",
	"AgeableMob":              "AbstractAgeable",
	"Animal":                  "AbstractAnimal",
	"TamableAnimal":           "AbstractTameable",
	"Monster":                 "AbstractMonster",
	"Raider":                  "AbstractRaider",
	"SpellcasterIllager":      "AbstractSpellcasterIllager",
	"Avatar":                  "AbstractAvatar",
	"Display":                 "AbstractDisplay",
	"VehicleEntity":           "AbstractVehicle",
	"ThrowableItemProjectile": "AbstractThrownItemProjectile",
	"ItemEntity":              "Item",
	"FallingBlockEntity":      "FallingBlock",
	"PrimedTnt":               "Tnt",
	"FireworkRocketEntity":    "FireworkRocket",
	"FishingHook":             "FishingBobber",
	"ThrownTrident":           "Trident",
	"MushroomCow":             "Mooshroom",
	"WitherBoss":              "Wither",
	"MinecartCommandBlock":    "CommandBlockMinecart",
	"MinecartFurnace":         "FurnaceMinecart",
	"LeashFenceKnotEntity":    "LeashKnot",
}

// metaAlwaysPrefixed are names too generic to stand alone, as in azalea
// (which also prefixes flags, as Panda's flags byte kept the name there).
var metaAlwaysPrefixed = map[string]bool{"state": true, "crouching": true, "shift_key_down": true, "flags": true}

type metaSlot struct {
	index      int
	serializer string
	javaName   string
	bits       []metaBit
	names      []string
}

type metaClass struct {
	javaName string
	goName   string
	node     string
	parent   *metaClass
	slots    []*metaSlot
	kinds    []int
}

func (c *metaClass) typeName() string { return c.goName + "Metadata" }

func (c *metaClass) chain() []*metaClass {
	var out []*metaClass
	for p := c; p != nil; p = p.parent {
		out = append(out, p)
	}
	slices.Reverse(out)
	return out
}

func (c *metaClass) allSlots() []*metaSlot {
	var out []*metaSlot
	for _, p := range c.chain() {
		out = append(out, p.slots...)
	}
	return out
}

func prettifyMetaField(name string) string {
	name = strings.TrimPrefix(name, "DATA_")
	name = strings.TrimSuffix(name, "_ID")
	name = strings.TrimPrefix(name, "ID_")
	name = strings.ToLower(name)
	return name
}

type metaType struct {
	goType string
	value  string
	conv   string
}

var metaTypes = map[string]metaType{
	"byte":                             {"uint8", "ByteValue", "uint8(x)"},
	"int":                              {"int32", "IntValue", "int32(x)"},
	"long":                             {"int64", "LongValue", "int64(x)"},
	"float":                            {"float32", "FloatValue", "float32(x)"},
	"string":                           {"string", "StringValue", "string(x)"},
	"component":                        {"chat.FormattedText", "FormattedTextValue", "x.Text"},
	"optional_component":               {"*chat.FormattedText", "OptionalFormattedTextValue", "x.Text"},
	"item_stack":                       {"item.ItemStack", "ItemStackValue", "x.Stack"},
	"boolean":                          {"bool", "BooleanValue", "bool(x)"},
	"rotations":                        {"Rotations", "Rotations", "x"},
	"block_pos":                        {"core.BlockPos", "BlockPosValue", "core.BlockPos(x)"},
	"optional_block_pos":               {"*core.BlockPos", "OptionalBlockPosValue", "x.Pos"},
	"direction":                        {"core.Direction", "DirectionValue", "core.Direction(x)"},
	"optional_living_entity_reference": {"*core.UUID", "OptionalLivingEntityReferenceValue", "x.UUID"},
	"block_state":                      {"block.State", "BlockStateValue", "block.State(x)"},
	"optional_block_state":             {"block.State", "OptionalBlockStateValue", "block.State(x)"},
	"particle":                         {"particle.Particle", "ParticleValue", "x.Particle"},
	"particles":                        {"[]particle.Particle", "ParticlesValue", "[]particle.Particle(x)"},
	"villager_data":                    {"VillagerData", "VillagerData", "x"},
	"optional_unsigned_int":            {"OptionalUnsignedInt", "OptionalUnsignedInt", "x"},
	"pose":                             {"Pose", "Pose", "x"},
	"optional_global_pos":              {"*core.GlobalPos", "OptionalGlobalPosValue", "x.Pos"},
	"sniffer_state":                    {"SnifferState", "SnifferState", "x"},
	"armadillo_state":                  {"ArmadilloState", "ArmadilloState", "x"},
	"copper_golem_state":               {"CopperGolemState", "CopperGolemState", "x"},
	"weathering_copper_state":          {"WeatheringCopperState", "WeatheringCopperState", "x"},
	"vector3":                          {"core.Vec3f32", "Vector3Value", "core.Vec3f32(x)"},
	"quaternion":                       {"Quaternion", "Quaternion", "x"},
	"resolvable_profile":               {"item.Profile", "ResolvableProfileValue", "x.Profile"},
	"humanoid_arm":                     {"HumanoidArm", "HumanoidArm", "x"},
	"dye_color":                        {"item.DyeColor", "DyeColorValue", "item.DyeColor(x)"},
}

func metaTypeOf(serializer string) (metaType, bool) {
	if t, ok := metaTypes[serializer]; ok {
		return t, true
	}
	if strings.HasSuffix(serializer, "_variant") {
		t := camel(serializer)
		return metaType{"data." + t, t + "Value", "data." + t + "(x)"}, true
	}
	return metaType{}, false
}

// metaEnums are the Go prefix of each enum serializer's values and the name
// of its zero value.
var metaEnums = map[string][2]string{
	"direction":               {"core.", "down"},
	"pose":                    {"Pose", "standing"},
	"sniffer_state":           {"Sniffer", "idling"},
	"armadillo_state":         {"Armadillo", "idle"},
	"copper_golem_state":      {"CopperGolem", "idle"},
	"weathering_copper_state": {"WeatheringCopper", "unaffected"},
	"humanoid_arm":            {"Arm", "left"},
	"dye_color":               {"item.Dye", "white"},
}

// metaDefault is the Go expression for a default the extractor rendered as
// text, or "" for the type's zero value. Data-driven registry holders
// (variants) default to id 0 as in azalea: their ids are the server's.
func metaDefault(serializer, text string, regs *registries) (string, error) {
	// numbers parses n comma-separated numbers, formatted for Go, and reports
	// whether all are zero.
	numbers := func(n int, float bool) ([]string, bool, error) {
		parts := strings.Split(text, ",")
		if len(parts) != n {
			return nil, false, fmt.Errorf("want %d numbers in %q", n, text)
		}
		zero := true
		for i, p := range parts {
			var v float64
			var err error
			if float {
				v, err = strconv.ParseFloat(p, 32)
				parts[i] = f32(float32(v))
			} else {
				var n int64
				n, err = strconv.ParseInt(p, 10, 32)
				v = float64(n)
			}
			if err != nil {
				return nil, false, err
			}
			zero = zero && v == 0
		}
		return parts, zero, nil
	}
	registryEntry := func(registry, name string) (string, error) {
		r := regs.get(registry)
		name = stripNamespace(name)
		if r == nil {
			return "", fmt.Errorf("no registry %s", registry)
		}
		if _, ok := r.index[name]; !ok {
			return "", fmt.Errorf("%s is not in registry %s", name, registry)
		}
		return "registry." + r.typeName + camel(name), nil
	}
	if e, ok := metaEnums[serializer]; ok {
		if text == e[1] {
			return "", nil
		}
		return e[0] + camel(text), nil
	}
	switch serializer {
	case "byte", "int", "long":
		v, err := strconv.ParseInt(text, 10, 64)
		if err != nil || v == 0 {
			return "", err
		}
		if serializer == "byte" {
			// Java bytes are signed; ByteValue holds the same bits unsigned.
			return strconv.FormatUint(uint64(uint8(int8(v))), 10), nil
		}
		return strconv.FormatInt(v, 10), nil
	case "float":
		v, err := strconv.ParseFloat(text, 32)
		if err != nil || v == 0 {
			return "", err
		}
		return f32(float32(v)), nil
	case "string":
		if text == "" {
			return "", nil
		}
		return strconv.Quote(text), nil
	case "component":
		return fmt.Sprintf("chat.FormattedText(chat.Text(%q))", text), nil
	case "optional_component":
		if text == "none" {
			return "", nil
		}
		return fmt.Sprintf("optionalText(%q)", text), nil
	case "item_stack":
		if text == "empty" {
			return "", nil
		}
		count, name, ok := strings.Cut(text, " ")
		if !ok {
			return "", fmt.Errorf("item stack %q", text)
		}
		kind, err := registryEntry("item", name)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("item.NewItemStack(%s, %s)", kind, count), nil
	case "boolean":
		if text == "true" {
			return "true", nil
		}
		return "", nil
	case "rotations":
		p, zero, err := numbers(3, true)
		if err != nil || zero {
			return "", err
		}
		return fmt.Sprintf("Rotations{X: %s, Y: %s, Z: %s}", p[0], p[1], p[2]), nil
	case "vector3":
		p, zero, err := numbers(3, true)
		if err != nil || zero {
			return "", err
		}
		return fmt.Sprintf("core.Vec3f32{X: %s, Y: %s, Z: %s}", p[0], p[1], p[2]), nil
	case "quaternion":
		p, zero, err := numbers(4, true)
		if err != nil || zero {
			return "", err
		}
		return fmt.Sprintf("Quaternion{X: %s, Y: %s, Z: %s, W: %s}", p[0], p[1], p[2], p[3]), nil
	case "block_pos":
		p, zero, err := numbers(3, false)
		if err != nil || zero {
			return "", err
		}
		return fmt.Sprintf("core.BlockPos{X: %s, Y: %s, Z: %s}", p[0], p[1], p[2]), nil
	case "optional_block_pos", "optional_living_entity_reference", "optional_unsigned_int", "optional_global_pos":
		if text != "none" {
			return "", fmt.Errorf("%s default %q is not none", serializer, text)
		}
		return "", nil
	case "block_state", "optional_block_state":
		if text == "none" {
			return "", nil
		}
		id, ok := strings.CutPrefix(text, "state:")
		if !ok {
			return "", fmt.Errorf("block state %q", text)
		}
		if id == "0" {
			return "", nil
		}
		return "block.State(" + id + ")", nil
	case "particle":
		kind, err := registryEntry("particle_type", text)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("particle.Particle{Kind: %s}", kind), nil
	case "particles":
		if text != "[]" {
			return "", fmt.Errorf("particles default %q is not empty", text)
		}
		return "", nil
	case "villager_data":
		parts := strings.Split(text, "/")
		if len(parts) != 3 {
			return "", fmt.Errorf("villager data %q", text)
		}
		kind, err := registryEntry("villager_type", parts[0])
		if err != nil {
			return "", err
		}
		profession, err := registryEntry("villager_profession", parts[1])
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("VillagerData{Kind: %s, Profession: %s, Level: %s}", kind, profession, parts[2]), nil
	case "resolvable_profile":
		return "", nil
	}
	if strings.HasSuffix(serializer, "_variant") {
		return "", nil
	}
	return "", fmt.Errorf("no default for serializer %s", serializer)
}

func buildMetaClasses(ext *extract, regs *registries) ([]*metaClass, map[string]*metaClass, error) {
	byJava := map[string]*metaClass{}
	goNames := map[string]bool{}
	used := map[string]bool{}
	for _, c := range ext.Classes {
		short := c.Name[strings.LastIndexAny(c.Name, ".$")+1:]
		mc := &metaClass{javaName: c.Name, goName: short}
		if goNames[short] {
			return nil, nil, fmt.Errorf("two entity classes are named %s", short)
		}
		goNames[short] = true
		mc.node = cmp.Or(metaNodeNames[short], short)
		key := short
		if i := strings.LastIndex(c.Name, "$"); i >= 0 {
			key = c.Name[strings.LastIndex(c.Name[:i], ".")+1:i] + "." + short
		}
		for _, f := range c.Fields {
			used[key+"."+f.Name] = true
			if f.Serializer < 0 || f.Serializer >= len(ext.Serializers) {
				return nil, nil, fmt.Errorf("class %s: field %s has an unknown serializer %d", c.Name, f.Name, f.Serializer)
			}
			s := &metaSlot{index: f.Index, serializer: ext.Serializers[f.Serializer], javaName: f.Name}
			if bits, ok := metaBitfields[key+"."+f.Name]; ok {
				if s.serializer != "byte" {
					return nil, nil, fmt.Errorf("bitfield %s.%s is a %s", key, f.Name, s.serializer)
				}
				s.bits = bits
			}
			if _, ok := metaTypeOf(s.serializer); !ok {
				return nil, nil, fmt.Errorf("class %s: no Go type for serializer %s", c.Name, s.serializer)
			}
			mc.slots = append(mc.slots, s)
		}
		byJava[c.Name] = mc
	}
	for key := range metaBitfields {
		if !used[key] {
			return nil, nil, fmt.Errorf("bitfield %s names no field of the jar", key)
		}
	}
	var classes []*metaClass
	for _, c := range ext.Classes {
		mc := byJava[c.Name]
		if c.Parent != "" {
			p, ok := byJava[c.Parent]
			if !ok {
				return nil, nil, fmt.Errorf("class %s: unknown parent %s", c.Name, c.Parent)
			}
			mc.parent = p
		}
		classes = append(classes, mc)
	}
	for i, e := range ext.Entities {
		mc, ok := byJava[e.Class]
		if !ok {
			return nil, nil, fmt.Errorf("entity %s: unknown class %s", e.Name, e.Class)
		}
		mc.kinds = append(mc.kinds, i)
	}
	depth := func(c *metaClass) int { return len(c.chain()) }
	slices.SortFunc(classes, func(a, b *metaClass) int {
		return cmp.Or(cmp.Compare(depth(a), depth(b)), strings.Compare(a.goName, b.goName))
	})
	if err := nameMetaFields(classes, regs); err != nil {
		return nil, nil, err
	}
	return classes, byJava, nil
}

// nameMetaFields follows azalea's codegen: a field takes the game's field
// name without DATA_, _ID and ID_, a name that more than one class declares
// (or that is an entity kind's name) is prefixed with the class's azalea
// name, and type becomes kind.
func nameMetaFields(classes []*metaClass, regs *registries) error {
	count := map[string]int{}
	for _, c := range classes {
		for _, s := range c.slots {
			if s.bits != nil {
				for _, b := range s.bits {
					count[b.name]++
				}
			} else {
				count[prettifyMetaField(s.javaName)]++
			}
		}
	}
	kindNames := map[string]bool{}
	for _, k := range regs.get("entity_type").entries {
		kindNames[k] = true
	}
	name := func(c *metaClass, raw string) string {
		renamed := raw
		if raw == "type" {
			renamed = "kind"
		}
		if count[raw] > 1 || metaAlwaysPrefixed[raw] || kindNames[raw] {
			return c.node + camel(renamed)
		}
		return camel(renamed)
	}
	for _, c := range classes {
		for _, s := range c.slots {
			if s.bits != nil {
				for _, b := range s.bits {
					s.names = append(s.names, name(c, b.name))
				}
			} else {
				s.names = []string{name(c, prettifyMetaField(s.javaName))}
			}
		}
	}
	for _, c := range classes {
		seen := map[string]bool{}
		for _, s := range c.allSlots() {
			for _, n := range s.names {
				if seen[n] {
					return fmt.Errorf("class %s has two fields named %s", c.javaName, n)
				}
				seen[n] = true
			}
		}
	}
	return nil
}

type metaImports map[string]bool

func (im metaImports) note(expr string) {
	for _, pkg := range []string{"chat", "item", "core", "block", "particle", "registry", "data"} {
		if strings.Contains(expr, pkg+".") {
			im[pkg] = true
		}
	}
}

func genEntityMetadata(w *writer, ext *extract, regs *registries) error {
	classes, byJava, err := buildMetaClasses(ext, regs)
	if err != nil {
		return err
	}
	kinds := regs.get("entity_type")
	if len(ext.Entities) != len(kinds.entries) {
		return fmt.Errorf("the jar has %d entity types, the reports %d", len(ext.Entities), len(kinds.entries))
	}

	// defaults[class][slot index] is the most common default among the
	// kinds whose chain has the class; kinds that differ set their own.
	type slotKey struct {
		class *metaClass
		index int
	}
	votes := map[slotKey]map[string]int{}
	kindDefaults := make([]map[int]string, len(ext.Entities))
	for i, e := range ext.Entities {
		c := byJava[e.Class]
		slots := c.allSlots()
		if len(e.Defaults) == 0 {
			continue
		}
		if len(e.Defaults) != len(slots) {
			return fmt.Errorf("entity %s: %d defaults for %d fields", e.Name, len(e.Defaults), len(slots))
		}
		kindDefaults[i] = map[int]string{}
		for _, owner := range c.chain() {
			for _, s := range owner.slots {
				text := e.Defaults[s.index]
				expr, err := metaDefault(s.serializer, text, regs)
				if err != nil {
					return fmt.Errorf("entity %s field %s: %w", e.Name, s.javaName, err)
				}
				if s.bits != nil {
					expr = text
				}
				kindDefaults[i][s.index] = expr
				k := slotKey{owner, s.index}
				if votes[k] == nil {
					votes[k] = map[string]int{}
				}
				votes[k][expr]++
			}
		}
	}
	classDefault := func(c *metaClass, s *metaSlot) (string, bool) {
		v := votes[slotKey{c, s.index}]
		if len(v) == 0 {
			return "", false
		}
		best := ""
		bestN := -1
		for _, expr := range slices.Sorted(maps.Keys(v)) {
			if v[expr] > bestN {
				best, bestN = expr, v[expr]
			}
		}
		return best, true
	}
	assign := func(b *writer, im metaImports, s *metaSlot, expr string) error {
		if s.bits != nil {
			n, err := strconv.ParseUint(expr, 10, 8)
			if err != nil {
				return fmt.Errorf("bitfield default %q: %w", expr, err)
			}
			for i, bit := range s.bits {
				if uint8(n)&bit.mask != 0 {
					b.p("m.%s = true", s.names[i])
				}
			}
			return nil
		}
		if expr == "" {
			return nil
		}
		im.note(expr)
		b.p("m.%s = %s", s.names[0], expr)
		return nil
	}

	im := metaImports{}
	body := &writer{}
	for _, c := range classes {
		body.p("type %s struct {", c.typeName())
		if c.parent != nil {
			body.p("%s", c.parent.typeName())
		}
		for _, s := range c.slots {
			t, _ := metaTypeOf(s.serializer)
			if s.bits != nil {
				for _, n := range s.names {
					body.p("%s bool", n)
				}
				continue
			}
			im.note(t.goType)
			body.p("%s %s", s.names[0], t.goType)
		}
		body.p("}")
		body.p("")
		body.p("func (m *%s) As%s() *%s { return m }", c.typeName(), c.goName, c.typeName())
		body.p("")
		own := &writer{}
		for _, s := range c.slots {
			if expr, ok := classDefault(c, s); ok {
				if err := assign(own, im, s, expr); err != nil {
					return err
				}
			} else if s.serializer == "component" {
				own.p("m.%s = chat.FormattedText(chat.Text(\"\"))", s.names[0])
				im["chat"] = true
			}
		}
		if own.buf.Len() > 0 || c.parent == nil {
			body.p("func (m *%s) initDefaults() {", c.typeName())
			if c.parent != nil {
				body.p("m.%s.initDefaults()", c.parent.typeName())
			}
			body.buf.Write(own.buf.Bytes())
			body.p("}")
			body.p("")
		}
		if len(c.slots) == 0 {
			continue
		}
		body.p("func (m *%s) applyItem(index uint8, v DataValue) error {", c.typeName())
		body.p("switch index {")
		for _, s := range c.slots {
			t, _ := metaTypeOf(s.serializer)
			body.p("case %d:", s.index)
			if s.bits != nil {
				body.p("x, ok := v.(ByteValue)")
				body.p("if !ok {")
				body.p("return wrongType(v, index, %q)", "<bitfield>")
				body.p("}")
				for i, bit := range s.bits {
					body.p("m.%s = x&%#x != 0", s.names[i], bit.mask)
				}
				continue
			}
			body.p("x, ok := v.(%s)", t.value)
			body.p("if !ok {")
			body.p("return wrongType(v, index, %q)", s.names[0])
			body.p("}")
			im.note(t.conv)
			body.p("m.%s = %s", s.names[0], t.conv)
		}
		if c.parent != nil && len(c.parent.allSlots()) > 0 {
			body.p("default:")
			body.p("if index < %d {", c.slots[0].index)
			body.p("return m.%s.applyItem(index, v)", c.parent.typeName())
			body.p("}")
		}
		body.p("}")
		body.p("return nil")
		body.p("}")
		body.p("")
	}

	body.p("var metadataConstructors = [registry.NumEntityKind]func() Metadata{")
	im["registry"] = true
	kf := &writer{}
	for i, e := range ext.Entities {
		c := byJava[e.Class]
		ident := "registry." + kinds.typeName + camel(kinds.entries[i])
		var overrides []string
		if kindDefaults[i] != nil {
			for _, owner := range c.chain() {
				for _, s := range owner.slots {
					expr := kindDefaults[i][s.index]
					if def, _ := classDefault(owner, s); def == expr {
						continue
					}
					ow := &writer{}
					if s.bits != nil {
						for _, n := range s.names {
							ow.p("m.%s = false", n)
						}
					}
					if err := assign(ow, im, s, expr); err != nil {
						return err
					}
					if s.bits == nil && expr == "" {
						t, _ := metaTypeOf(s.serializer)
						ow.p("var zero %s", t.goType)
						ow.p("m.%s = zero", s.names[0])
					}
					overrides = append(overrides, ow.buf.String())
				}
			}
		}
		if len(overrides) == 0 {
			body.p("%s: func() Metadata { m := &%s{}; m.initDefaults(); return m },", ident, c.typeName())
			continue
		}
		fn := "new" + camel(kinds.entries[i]) + "Metadata"
		body.p("%s: %s,", ident, fn)
		kf.p("func %s() Metadata {", fn)
		kf.p("m := &%s{}", c.typeName())
		kf.p("m.initDefaults()")
		for _, o := range overrides {
			kf.buf.WriteString(o)
		}
		kf.p("return m")
		kf.p("}")
		kf.p("")
	}
	body.p("}")
	body.p("")

	w.p("package entity")
	w.p("")
	w.p("import (")
	paths := map[string]string{
		"block":    "azaleajs/internal/block",
		"chat":     "azaleajs/internal/chat",
		"core":     "azaleajs/internal/core",
		"item":     "azaleajs/internal/item",
		"particle": "azaleajs/internal/particle",
		"registry": "azaleajs/internal/registry",
		"data":     "azaleajs/internal/registry/data",
	}
	for _, pkg := range slices.Sorted(maps.Keys(im)) {
		w.p("%q", paths[pkg])
	}
	w.p(")")
	w.p("")
	w.buf.Write(body.buf.Bytes())
	w.buf.Write(kf.buf.Bytes())
	return nil
}
