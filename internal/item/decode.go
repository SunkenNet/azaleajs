package item

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"sync"

	"azaleajs/internal/auth"
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/nbt"
	"azaleajs/internal/nbt/jsonvalue"
	"azaleajs/internal/registry"
)

// The decoder reads components from the vanilla codec's JSON form, as the
// server's data reports give default components. Data registry entries have
// no protocol ids without a server, so they read as 0, as azalea's generated
// defaults do.

type codecDecoder interface {
	decodeCodec(j any) error
}

// DecodeComponentJSON decodes the value of a component of the given kind
// from the vanilla codec's JSON form (a value of package jsonvalue).
func DecodeComponentJSON(kind registry.DataComponentKind, j any) (Component, error) {
	if !kind.Valid() {
		return nil, fmt.Errorf("item: unknown data component kind %d", int32(kind))
	}
	p := reflect.New(componentCodecs[kind].typ)
	if err := decodeValue(p.Elem(), j); err != nil {
		return nil, fmt.Errorf("%s: %w", kind.Name(), err)
	}
	return p.Elem().Interface().(Component), nil
}

func initDefaults(v reflect.Value) {
	if v.CanAddr() {
		if d, ok := v.Addr().Interface().(interface{ initCodecDefaults() }); ok {
			d.initCodecDefaults()
		}
	}
}

var registryNames sync.Map

// registryID looks up a built-in registry entry of type t by name.
func registryID(t reflect.Type, name string) (int64, bool) {
	cached, ok := registryNames.Load(t)
	if !ok {
		names := map[string]int64{}
		v := reflect.New(t).Elem()
		for i := int64(0); ; i++ {
			v.SetInt(i)
			n := v.Interface().(registryNamer)
			if !n.Valid() {
				break
			}
			names[n.Name()] = i
		}
		cached, _ = registryNames.LoadOrStore(t, names)
	}
	id, ok := cached.(map[string]int64)[trimMinecraft(name)]
	return id, ok
}

var (
	errNotString = errors.New("not a string")
	errNotObject = errors.New("not an object")
	errNotList   = errors.New("not a list")
)

