package item

import (
	"cmp"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math"
	"reflect"
	"slices"
	"strings"
	"unicode/utf16"

	"azaleajs/internal/auth"
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/core/codec"
	"azaleajs/internal/nbt"
	"azaleajs/internal/nbt/jsonvalue"
	"azaleajs/internal/registry/data"
)

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

// The hash of each value is azalea's ChecksumOps: CRC32C over a type byte and
// the value, with maps and lists combining their entries' hashes.
func crc(parts ...[]byte) uint32 {
	var c uint32
	for _, p := range parts {
		c = crc32.Update(c, castagnoli, p)
	}
	return c
}

func le32(v uint32) []byte { return binary.LittleEndian.AppendUint32(nil, v) }

func hashEmpty() uint32 { return crc([]byte{1}) }

func hashByte(v int8) uint32 { return crc([]byte{6, byte(v)}) }
func hashShort(v int16) uint32 {
	return crc([]byte{7}, binary.LittleEndian.AppendUint16(nil, uint16(v)))
}
func hashInt(v int32) uint32 { return crc([]byte{8}, le32(uint32(v))) }
func hashLong(v int64) uint32 {
	return crc([]byte{9}, binary.LittleEndian.AppendUint64(nil, uint64(v)))
}
func hashFloat(v float32) uint32 { return crc([]byte{10}, le32(math.Float32bits(v))) }
func hashDouble(v float64) uint32 {
	return crc([]byte{11}, binary.LittleEndian.AppendUint64(nil, math.Float64bits(v)))
}

func hashBool(v bool) uint32 {
	if v {
		return crc([]byte{13, 1})
	}
	return crc([]byte{13, 0})
}

func hashString(s string) uint32 {
	units := utf16.Encode([]rune(s))
	b := make([]byte, 0, 5+2*len(units))
	b = append(b, 12)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(units)))
	for _, u := range units {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return crc(b)
}

type hashEntry struct{ key, value uint32 }

func hashMap(entries []hashEntry) uint32 {
	sorted := slices.Clone(entries)
	slices.SortFunc(sorted, func(a, b hashEntry) int {
		return cmp.Or(cmp.Compare(a.key, b.key), cmp.Compare(a.value, b.value))
	})
	b := make([]byte, 0, 2+8*len(sorted))
	b = append(b, 2)
	for _, e := range sorted {
		b = binary.LittleEndian.AppendUint32(b, e.key)
		b = binary.LittleEndian.AppendUint32(b, e.value)
	}
	return crc(append(b, 3))
}

func hashList(items []uint32) uint32 {
	b := make([]byte, 0, 2+4*len(items))
	b = append(b, 4)
	for _, h := range items {
		b = binary.LittleEndian.AppendUint32(b, h)
	}
	return crc(append(b, 5))
}

func hashEach[T any](values []T, hash func(T) uint32) uint32 {
	items := make([]uint32, len(values))
	for i, v := range values {
		items[i] = hash(v)
	}
	return hashList(items)
}

func hashIntList(v []int32) uint32 {
	b := []byte{16}
	for _, i := range v {
		b = binary.LittleEndian.AppendUint32(b, uint32(i))
	}
	return crc(append(b, 17))
}

func emptyMap() uint32 { return hashMap(nil) }

func field(key string, value uint32) hashEntry { return hashEntry{hashString(key), value} }

// encoder hashes values the way azalea-codec writes them through
// ChecksumOps.
type encoder struct {
	registries *data.RegistryHolder
}

// codecEncoder is a type whose codec form is not its plain struct form.
type codecEncoder interface {
	encodeCodec(e *encoder) (uint32, error)
}

// codecMapEncoder is a type that is flattened into the map around it.
type codecMapEncoder interface {
	encodeCodecEntries(e *encoder) ([]hashEntry, error)
}

// codecDefaultable is a type whose optional fields are left out when they
// equal some value other than the zero one.
type codecDefaultable interface {
	isCodecDefault() bool
}

type registryNamer interface {
	Name() string
	Valid() bool
}

