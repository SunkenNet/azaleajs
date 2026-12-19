// Package inventory is azalea-inventory: menus and their slot layouts, the
// container click operations and how they change slots, for predicting a
// click on the client, and tool tiers. Inventory is azalea-entity's
// inventory component, which runs the clicks.
package inventory

import (
	"fmt"

	"azaleajs/internal/item"
	"azaleajs/internal/registry"
)

// SlotRange is the slots from Start to End, both included.
type SlotRange struct{ Start, End int }

func (r SlotRange) Contains(i int) bool { return i >= r.Start && i <= r.End }

func (r SlotRange) Len() int { return r.End - r.Start + 1 }

type field struct {
	name   string
	length int
}

const playerFieldName = "player"

// The player's inventory menu, which is not a MenuKind.
const (
	PlayerCraftResultSlot = 0
	PlayerOffhandSlot     = 45
)

var (
	PlayerCraftSlots                  = SlotRange{1, 4}
	PlayerArmorSlots                  = SlotRange{5, 8}
	PlayerInventorySlots              = SlotRange{9, 44}
	PlayerHotbarSlots                 = SlotRange{36, 44}
	PlayerInventoryWithoutHotbarSlots = SlotRange{9, 35}
	playerLayout                      = []field{{"craft_result", 1}, {"craft", 4}, {"armor", 4}, {"inventory", 36}, {"offhand", 1}}
	menuLayouts                       [registry.NumMenuKind][]field
	menuLayoutsWithoutPlayer          = [registry.NumMenuKind][]field{
		registry.MenuKindGeneric9x1:       {{"contents", 9}},
		registry.MenuKindGeneric9x2:       {{"contents", 18}},
		registry.MenuKindGeneric9x3:       {{"contents", 27}},
		registry.MenuKindGeneric9x4:       {{"contents", 36}},
		registry.MenuKindGeneric9x5:       {{"contents", 45}},
		registry.MenuKindGeneric9x6:       {{"contents", 54}},
		registry.MenuKindGeneric3x3:       {{"contents", 9}},
		registry.MenuKindCrafter3x3:       {{"contents", 9}},
		registry.MenuKindAnvil:            {{"first", 1}, {"second", 1}, {"result", 1}},
		registry.MenuKindBeacon:           {{"payment", 1}},
		registry.MenuKindBlastFurnace:     {{"ingredient", 1}, {"fuel", 1}, {"result", 1}},
		registry.MenuKindBrewingStand:     {{"bottles", 3}, {"ingredient", 1}, {"fuel", 1}},
		registry.MenuKindCrafting:         {{"result", 1}, {"grid", 9}},
		registry.MenuKindEnchantment:      {{"item", 1}, {"lapis", 1}},
		registry.MenuKindFurnace:          {{"ingredient", 1}, {"fuel", 1}, {"result", 1}},
		registry.MenuKindGrindstone:       {{"input", 1}, {"additional", 1}, {"result", 1}},
		registry.MenuKindHopper:           {{"contents", 5}},
		registry.MenuKindLectern:          {{"book", 1}},
		registry.MenuKindLoom:             {{"banner", 1}, {"dye", 1}, {"pattern", 1}, {"result", 1}},
		registry.MenuKindMerchant:         {{"payments", 2}, {"result", 1}},
		registry.MenuKindShulkerBox:       {{"contents", 27}},
		registry.MenuKindSmithing:         {{"template", 1}, {"base", 1}, {"additional", 1}, {"result", 1}},
		registry.MenuKindSmoker:           {{"ingredient", 1}, {"fuel", 1}, {"result", 1}},
		registry.MenuKindCartographyTable: {{"map", 1}, {"additional", 1}, {"result", 1}},
		registry.MenuKindStonecutter:      {{"input", 1}, {"result", 1}},
	}
)

// Every container menu ends with the player's 36 inventory slots.
func init() {
	for kind, fields := range menuLayoutsWithoutPlayer {
		menuLayouts[kind] = append(append([]field(nil), fields...), field{playerFieldName, 36})
	}
}

// Menu is the slots of an open menu: the player's own inventory menu when
// IsPlayer is set, otherwise a container of kind Kind.
type Menu struct {
	IsPlayer bool
	Kind     registry.MenuKind
	Slots    []item.ItemStack
}

func (m *Menu) layout() []field {
	if m.IsPlayer {
		return playerLayout
	}
	return menuLayouts[m.Kind]
}

func layoutLen(fields []field) int {
	n := 0
	for _, f := range fields {
		n += f.length
	}
	return n
}

// NewPlayerMenu is an empty player inventory menu.
func NewPlayerMenu() *Menu {
	return &Menu{IsPlayer: true, Slots: make([]item.ItemStack, layoutLen(playerLayout))}
}

