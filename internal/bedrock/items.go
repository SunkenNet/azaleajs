package bedrock

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// An item type with what its components say about showing it.
type itemDef struct {
	Name         string         `json:"name"`
	ID           int32          `json:"id"`
	Custom       bool           `json:"custom"`
	Icon         string         `json:"icon,omitempty"`
	DisplayName  string         `json:"display_name,omitempty"`
	MaxStack     int            `json:"max_stack_size"`
	HandEquipped bool           `json:"hand_equipped"`
	Glint        bool           `json:"glint"`
	Slot         string         `json:"wearable_slot,omitempty"`
	Block        string         `json:"block,omitempty"`
	Tags         []string       `json:"tags,omitempty"`
	Durability   int            `json:"max_durability,omitempty"`
	UseSeconds   float64        `json:"use_seconds,omitempty"`
	Components   map[string]any `json:"-"`
}

const maxItems = 1 << 15

func (s *session) setItems(entries []protocol.ItemEntry) {
	r := &s.registry
	r.items, r.itemsByID = map[string]*itemDef{}, map[int32]*itemDef{}
	if s.items == nil {
		s.items = map[int32]string{}
	}
	for _, e := range entries[:min(len(entries), maxItems)] {
		d := newItemDef(e)
		r.items[d.Name], r.itemsByID[d.ID] = d, d
		s.items[d.ID] = d.Name
	}
}

func newItemDef(e protocol.ItemEntry) *itemDef {
	d := &itemDef{Name: clip(e.Name, 512), ID: int32(e.RuntimeID), Custom: e.ComponentBased, MaxStack: 64}
	c := nbtMap(e.Data["components"])
	d.Components = c
	props := nbtMap(c["item_properties"])
	pick := func(names ...string) any {
		for _, name := range names {
			if v, ok := c["minecraft:"+name]; ok {
				return component(v, "value")
			}
			if v, ok := props[name]; ok {
				return component(v, "value")
			}
		}
		return nil
	}
	icon := props["minecraft:icon"]
	if icon == nil {
		icon = c["minecraft:icon"]
	}
	d.Icon = iconName(icon)
	d.DisplayName = nbtString(pick("display_name"))
	d.MaxStack = max(1, min(64, nbtInt(pick("max_stack_size"), 64)))
	d.HandEquipped = nbtBool(pick("hand_equipped"), false)
	d.Glint = nbtBool(pick("foil", "glint"), false)
	d.Slot = nbtString(nbtMap(c["minecraft:wearable"])["slot"])
	placer := nbtMap(c["minecraft:block_placer"])
	d.Block = nbtString(placer["block"])
	if b := nbtMap(placer["block"]); b != nil {
		d.Block = nbtString(b["name"])
	}
	d.Tags = nbtStrings(nbtMap(c["minecraft:tags"])["tags"], 256)
	if len(d.Tags) == 0 {
		d.Tags = nbtStrings(c["item_tags"], 256)
	}
	d.Durability = nbtInt(nbtMap(c["minecraft:durability"])["max_durability"], 0)
	d.UseSeconds = nbtFloat(nbtMap(c["minecraft:use_modifiers"])["use_duration"], nbtFloat(props["use_duration"], 0)/20)
	return d
}

// An icon is a name of item_texture.json, alone or in one of two objects.
func iconName(v any) string {
	if name, ok := v.(string); ok {
		return clip(name, 512)
	}
	m := nbtMap(v)
	if t := nbtString(m["texture"]); t != "" {
		return t
	}
	return nbtString(nbtMap(m["textures"])["default"])
}

func (s *session) itemName(id int32) string { return s.items[id] }

// itemView is an item stack as scripts see it.
func (s *session) itemView(it protocol.ItemStack) object {
	if it.Count == 0 || it.NetworkID == 0 {
		return nil
	}
	name := s.itemName(it.NetworkID)
	out := object{"identifier": name, "count": it.Count}
	if it.MetadataValue != 0 {
		out["damage"] = it.MetadataValue
	}
	display := nbtMap(it.NBTData["display"])
	if n := nbtString(display["Name"]); n != "" {
		out["custom_name"] = n
	}
	if lore := nbtStrings(display["Lore"], 64); len(lore) > 0 {
		out["lore"] = lore
	}
	if d := nbtInt(it.NBTData["Damage"], 0); d != 0 {
		out["damage"] = d
	}
	if _, ok := it.NBTData["ench"]; ok {
		out["enchanted"] = true
	}
	if id, ok := mapOf(it); ok {
		out["map"] = formatID(id)
	}
	if len(it.CanBreak) > 0 {
		out["can_break"] = clipAll(it.CanBreak, 64, 256)
	}
	if len(it.CanBePlacedOn) > 0 {
		out["can_place_on"] = clipAll(it.CanBePlacedOn, 64, 256)
	}
	if def := s.registry.items[name]; def != nil && def.DisplayName != "" {
		out["display_name"] = s.translate(def.DisplayName)
	}
	return out
}

// Map items carry the map's id, which does not fit a script's numbers.
func mapOf(it protocol.ItemStack) (int64, bool) {
	id, ok := it.NBTData["map_uuid"].(int64)
	return id, ok
}

// A pack names item textures in item_texture.json. An entry may list several,
// one for each damage value.
func (a *assets) parseItemTextures(data []byte) error {
	var doc struct {
		TextureData map[string]struct {
			Textures json.RawMessage `json:"textures"`
		} `json:"texture_data"`
	}
	if err := decodeJSON(data, &doc); err != nil {
		return err
	}
	for _, alias := range slices.Sorted(maps.Keys(doc.TextureData)) {
		paths, err := texturePaths(doc.TextureData[alias].Textures)
		if err != nil {
			a.problem("item texture %s: %v", alias, err)
			continue
		}
		a.itemTex[strings.ToLower(alias)] = paths
	}
	return nil
}

// texturePaths reads a path, an object with a path or variations, or a list of those.
func texturePaths(raw json.RawMessage) ([]string, error) {
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) == nil {
		if len(list) == 0 || len(list) > 4096 {
			return nil, fmt.Errorf("expected 1 to 4096 textures, got %d", len(list))
		}
		var out []string
		for _, item := range list {
			path, err := terrainPath(item)
			if err != nil {
				return nil, err
			}
			out = append(out, path)
		}
		return out, nil
	}
	path, err := terrainPath(raw)
	return []string{path}, err
}