type dataKind interface {
	RegistryName() string
}

var (
	formattedTextType = reflect.TypeFor[chat.FormattedText]()
	identifierType    = reflect.TypeFor[core.Identifier]()
	uuidType          = reflect.TypeFor[core.UUID]()
	blockPosType      = reflect.TypeFor[core.BlockPos]()
	nbtCompoundType   = reflect.TypeFor[nbt.Compound]()
	profilePropsType  = reflect.TypeFor[[]auth.ProfileProperty]()
	gameProfileType   = reflect.TypeFor[auth.GameProfile]()
	opType            = reflect.TypeFor[core.AttributeModifierOperation]()
	customSoundType   = reflect.TypeFor[core.CustomSound]()
	globalPosType     = reflect.TypeFor[core.GlobalPos]()
)

func (e *encoder) encode(v reflect.Value) (uint32, error) {
	t := v.Type()
	switch {
	case t == formattedTextType:
	case t.Kind() == reflect.Pointer || t.Kind() == reflect.Interface:
		if v.IsNil() {
			return hashEmpty(), nil
		}
		return e.encode(v.Elem())
	}
	if v.CanInterface() {
		switch c := v.Interface().(type) {
		case codecEncoder:
			return c.encodeCodec(e)
		case ConsumeEffect:
			return consumeEffectEncode(e, c)
		}
	}
	switch t {
	case formattedTextType:
		if v.IsNil() {
			return hashString(""), nil
		}
		return hashChat(v.Interface().(chat.FormattedText)), nil
	case identifierType:
		return hashString(v.Interface().(core.Identifier).String()), nil
	case uuidType:
		id := v.Interface().(core.UUID)
		items := make([]uint32, 4)
		for i := range items {
			items[i] = hashLong(int64(binary.BigEndian.Uint32(id[i*4:])))
		}
		return hashList(items), nil
	case blockPosType:
		p := v.Interface().(core.BlockPos)
		return hashIntList([]int32{p.X, p.Y, p.Z}), nil
	case nbtCompoundType:
		return hashNBT(v.Interface().(nbt.Compound)), nil
	case profilePropsType:
		return hashProfileProperties(v.Interface().([]auth.ProfileProperty)), nil
	case gameProfileType:
		return hashMap(gameProfileEntries(v.Interface().(auth.GameProfile))), nil
	case opType:
		return hashString(v.Interface().(core.AttributeModifierOperation).String()), nil
	case customSoundType:
		s := v.Interface().(core.CustomSound)
		r := hashEmpty()
		if s.Range != nil {
			r = hashFloat(*s.Range)
		}
		return hashMap([]hashEntry{field("sound_id", hashString(s.SoundID.String())), field("range", r)}), nil
	case globalPosType:
		p := v.Interface().(core.GlobalPos)
		return hashMap([]hashEntry{
			field("dimension", hashString(p.Dimension.String())),
			field("pos", hashIntList([]int32{p.Pos.X, p.Pos.Y, p.Pos.Z})),
		}), nil
	}
	if v.CanInterface() {
		switch x := v.Interface().(type) {
		case namedEnum:
			return hashString(enumCodecName(x, int32(v.Int()))), nil
		case registryNamer:
			return hashString("minecraft:" + x.Name()), nil
		case dataKind:
			return e.dataName(x.RegistryName(), uint32(v.Uint()))
		}
	}
	if name := t.Name(); t.Kind() == reflect.Struct && t.PkgPath() == "azaleajs/internal/registry" {
		switch {
		case strings.HasPrefix(name, "Holder["):
			return e.holder(v)
		case strings.HasPrefix(name, "HolderSet["):
			return e.holderSet(v)
		}
	}
	if t.Kind() == reflect.Struct && t.PkgPath() == "azaleajs/internal/core" && strings.HasPrefix(t.Name(), "Filterable[") {
		raw, err := e.encode(v.FieldByName("Raw"))
		if err != nil {
			return 0, err
		}
		entries := []hashEntry{field("raw", raw)}
		if f := v.FieldByName("Filtered"); !f.IsNil() {
			h, err := e.encode(f.Elem())
			if err != nil {
				return 0, err
			}
			entries = append(entries, field("filtered", h))
		}
		return hashMap(entries), nil
	}
	if t.Kind() == reflect.Struct && t.PkgPath() == "azaleajs/internal/item" && strings.HasPrefix(t.Name(), "DataHolder[") {
		return e.holder(v)
	}
	switch t.Kind() {
	case reflect.Struct:
		entries, transparent, err := e.structEntries(v)
		if err != nil {
			return 0, err
		}
		if transparent != nil {
			return *transparent, nil
		}
		return hashMap(entries), nil
	case reflect.Slice, reflect.Array:
		items := make([]uint32, v.Len())
		for i := range items {
			h, err := e.encode(v.Index(i))
			if err != nil {
				return 0, err
			}
			items[i] = h
		}
		return hashList(items), nil
	case reflect.Bool:
		return hashBool(v.Bool()), nil
	case reflect.Int8, reflect.Uint8:
		return hashByte(int8(v.Convert(reflect.TypeFor[int64]()).Int())), nil
	case reflect.Int16:
		return hashShort(int16(v.Int())), nil
	case reflect.Int32:
		return hashInt(int32(v.Int())), nil
	case reflect.Uint16:
		return hashInt(int32(v.Uint())), nil
	case reflect.Int64:
		return hashLong(v.Int()), nil
	case reflect.Uint32:
		return hashLong(int64(v.Uint())), nil
	case reflect.Float32:
		return hashFloat(float32(v.Float())), nil
	case reflect.Float64:
		return hashDouble(v.Float()), nil
	case reflect.String:
		return hashString(v.String()), nil
	}
	return 0, fmt.Errorf("item: no codec for %s", t)
}