// MenuFromKind is an empty menu of a kind.
func MenuFromKind(kind registry.MenuKind) (*Menu, error) {
	if !kind.Valid() {
		return nil, fmt.Errorf("inventory: unknown menu kind %d", int32(kind))
	}
	return &Menu{Kind: kind, Slots: make([]item.ItemStack, layoutLen(menuLayouts[kind]))}, nil
}

func (m *Menu) Len() int { return len(m.Slots) }

// Slot is the stack in slot i, when the menu has one.
func (m *Menu) Slot(i int) (item.ItemStack, bool) {
	if i < 0 || i >= len(m.Slots) {
		return item.ItemStack{}, false
	}
	return m.Slots[i], true
}

// SetSlot sets slot i, reporting whether the menu has it.
func (m *Menu) SetSlot(i int, s item.ItemStack) bool {
	if i < 0 || i >= len(m.Slots) {
		return false
	}
	m.Slots[i] = s
	return true
}

// FieldSlots is the slots of a named part of the menu's layout, such as
// "contents", "result" or "player".
func (m *Menu) FieldSlots(name string) (SlotRange, bool) {
	start := 0
	for _, f := range m.layout() {
		if f.name == name {
			return SlotRange{start, start + f.length - 1}, true
		}
		start += f.length
	}
	return SlotRange{}, false
}

func (m *Menu) mustField(name string) SlotRange {
	r, ok := m.FieldSlots(name)
	if !ok {
		panic("inventory: menu has no " + name + " slots")
	}
	return r
}

// LocationForSlot is the name of the layout part slot i is in.
func (m *Menu) LocationForSlot(i int) (string, bool) {
	start := 0
	for _, f := range m.layout() {
		if i >= start && i < start+f.length {
			return f.name, true
		}
		start += f.length
	}
	return "", false
}

// Contents is the menu's slots without the player's inventory, or all the
// slots of the player menu.
func (m *Menu) Contents() []item.ItemStack {
	if m.IsPlayer {
		return append([]item.ItemStack(nil), m.Slots...)
	}
	r := m.mustField(playerFieldName)
	return append(append([]item.ItemStack(nil), m.Slots[:r.Start]...), m.Slots[r.End+1:]...)
}

// PlayerSlotsRange is where the player's 36 inventory slots are.
func (m *Menu) PlayerSlotsRange() SlotRange {
	if m.IsPlayer {
		return PlayerInventorySlots
	}
	return m.mustField(playerFieldName)
}

func (m *Menu) HotbarSlotsRange() SlotRange {
	end := m.PlayerSlotsRange().End
	return SlotRange{end - 8, end}
}

func (m *Menu) PlayerSlotsWithoutHotbarRange() SlotRange {
	r := m.PlayerSlotsRange()
	return SlotRange{r.Start, r.End - 9}
}

func (m *Menu) IsHotbarSlot(i int) bool { return m.HotbarSlotsRange().Contains(i) }

func (m *Menu) MayPlace(int, item.ItemStack) bool { return true }

func (m *Menu) MayPickup(int) bool { return true }

// AllowModification reports whether the stack in a slot may be taken in
// part: only a non-empty one.
func (m *Menu) AllowModification(i int) bool {
	if !m.MayPickup(i) {
		return false
	}
	s, _ := m.Slot(i)
	return s.IsPresent() && m.MayPlace(i, s)
}

func (m *Menu) MaxStackSize(int) int32 { return 64 }