func decodeValue(v reflect.Value, j any) error {
	t := v.Type()
	if t.Kind() == reflect.Pointer {
		p := reflect.New(t.Elem())
		if err := decodeValue(p.Elem(), j); err != nil {
			return err
		}
		v.Set(p)
		return nil
	}
	if d, ok := v.Addr().Interface().(codecDecoder); ok {
		initDefaults(v)
		return d.decodeCodec(j)
	}
	switch t {
	case formattedTextType:
		text, err := chat.FromJSON(j)
		if err != nil {
			return err
		}
		v.Set(reflect.ValueOf(&text).Elem())
		return nil
	case identifierType:
		s, ok := j.(string)
		if !ok {
			return errNotString
		}
		id, err := core.ParseIdentifier(s)
		if err != nil {
			return err
		}
		v.Set(reflect.ValueOf(id))
		return nil
	case uuidType:
		id, err := decodeUUID(j)
		if err != nil {
			return err
		}
		v.Set(reflect.ValueOf(id))
		return nil
	case blockPosType:
		xyz, err := decodeInts(j, 3)
		if err != nil {
			return err
		}
		v.Set(reflect.ValueOf(core.BlockPos{X: xyz[0], Y: xyz[1], Z: xyz[2]}))
		return nil
	case nbtCompoundType:
		o, ok := j.(*jsonvalue.Object)
		if !ok {
			return errNotObject
		}
		v.Set(reflect.ValueOf(jsonToNBT(o)))
		return nil
	case opType:
		s, _ := j.(string)
		op, ok := core.ParseAttributeModifierOperation(s)
		if !ok {
			return fmt.Errorf("unknown operation %v", j)
		}
		v.Set(reflect.ValueOf(op))
		return nil
	}
	if e, ok := v.Interface().(namedEnum); ok {
		s, isString := j.(string)
		if s == "block" && t == reflect.TypeFor[ItemUseAnimation]() {
			s = "block_kind"
		}
		i, found := parseEnumCodecName(e, s)
		if !isString || !found {
			return fmt.Errorf("unknown %s %v", t.Name(), j)
		}
		v.SetInt(int64(i))
		return nil
	}
	if _, ok := v.Interface().(registryNamer); ok {
		s, isString := j.(string)
		if !isString {
			return errNotString
		}
		id, found := registryID(t, s)
		if !found {
			return fmt.Errorf("unknown %s %q", t.Name(), s)
		}
		v.SetInt(id)
		return nil
	}
	if _, ok := v.Interface().(dataKind); ok {
		if _, isString := j.(string); !isString {
			return errNotString
		}
		v.SetUint(0)
		return nil
	}
	if t.Kind() == reflect.Struct {
		name := t.Name()
		switch {
		case t.PkgPath() == "azaleajs/internal/registry" && strings.HasPrefix(name, "Holder["),
			t.PkgPath() == "azaleajs/internal/item" && strings.HasPrefix(name, "DataHolder["):
			if _, isString := j.(string); isString {
				return decodeValue(v.FieldByName("Reference"), j)
			}
			return decodeValue(v.FieldByName("Direct"), j)
		case t.PkgPath() == "azaleajs/internal/registry" && strings.HasPrefix(name, "HolderSet["):
			return decodeHolderSet(v, j)
		case t.PkgPath() == "azaleajs/internal/core" && strings.HasPrefix(name, "Filterable["):
			if o, ok := j.(*jsonvalue.Object); ok && o.Has("raw") {
				for k, x := range o.All() {
					switch k {
					case "raw":
						if err := decodeValue(v.FieldByName("Raw"), x); err != nil {
							return err
						}
					case "filtered":
						if err := decodeValue(v.FieldByName("Filtered"), x); err != nil {
							return err
						}
					default:
						return fmt.Errorf("unknown key %q", k)
					}
				}
				return nil
			}
			return decodeValue(v.FieldByName("Raw"), j)
		case t == customSoundType:
			o, ok := j.(*jsonvalue.Object)
			if !ok {
				return errNotObject
			}
			return decodeFields(v, o, map[string]string{"sound_id": "SoundID", "range": "Range"})
		case t == globalPosType:
			o, ok := j.(*jsonvalue.Object)
			if !ok {
				return errNotObject
			}
			return decodeFields(v, o, map[string]string{"dimension": "Dimension", "pos": "Pos"})
		}
		return decodeStruct(v, j)
	}
	switch t.Kind() {
	case reflect.Interface:
		if t == reflect.TypeFor[ConsumeEffect]() {
			e, err := decodeConsumeEffect(j)
			if err != nil {
				return err
			}
			v.Set(reflect.ValueOf(e))
			return nil
		}
	case reflect.Slice:
		list, ok := j.([]any)
		if !ok {
			return errNotList
		}
		s := reflect.MakeSlice(t, len(list), len(list))
		for i, x := range list {
			if err := decodeValue(s.Index(i), x); err != nil {
				return fmt.Errorf("[%d]: %w", i, err)
			}
		}
		v.Set(s)
		return nil
	case reflect.Array:
		list, ok := j.([]any)
		if !ok || len(list) != v.Len() {
			return fmt.Errorf("want a list of %d", v.Len())
		}
		for i, x := range list {
			if err := decodeValue(v.Index(i), x); err != nil {
				return err
			}
		}
		return nil
	case reflect.Bool:
		b, ok := j.(bool)
		if !ok {
			return fmt.Errorf("not a boolean: %v", j)
		}
		v.SetBool(b)
		return nil
	case reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := jsonInt(j)
		if err != nil {
			return err
		}
		if v.OverflowInt(n) {
			return fmt.Errorf("%d out of range", n)
		}
		v.SetInt(n)
		return nil
	case reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := jsonInt(j)
		if err != nil {
			return err
		}
		if n < 0 || v.OverflowUint(uint64(n)) {
			return fmt.Errorf("%d out of range", n)
		}
		v.SetUint(uint64(n))
		return nil
	case reflect.Float32, reflect.Float64:
		f, err := jsonFloat(j)
		if err != nil {
			return err
		}
		v.SetFloat(f)
		return nil
	case reflect.String:
		s, ok := j.(string)
		if !ok {
			return errNotString
		}
		v.SetString(s)
		return nil
	}
	return fmt.Errorf("no decoder for %s", t)
}

func jsonInt(j any) (int64, error) {
	switch x := j.(type) {
	case int64:
		return x, nil
	case uint64:
		if x > math.MaxInt64 {
			return 0, fmt.Errorf("%d out of range", x)
		}
		return int64(x), nil
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1<<53 {
			return int64(x), nil
		}
	}
	return 0, fmt.Errorf("not an integer: %v", j)
}