func (e *encoder) dataName(registry string, id uint32) (uint32, error) {
	if e.registries == nil {
		return 0, fmt.Errorf("item: no registries to name %s entry %d", registry, id)
	}
	key, ok := e.registries.ProtocolIDToIdentifier(core.NewIdentifier(registry), id)
	if !ok {
		return 0, fmt.Errorf("item: unknown %s entry %d", registry, id)
	}
	return hashString(key.String()), nil
}

func (e *encoder) holder(v reflect.Value) (uint32, error) {
	if d := v.FieldByName("Direct"); !d.IsNil() {
		return e.encode(d.Elem())
	}
	return e.encode(v.FieldByName("Reference"))
}

func (e *encoder) holderSet(v reflect.Value) (uint32, error) {
	if v.FieldByName("Named").Bool() {
		return hashString(v.FieldByName("Key").Interface().(core.Identifier).String()), nil
	}
	contents := v.FieldByName("Contents")
	if contents.Len() == 1 {
		return e.encode(contents.Index(0))
	}
	return e.encode(contents)
}

type fieldTag struct {
	name        string
	optional    bool
	hasDefault  bool
	flatten     bool
	transparent bool
	compact     bool
	inline      bool
}

func parseFieldTag(f reflect.StructField) (fieldTag, bool) {
	tag, ok := f.Tag.Lookup("codec")
	if !ok {
		return fieldTag{}, false
	}
	parts := strings.Split(tag, ",")
	ft := fieldTag{name: parts[0]}
	for _, p := range parts[1:] {
		switch {
		case p == "optional":
			ft.optional = true
		case strings.HasPrefix(p, "default"):
			ft.hasDefault = true
		case p == "flatten":
			ft.flatten = true
		case p == "transparent":
			ft.transparent = true
		case p == "compact":
			ft.compact = true
		case p == "inline":
			ft.inline = true
		}
	}
	return ft, true
}

// codecDefaults is the value whose fields a "default" tag compares against:
// the type's initCodecDefaults, which are azalea's codec defaults.
func codecDefaults(t reflect.Type) reflect.Value {
	p := reflect.New(t)
	if d, ok := p.Interface().(interface{ initCodecDefaults() }); ok {
		d.initCodecDefaults()
	}
	return p.Elem()
}