// QuickMoveStack moves the stack in a slot as a shift click does, to the
// slots the menu sends that part of it to. It always returns the empty
// stack, as azalea's does.
func (m *Menu) QuickMoveStack(slot int) item.ItemStack {
	if _, ok := m.Slot(slot); !ok {
		return item.ItemStack{}
	}
	location, _ := m.LocationForSlot(slot)
	if m.IsPlayer {
		switch location {
		case "craft_result", "craft", "armor":
			m.tryMoveItemToSlots(slot, PlayerInventorySlots)
		case "inventory":
			if PlayerHotbarSlots.Contains(slot) {
				m.tryMoveItemToSlots(slot, PlayerInventoryWithoutHotbarSlots)
			} else {
				m.tryMoveItemToSlots(slot, PlayerHotbarSlots)
			}
		default:
			m.tryMoveItemToSlots(slot, m.PlayerSlotsRange())
		}
		return item.ItemStack{}
	}
	if location != playerFieldName {
		m.tryMoveItemToSlots(slot, m.PlayerSlotsRange())
		return item.ItemStack{}
	}
	span := func(first, last string) SlotRange {
		return SlotRange{m.mustField(first).Start, m.mustField(last).End}
	}
	switch m.Kind {
	case registry.MenuKindGeneric9x1, registry.MenuKindGeneric9x2, registry.MenuKindGeneric9x3,
		registry.MenuKindGeneric9x4, registry.MenuKindGeneric9x5, registry.MenuKindGeneric9x6,
		registry.MenuKindGeneric3x3, registry.MenuKindCrafter3x3, registry.MenuKindHopper, registry.MenuKindShulkerBox:
		m.tryMoveItemToSlotsOrToggleHotbar(slot, m.mustField("contents"))
	case registry.MenuKindAnvil:
		m.tryMoveItemToSlotsOrToggleHotbar(slot, span("first", "second"))
	case registry.MenuKindBeacon:
		m.tryMoveItemToSlots(slot, m.mustField("payment"))
	case registry.MenuKindBlastFurnace, registry.MenuKindFurnace, registry.MenuKindSmoker:
		m.tryMoveItemToSlots(slot, span("ingredient", "fuel"))
	case registry.MenuKindBrewingStand:
		m.tryMoveItemToSlots(slot, span("bottles", "ingredient"))
	case registry.MenuKindCrafting:
		m.tryMoveItemToSlotsOrToggleHotbar(slot, m.mustField("grid"))
	case registry.MenuKindEnchantment:
		m.tryMoveItemToSlotsOrToggleHotbar(slot, span("item", "lapis"))
	case registry.MenuKindGrindstone:
		m.tryMoveItemToSlotsOrToggleHotbar(slot, span("input", "additional"))
	case registry.MenuKindLectern:
		m.tryMoveItemToSlotsOrToggleHotbar(slot, m.mustField("book"))
	case registry.MenuKindLoom:
		m.tryMoveItemToSlotsOrToggleHotbar(slot, span("banner", "pattern"))
	case registry.MenuKindMerchant:
		m.tryMoveItemToSlotsOrToggleHotbar(slot, m.mustField("payments"))
	case registry.MenuKindSmithing:
		m.tryMoveItemToSlotsOrToggleHotbar(slot, span("template", "additional"))
	case registry.MenuKindCartographyTable:
		m.tryMoveItemToSlotsOrToggleHotbar(slot, span("map", "additional"))
	case registry.MenuKindStonecutter:
		m.tryMoveItemToSlotsOrToggleHotbar(slot, m.mustField("input"))
	}
	return item.ItemStack{}
}

func (m *Menu) tryMoveItemToSlotsOrToggleHotbar(slot int, targets SlotRange) {
	if m.tryMoveItemToSlots(slot, targets) {
		return
	}
	if m.IsHotbarSlot(slot) {
		m.tryMoveItemToSlots(slot, m.PlayerSlotsWithoutHotbarRange())
	} else {
		m.tryMoveItemToSlots(slot, m.HotbarSlotsRange())
	}
}

// tryMoveItemToSlots first tops up stacks of the same item, then fills
// empty slots, and reports whether the source slot is now empty.
func (m *Menu) tryMoveItemToSlots(slot int, targets SlotRange) bool {
	moving := m.Slots[slot]
	if item.Stackable(moving.Kind) {
		for t := targets.Start; t <= targets.End; t++ {
			m.moveItemToSlotIfStackable(&moving, t)
			if moving.IsEmpty() {
				break
			}
		}
	}
	if moving.IsPresent() {
		for t := targets.Start; t <= targets.End; t++ {
			m.moveItemToSlotIfEmpty(&moving, t)
			if moving.IsEmpty() {
				break
			}
		}
	}
	m.Slots[slot] = moving
	return moving.IsEmpty()
}

// moveItemToSlotIfStackable puts as much of moving as fits in a slot into a
// slot holding the same item. As in azalea, the split replaces the slot's
// stack rather than adding to it.
func (m *Menu) moveItemToSlotIfStackable(moving *item.ItemStack, target int) {
	if moving.IsEmpty() {
		return
	}
	t, ok := m.Slot(target)
	if !ok || t.IsEmpty() {
		return
	}
	if m.MayPlace(target, *moving) && t.IsSameItemAndComponents(*moving) {
		limit := min(m.MaxStackSize(target), moving.Count)
		m.Slots[target] = moving.Split(uint32(limit))
	}
}

func (m *Menu) moveItemToSlotIfEmpty(moving *item.ItemStack, target int) {
	if moving.IsEmpty() {
		return
	}
	t, ok := m.Slot(target)
	if ok && t.IsEmpty() && m.MayPlace(target, *moving) {
		limit := min(m.MaxStackSize(target), moving.Count)
		m.Slots[target] = moving.Split(uint32(limit))
	}
}