func jsonFloat(j any) (float64, error) {
	switch x := j.(type) {
	case int64:
		return float64(x), nil
	case uint64:
		return float64(x), nil
	case float64:
		return x, nil
	}
	return 0, fmt.Errorf("not a number: %v", j)
}

func decodeInts(j any, n int) ([]int32, error) {
	list, ok := j.([]any)
	if !ok || len(list) != n {
		return nil, fmt.Errorf("want a list of %d integers", n)
	}
	out := make([]int32, n)
	for i, x := range list {
		v, err := jsonInt(x)
		if err != nil {
			return nil, err
		}
		out[i] = int32(v)
	}
	return out, nil
}

func decodeUUID(j any) (core.UUID, error) {
	if s, ok := j.(string); ok {
		return core.ParseUUID(s)
	}
	ints, err := decodeInts(j, 4)
	if err != nil {
		return core.UUID{}, err
	}
	var id core.UUID
	for i, v := range ints {
		id[i*4] = byte(v >> 24)
		id[i*4+1] = byte(v >> 16)
		id[i*4+2] = byte(v >> 8)
		id[i*4+3] = byte(v)
	}
	return id, nil
}

// jsonToNBT converts JSON to NBT as vanilla's JsonOps to NbtOps conversion
// does: integers are ints (longs when they do not fit), other numbers
// doubles, booleans bytes.
func jsonToNBT(o *jsonvalue.Object) nbt.Compound {
	c := nbt.Compound{}
	for k, x := range o.All() {
		c = append(c, nbt.Entry{Name: k, Value: jsonTag(x)})
	}
	return c
}

func jsonTag(j any) nbt.Tag {
	switch x := j.(type) {
	case bool:
		if x {
			return nbt.Byte(1)
		}
		return nbt.Byte(0)
	case int64:
		if x >= math.MinInt32 && x <= math.MaxInt32 {
			return nbt.Int(x)
		}
		return nbt.Long(x)
	case uint64:
		return nbt.Long(int64(x))
	case float64:
		return nbt.Double(x)
	case string:
		return nbt.String(x)
	case []any:
		tags := make([]nbt.Tag, len(x))
		for i, el := range x {
			tags[i] = jsonTag(el)
		}
		return nbt.Homogenize(tags)
	case *jsonvalue.Object:
		return jsonToNBT(x)
	}
	return nbt.Compound{}
}

func decodeHolderSet(v reflect.Value, j any) error {
	contents := v.FieldByName("Contents")
	switch x := j.(type) {
	case string:
		if key, ok := strings.CutPrefix(x, "#"); ok {
			id, err := core.ParseIdentifier(key)
			if err != nil {
				return err
			}
			v.FieldByName("Named").SetBool(true)
			v.FieldByName("Key").Set(reflect.ValueOf(id))
			return nil
		}
		s := reflect.MakeSlice(contents.Type(), 1, 1)
		if err := decodeValue(s.Index(0), x); err != nil {
			return err
		}
		contents.Set(s)
		return nil
	case []any:
		return decodeValue(contents, x)
	}
	return fmt.Errorf("not a holder set: %v", j)
}

func decodeFields(v reflect.Value, o *jsonvalue.Object, names map[string]string) error {
	for k, x := range o.All() {
		name, ok := names[k]
		if !ok {
			return fmt.Errorf("unknown key %q", k)
		}
		if err := decodeValue(v.FieldByName(name), x); err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
	}
	return nil
}

func decodeStruct(v reflect.Value, j any) error {
	t := v.Type()
	initDefaults(v)
	for i := range t.NumField() {
		ft, ok := parseFieldTag(t.Field(i))
		if !ok {
			return fmt.Errorf("%s.%s has no codec tag", t, t.Field(i).Name)
		}
		if ft.transparent {
			if ft.compact {
				if _, isList := j.([]any); !isList {
					j = []any{j}
				}
			}
			return decodeValue(v.Field(i), j)
		}
		if ft.inline {
			return decodeValue(v.Field(i), j)
		}
	}
	o, ok := j.(*jsonvalue.Object)
	if !ok {
		return fmt.Errorf("%s: %w", t.Name(), errNotObject)
	}
	rest, err := decodeStructEntries(v, o, nil)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return fmt.Errorf("%s: unknown keys %v", t.Name(), rest)
	}
	return nil
}