// isDefault is azalea-codec's Defaultable: zero numbers, false, empty lists,
// None, empty direct holder sets and types with their own notion.
func isDefault(v reflect.Value) bool {
	if v.CanInterface() {
		if d, ok := v.Interface().(codecDefaultable); ok {
			return d.isCodecDefault()
		}
	}
	switch v.Kind() {
	case reflect.Slice, reflect.Map:
		return v.Len() == 0
	case reflect.Struct:
		if strings.HasPrefix(v.Type().Name(), "HolderSet[") {
			return !v.FieldByName("Named").Bool() && v.FieldByName("Contents").Len() == 0
		}
	}
	return v.IsZero()
}

// structEntries is the map entries of a struct, or the value of its
// transparent field.
func (e *encoder) structEntries(v reflect.Value) ([]hashEntry, *uint32, error) {
	t := v.Type()
	var defaults reflect.Value
	var entries []hashEntry
	for i := range t.NumField() {
		f := t.Field(i)
		ft, ok := parseFieldTag(f)
		if !ok {
			return nil, nil, fmt.Errorf("item: %s.%s has no codec tag", t, f.Name)
		}
		fv := v.Field(i)
		if ft.transparent {
			var h uint32
			var err error
			if ft.compact && fv.Len() == 1 {
				h, err = e.encode(fv.Index(0))
			} else {
				h, err = e.encode(fv)
			}
			return nil, &h, err
		}
		if ft.flatten {
			flat, err := e.flatten(fv)
			if err != nil {
				return nil, nil, err
			}
			entries = append(entries, flat...)
			continue
		}
		if ft.optional {
			if ft.hasDefault {
				if !defaults.IsValid() {
					defaults = codecDefaults(t)
				}
				if valuesEqual(fv, defaults.Field(i)) {
					continue
				}
			} else if isDefault(fv) {
				continue
			}
		}
		h, err := e.encode(fv)
		if err != nil {
			return nil, nil, err
		}
		entries = append(entries, field(ft.name, h))
	}
	return entries, nil, nil
}

func (e *encoder) flatten(v reflect.Value) ([]hashEntry, error) {
	if v.CanInterface() {
		if m, ok := v.Interface().(codecMapEncoder); ok {
			return m.encodeCodecEntries(e)
		}
	}
	if v.Type() == nbtCompoundType {
		return nbtEntries(v.Interface().(nbt.Compound)), nil
	}
	entries, transparent, err := e.structEntries(v)
	if err != nil {
		return nil, err
	}
	if transparent != nil {
		return nil, fmt.Errorf("item: cannot flatten transparent %s", v.Type())
	}
	return entries, nil
}

func hashNBT(t nbt.Tag) uint32 {
	switch x := t.(type) {
	case nbt.Byte:
		return hashByte(int8(x))
	case nbt.Short:
		return hashShort(int16(x))
	case nbt.Int:
		return hashInt(int32(x))
	case nbt.Long:
		return hashLong(int64(x))
	case nbt.Float:
		return hashFloat(float32(x))
	case nbt.Double:
		return hashDouble(float64(x))
	case nbt.String:
		return hashString(string(x))
	case nbt.ByteArray:
		return hashEach(x, func(b byte) uint32 { return hashByte(int8(b)) })
	case nbt.IntArray:
		return hashEach(x, hashInt)
	case nbt.LongArray:
		return hashEach(x, hashLong)
	case nbt.List:
		return hashEach(x.Elements, func(el nbt.Tag) uint32 {
			if c, ok := el.(nbt.Compound); ok && x.ElementID == nbt.CompoundID && len(c) == 1 && c[0].Name == "" {
				el = c[0].Value
			}
			return hashNBT(el)
		})
	case nbt.Compound:
		return hashMap(nbtEntries(x))
	}
	return hashEmpty()
}

func nbtEntries(c nbt.Compound) []hashEntry {
	entries := make([]hashEntry, len(c))
	for i, e := range c {
		entries[i] = field(e.Name, hashNBT(e.Value))
	}
	return entries
}

// hashChat hashes a component from its JSON form, which has its structure
// and booleans, and its NBT form, which has the kinds of its numbers.
func hashChat(t chat.FormattedText) uint32 {
	return hashChatValue(chat.ToJSON(t), chat.ToNBT(t))
}

func hashChatValue(j any, n nbt.Tag) uint32 {
	switch x := j.(type) {
	case string:
		return hashString(x)
	case bool:
		return hashBool(x)
	case int64, uint64, float64:
		return hashNBT(n)
	case []any:
		items := make([]uint32, len(x))
		elements := nbtListElements(n)
		for i, el := range x {
			var tag nbt.Tag
			if i < len(elements) {
				tag = elements[i]
			}
			if c, ok := tag.(nbt.Compound); ok && len(c) == 1 && c[0].Name == "" {
				if _, isObject := el.(*jsonvalue.Object); !isObject {
					tag = c[0].Value
				}
			}
			items[i] = hashChatValue(el, tag)
		}
		return hashList(items)
	case *jsonvalue.Object:
		c, _ := n.(nbt.Compound)
		var entries []hashEntry
		for k, v := range x.All() {
			// azalea writes a selector's missing separator as an empty
			// value, which the Go encoder gives as an empty object.
			if o, ok := v.(*jsonvalue.Object); ok && k == "separator" && o.Len() == 0 && x.Has("selector") {
				entries = append(entries, field(k, hashEmpty()))
				continue
			}
			tag, _ := c.Get(k)
			entries = append(entries, field(k, hashChatValue(v, tag)))
		}
		return hashMap(entries)
	}
	return hashEmpty()
}

// nbtListElements is the elements of a list as they are, or of an array.
func nbtListElements(t nbt.Tag) []nbt.Tag {
	if l, ok := t.(nbt.List); ok {
		return l.Elements
	}
	elements, _ := codec.List(t, nil)
	return elements
}

// hashProfileProperties follows azalea, whose SerializableProfileProperties
// is a struct with one field "list" and so is a map, not a list.
func hashProfileProperties(props []auth.ProfileProperty) uint32 {
	items := make([]uint32, len(props))
	for i, p := range props {
		entries := []hashEntry{field("name", hashString(p.Name)), field("value", hashString(p.Value))}
		if p.Signature != nil {
			entries = append(entries, field("signature", hashString(*p.Signature)))
		}
		items[i] = hashMap(entries)
	}
	return hashMap([]hashEntry{field("list", hashList(items))})
}

func uuidHash(id core.UUID) uint32 {
	h, _ := (&encoder{}).encode(reflect.ValueOf(id))
	return h
}

func gameProfileEntries(p auth.GameProfile) []hashEntry {
	entries := []hashEntry{field("id", uuidHash(p.UUID)), field("name", hashString(p.Name))}
	if len(p.Properties) > 0 {
		entries = append(entries, field("properties", hashProfileProperties(p.Properties)))
	}
	return entries
}

func (p Profile) encodeCodec(e *encoder) (uint32, error) {
	var entries []hashEntry
	if p.Full != nil {
		entries = gameProfileEntries(*p.Full)
	} else {
		partial, _, err := e.structEntries(reflect.ValueOf(p.Partial))
		if err != nil {
			return 0, err
		}
		entries = partial
	}
	skin, _, err := e.structEntries(reflect.ValueOf(p.Skin))
	if err != nil {
		return 0, err
	}
	return hashMap(append(entries, skin...)), nil
}

func (s ItemStack) encodeCodec(e *encoder) (uint32, error) {
	if s.IsEmpty() {
		return emptyMap(), nil
	}
	entries := []hashEntry{
		field("id", hashString("minecraft:"+s.Kind.Name())),
		field("count", hashInt(s.Count)),
	}
	if !s.Components.IsEmpty() {
		h, err := s.Components.encodeCodec(e)
		if err != nil {
			return 0, err
		}
		entries = append(entries, field("components", h))
	}
	return hashMap(entries), nil
}