// decodeStructEntries fills v's fields from o, skipping keys in done, and
// returns the keys nothing took. A flattened compound takes every key left.
func decodeStructEntries(v reflect.Value, o *jsonvalue.Object, done map[string]bool) ([]string, error) {
	t := v.Type()
	if done == nil {
		done = map[string]bool{}
	}
	var flatCompound reflect.Value
	for i := range t.NumField() {
		ft, _ := parseFieldTag(t.Field(i))
		fv := v.Field(i)
		if ft.flatten {
			if fv.Type() == nbtCompoundType {
				flatCompound = fv
				continue
			}
			initDefaults(fv)
			if _, err := decodeStructEntries(fv, o, done); err != nil {
				return nil, err
			}
			continue
		}
		x, ok := o.Get(ft.name)
		if !ok || done[ft.name] {
			continue
		}
		done[ft.name] = true
		if err := decodeValue(fv, x); err != nil {
			return nil, fmt.Errorf("%s: %w", ft.name, err)
		}
	}
	var rest []string
	for k := range o.All() {
		if !done[k] {
			rest = append(rest, k)
		}
	}
	if flatCompound.IsValid() {
		c := nbt.Compound{}
		for _, k := range rest {
			x, _ := o.Get(k)
			c = append(c, nbt.Entry{Name: k, Value: jsonTag(x)})
			done[k] = true
		}
		flatCompound.Set(reflect.ValueOf(c))
		rest = nil
	}
	return rest, nil
}

func decodeConsumeEffect(j any) (ConsumeEffect, error) {
	o, ok := j.(*jsonvalue.Object)
	if !ok {
		return nil, errNotObject
	}
	kind, _ := o.Get("type")
	name, _ := kind.(string)
	i, ok := registry.ConsumeEffectKindByName(name)
	if !ok {
		return nil, fmt.Errorf("unknown consume effect %v", kind)
	}
	p := reflect.New(reflect.TypeOf(consumeEffectZero[i]))
	initDefaults(p.Elem())
	rest, err := decodeStructEntries(p.Elem(), o, map[string]bool{"type": true})
	if err != nil {
		return nil, err
	}
	if len(rest) > 0 {
		return nil, fmt.Errorf("unknown keys %v", rest)
	}
	return p.Elem().Interface().(ConsumeEffect), nil
}

var consumeEffectZero = [...]ConsumeEffect{ApplyEffects{}, RemoveEffects{}, ClearAllEffects{}, TeleportRandomly{}, PlaySound{}}

func (d *AttributeModifierDisplay) decodeCodec(j any) error {
	o, ok := j.(*jsonvalue.Object)
	if !ok {
		return errNotObject
	}
	kind, _ := o.Get("type")
	switch kind {
	case "default":
		*d = AttributeModifierDisplay{Kind: DisplayDefault}
	case "hidden":
		*d = AttributeModifierDisplay{Kind: DisplayHidden}
	case "override":
		value, _ := o.Get("value")
		text, err := chat.FromJSON(value)
		if err != nil {
			return err
		}
		*d = AttributeModifierDisplay{Kind: DisplayOverride, Text: text}
	default:
		return fmt.Errorf("unknown display %v", kind)
	}
	return nil
}

func (m *BlockStateValueMatcher) decodeCodec(j any) error {
	switch x := j.(type) {
	case string:
		*m = BlockStateValueMatcher{Value: x}
		return nil
	case *jsonvalue.Object:
		*m = BlockStateValueMatcher{Range: true}
		for k, y := range x.All() {
			s, ok := y.(string)
			if !ok {
				return errNotString
			}
			switch k {
			case "min":
				m.Min = &s
			case "max":
				m.Max = &s
			default:
				return fmt.Errorf("unknown key %q", k)
			}
		}
		return nil
	}
	return fmt.Errorf("not a value matcher: %v", j)
}

func (v *ResolvableInt) decodeCodec(j any) error {
	if s, ok := j.(string); ok {
		id, err := core.ParseIdentifier(s)
		*v = ResolvableInt{IsReference: true, Reference: id}
		return err
	}
	n, err := jsonInt(j)
	*v = ResolvableInt{Value: int32(n)}
	return err
}

func (v *ResolvableFloat) decodeCodec(j any) error {
	if s, ok := j.(string); ok {
		id, err := core.ParseIdentifier(s)
		*v = ResolvableFloat{IsReference: true, Reference: id}
		return err
	}
	f, err := jsonFloat(j)
	*v = ResolvableFloat{Value: float32(f)}
	return err
}