func (p DataComponentPatch) encodeCodec(e *encoder) (uint32, error) {
	entries := make([]hashEntry, 0, p.Len())
	for _, entry := range p.entries {
		name := "minecraft:" + entry.Kind.Name()
		if entry.Value == nil {
			entries = append(entries, field("!"+name, emptyMap()))
			continue
		}
		h, err := e.encode(reflect.ValueOf(entry.Value))
		if err != nil {
			return 0, err
		}
		entries = append(entries, field(name, h))
	}
	return hashMap(entries), nil
}

func (d AttributeModifierDisplay) isCodecDefault() bool { return d.Kind == DisplayDefault }

func (d AttributeModifierDisplay) encodeCodec(*encoder) (uint32, error) {
	switch d.Kind {
	case DisplayHidden:
		return hashString("hidden"), nil
	case DisplayOverride:
		return hashMap([]hashEntry{field("text", hashChatOrEmpty(d.Text))}), nil
	default:
		return hashString("default"), nil
	}
}

func hashChatOrEmpty(t chat.FormattedText) uint32 {
	if t == nil {
		return hashString("")
	}
	return hashChat(t)
}

func (m BlockStateValueMatcher) encodeCodec(*encoder) (uint32, error) {
	if !m.Range {
		return hashMap([]hashEntry{field("value", hashString(m.Value))}), nil
	}
	opt := func(s *string) uint32 {
		if s == nil {
			return hashEmpty()
		}
		return hashString(*s)
	}
	return hashMap([]hashEntry{field("min", opt(m.Min)), field("max", opt(m.Max))}), nil
}

func (v ResolvableInt) encodeCodec(*encoder) (uint32, error) {
	if v.IsReference {
		return hashMap([]hashEntry{field("context_int_provider", hashString(v.Reference.String()))}), nil
	}
	return hashMap([]hashEntry{field("value", hashInt(v.Value))}), nil
}

func (v ResolvableFloat) encodeCodec(*encoder) (uint32, error) {
	if v.IsReference {
		return hashMap([]hashEntry{field("context_float_provider", hashString(v.Reference.String()))}), nil
	}
	return hashMap([]hashEntry{field("value", hashFloat(v.Value))}), nil
}

func (l EnchantmentLevels) encodeCodec(e *encoder) (uint32, error) {
	entries := make([]hashEntry, len(l))
	for i, level := range l {
		k, err := e.dataName(level.Enchantment.RegistryName(), uint32(level.Enchantment))
		if err != nil {
			return 0, err
		}
		entries[i] = hashEntry{k, hashInt(level.Level)}
	}
	return hashMap(entries), nil
}

func (b BlockState) encodeCodec(*encoder) (uint32, error) {
	entries := make([]hashEntry, len(b.Properties))
	for i, p := range b.Properties {
		entries[i] = field(p.Key, hashString(p.Value))
	}
	return hashMap(entries), nil
}

func (a OverrideArmorAsset) encodeCodec(*encoder) (uint32, error) {
	return hashList([]uint32{hashString(a.Material.String()), hashString(a.Suffix)}), nil
}

func consumeEffectEncode(e *encoder, c ConsumeEffect) (uint32, error) {
	var entries []hashEntry
	if _, unit := c.(ClearAllEffects); !unit {
		fields, _, err := e.structEntries(reflect.ValueOf(c))
		if err != nil {
			return 0, err
		}
		entries = fields
	}
	entries = append(entries, field("type", hashString(c.ConsumeEffectKind().Name())))
	return hashMap(entries), nil
}

// Checksum is the hash vanilla puts in a HashedStack for a component value,
// following azalea's DataComponent::checksum. Data registry entries are
// named through registries, which may be nil when c has none.
func Checksum(c Component, registries *data.RegistryHolder) (uint32, error) {
	e := &encoder{registries: registries}
	return e.encode(reflect.ValueOf(c))
}