func (l *EnchantmentLevels) decodeCodec(j any) error {
	o, ok := j.(*jsonvalue.Object)
	if !ok {
		return errNotObject
	}
	*l = nil
	for _, x := range o.All() {
		n, err := jsonInt(x)
		if err != nil {
			return err
		}
		*l = append(*l, EnchantmentLevel{Level: int32(n)})
	}
	return nil
}

func (b *BlockState) decodeCodec(j any) error {
	o, ok := j.(*jsonvalue.Object)
	if !ok {
		return errNotObject
	}
	b.Properties = nil
	for k, x := range o.All() {
		s, ok := x.(string)
		if !ok {
			return errNotString
		}
		b.Properties = append(b.Properties, StringPair{k, s})
	}
	return nil
}

func (m *DirectTrimMaterial) decodeCodec(j any) error {
	o, ok := j.(*jsonvalue.Object)
	if !ok {
		return errNotObject
	}
	for k, x := range o.All() {
		switch k {
		case "asset_name":
			s, ok := x.(string)
			if !ok {
				return errNotString
			}
			m.Assets.AssertName = s
		case "override_armor_assets":
			overrides, ok := x.(*jsonvalue.Object)
			if !ok {
				return errNotObject
			}
			for material, suffix := range overrides.All() {
				id, err := core.ParseIdentifier(material)
				if err != nil {
					return err
				}
				s, _ := suffix.(string)
				m.Assets.OverrideArmorAssets = append(m.Assets.OverrideArmorAssets, OverrideArmorAsset{id, s})
			}
		case "description":
			text, err := chat.FromJSON(x)
			if err != nil {
				return err
			}
			m.Description = text
		default:
			return fmt.Errorf("unknown key %q", k)
		}
	}
	return nil
}

func (s *ItemStack) decodeCodec(j any) error {
	*s = ItemStack{Count: 1}
	if name, ok := j.(string); ok {
		return decodeValue(reflect.ValueOf(&s.Kind).Elem(), name)
	}
	o, ok := j.(*jsonvalue.Object)
	if !ok {
		return errNotObject
	}
	for k, x := range o.All() {
		var err error
		switch k {
		case "id":
			err = decodeValue(reflect.ValueOf(&s.Kind).Elem(), x)
		case "count":
			err = decodeValue(reflect.ValueOf(&s.Count).Elem(), x)
		case "components":
			err = s.Components.decodeCodec(x)
		default:
			err = fmt.Errorf("unknown key %q", k)
		}
		if err != nil {
			return err
		}
	}
	s.UpdateEmpty()
	return nil
}

func (p *DataComponentPatch) decodeCodec(j any) error {
	o, ok := j.(*jsonvalue.Object)
	if !ok {
		return errNotObject
	}
	*p = DataComponentPatch{}
	for k, x := range o.All() {
		name, removed := strings.CutPrefix(k, "!")
		kind, ok := registry.DataComponentKindByName(trimMinecraft(name))
		if !ok {
			return fmt.Errorf("unknown component %q", name)
		}
		if removed {
			*p = p.Without(kind)
			continue
		}
		c, err := DecodeComponentJSON(kind, x)
		if err != nil {
			return err
		}
		*p = p.With(c)
	}
	return nil
}

func (p *Profile) decodeCodec(j any) error {
	if name, ok := j.(string); ok {
		*p = Profile{Partial: PartialProfile{Name: &name}}
		return nil
	}
	o, ok := j.(*jsonvalue.Object)
	if !ok {
		return errNotObject
	}
	*p = Profile{}
	rest, err := decodeStructEntries(reflect.ValueOf(&p.Skin).Elem(), o, nil)
	if err != nil {
		return err
	}
	partial := jsonvalue.NewObject()
	for _, k := range rest {
		x, _ := o.Get(k)
		partial.Set(k, x)
	}
	if err := decodeStruct(reflect.ValueOf(&p.Partial).Elem(), partial); err != nil {
		return err
	}
	if p.Partial.Name != nil && p.Partial.ID != nil {
		p.Full = &auth.GameProfile{UUID: *p.Partial.ID, Name: *p.Partial.Name, Properties: p.Partial.Properties}
		p.Partial = PartialProfile{}
	}
	return nil
}
