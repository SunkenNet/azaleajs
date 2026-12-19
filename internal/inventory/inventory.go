package inventory

import (
	"math"
	"slices"

	"azaleajs/internal/chat"
	"azaleajs/internal/entity"
	"azaleajs/internal/item"
)

// Inventory is azalea-entity's Inventory component: the player's own menu,
// the container open on top of it, the stack on the cursor and the state of
// a drag.
type Inventory struct {
	InventoryMenu      *Menu
	ID                 int32
	ContainerMenu      *Menu
	ContainerMenuTitle chat.FormattedText
	Carried            item.ItemStack
	StateID            uint32
	QuickCraftStatus   QuickCraftStatusKind
	QuickCraftKind     QuickCraftKind
	// QuickCraftSlots is a set kept in the order slots were added; azalea's
	// HashSet has no order.
	QuickCraftSlots    []uint16
	SelectedHotbarSlot uint8
}

func NewInventory() *Inventory {
	return &Inventory{InventoryMenu: NewPlayerMenu(), QuickCraftKind: QuickCraftMiddle}
}

// Menu is the open container's menu, or else the player's.
func (inv *Inventory) Menu() *Menu {
	if inv.ContainerMenu != nil {
		return inv.ContainerMenu
	}
	return inv.InventoryMenu
}

func maxStack(s item.ItemStack) int32 { return item.MaxStackSizeOf(s.Kind) }

// SimulateClick changes the menu and the carried stack as a click would,
// for predicting the server. It follows azalea's simulate_click, quirks
// included: a drag never gets past its start unless it is a middle drag in
// creative mode, a right click picking up half a stack leaves the slot
// as it was, and a swap's target is a menu slot index.
func (inv *Inventory) SimulateClick(op ClickOperation, abilities entity.PlayerAbilities) {
	if qc, ok := op.(QuickCraftClick); ok {
		if inv.quickCraft(qc, abilities) {
			return
		}
	}
	if inv.QuickCraftStatus != QuickCraftStart {
		inv.resetQuickCraft()
		return
	}
	menu := inv.Menu()
	switch c := op.(type) {
	case PickupClick:
		inv.pickup(c)
	case QuickMoveClick:
		if _, ok := menu.Slot(int(c.Slot)); ok {
			menu.QuickMoveStack(int(c.Slot))
		}
	case SwapClick:
		inv.swap(c)
	case CloneClick:
		if !abilities.InstantBreak || inv.Carried.IsPresent() {
			return
		}
		source, ok := menu.Slot(int(c.Slot))
		if !ok || source.IsEmpty() {
			return
		}
		source.Count = maxStack(source)
		inv.Carried = source
	case ThrowClick:
		if inv.Carried.IsPresent() {
			return
		}
		s, ok := menu.Slot(int(c.Slot))
		if !ok || s.IsEmpty() {
			return
		}
		dropping := int32(1)
		if c.All {
			dropping = s.Count
		}
		s.Split(uint32(dropping))
		menu.Slots[c.Slot] = s
	case PickupAllClick:
		inv.pickupAll(c)
	}
}

// quickCraft handles a drag click and reports whether the click is done.
func (inv *Inventory) quickCraft(qc QuickCraftClick, abilities entity.PlayerAbilities) bool {
	// azalea never sets the status from the click, so last and current are
	// the same.
	last := inv.QuickCraftStatus
	if inv.Carried.IsEmpty() {
		inv.resetQuickCraft()
		return true
	}
	if (last == QuickCraftStart || last == QuickCraftEnd || inv.QuickCraftStatus != QuickCraftEnd) &&
		inv.QuickCraftStatus != last {
		inv.resetQuickCraft()
		return true
	}
	if inv.QuickCraftStatus == QuickCraftStart {
		inv.QuickCraftKind = qc.Kind
		if inv.QuickCraftKind == QuickCraftMiddle && abilities.InstantBreak {
			inv.QuickCraftStatus = QuickCraftAdd
			inv.QuickCraftSlots = nil
		} else {
			inv.resetQuickCraft()
		}
		return true
	}
	if qc.Status.Kind == QuickCraftAdd {
		slotItem, ok := inv.Menu().Slot(int(qc.Status.Slot))
		if ok && inv.Carried.IsPresent() && canItemQuickReplace(slotItem, inv.Carried, true) &&
			(inv.QuickCraftKind == QuickCraftRight || int(inv.Carried.Count) > len(inv.QuickCraftSlots)) {
			if !slices.Contains(inv.QuickCraftSlots, qc.Status.Slot) {
				inv.QuickCraftSlots = append(inv.QuickCraftSlots, qc.Status.Slot)
			}
		}
		return true
	}
	if inv.QuickCraftStatus != QuickCraftEnd {
		inv.resetQuickCraft()
		return true
	}
	if len(inv.QuickCraftSlots) == 0 {
		return false
	}
	if len(inv.QuickCraftSlots) == 1 {
		slot := inv.QuickCraftSlots[0]
		inv.resetQuickCraft()
		if inv.QuickCraftKind != QuickCraftMiddle {
			inv.SimulateClick(PickupClick{Kind: PickupLeft, Slot: &slot}, abilities)
		}
		return true
	}
	carried := inv.Carried
	carriedCount := carried.Count
	menu := inv.Menu()
	for _, index := range inv.QuickCraftSlots {
		slotItem, ok := menu.Slot(int(index))
		if !ok || slotItem.IsEmpty() || !canItemQuickReplace(slotItem, inv.Carried, true) ||
			(inv.QuickCraftKind != QuickCraftMiddle && int(inv.Carried.Count) < len(inv.QuickCraftSlots)) {
			continue
		}
		placed := carried
		placed.Count = quickCraftSlotCount(len(inv.QuickCraftSlots), inv.QuickCraftKind, carried) + slotItem.Count
		placed.Count = min(placed.Count, maxStack(placed), maxStack(slotItem))
		carriedCount -= placed.Count - slotItem.Count
		menu.Slots[index] = placed
	}
	carried.Count = carriedCount
	inv.Carried = carried
	inv.resetQuickCraft()
	return true
}

func quickCraftSlotCount(slots int, kind QuickCraftKind, carried item.ItemStack) int32 {
	switch kind {
	case QuickCraftLeft:
		return carried.Count / int32(slots)
	case QuickCraftRight:
		return 1
	}
	return maxStack(carried)
}

func (inv *Inventory) resetQuickCraft() {
	inv.QuickCraftStatus = QuickCraftStart
	inv.QuickCraftSlots = nil
}

func (inv *Inventory) pickup(c PickupClick) {
	menu := inv.Menu()
	if c.Slot == nil {
		switch {
		case c.Kind == PickupLeft && inv.Carried.IsPresent():
			inv.Carried = item.ItemStack{}
		case c.Kind == PickupRight && inv.Carried.IsPresent():
			inv.Carried.Split(1)
		}
		return
	}
	if c.Kind != PickupLeft && c.Kind != PickupRight {
		return
	}
	slot := int(*c.Slot)
	slotItem, ok := menu.Slot(slot)
	if !ok {
		return
	}
	left := c.Kind == PickupLeft
	if slotItem.IsEmpty() {
		if inv.Carried.IsPresent() {
			count := int32(1)
			if left {
				count = inv.Carried.Count
			}
			inv.Carried = inv.safeInsert(slot, inv.Carried, count)
		}
		return
	}
	if !menu.MayPickup(slot) {
		return
	}
	if inv.Carried.IsEmpty() {
		count := (slotItem.Count + 1) / 2
		if left {
			count = slotItem.Count
		}
		if removed, ok := inv.tryRemove(slot, count, math.MaxInt32); ok {
			inv.Carried = removed
		}
		return
	}
	carried := inv.Carried
	same := carried.IsSameItemAndComponents(slotItem)
	switch {
	case menu.MayPlace(slot, carried):
		if same {
			count := int32(1)
			if left {
				count = carried.Count
			}
			inv.Carried = inv.safeInsert(slot, inv.Carried, count)
		} else if carried.Count <= min(menu.MaxStackSize(slot), maxStack(carried)) {
			inv.Carried = slotItem
			menu.Slots[slot] = carried
		}
	case same:
		if removed, ok := inv.tryRemove(slot, slotItem.Count, maxStack(carried)-carried.Count); ok {
			inv.Carried.Count += removed.Count
		}
	}
}

func (inv *Inventory) swap(c SwapClick) {
	menu := inv.Menu()
	sourceIndex, targetIndex := int(c.SourceSlot), int(c.TargetSlot)
	source, ok := menu.Slot(sourceIndex)
	if !ok {
		return
	}
	target, ok := menu.Slot(targetIndex)
	if !ok {
		return
	}
	switch {
	case source.IsEmpty() && target.IsEmpty():
	case target.IsEmpty():
		// azalea copies the source without clearing it.
		if menu.MayPickup(sourceIndex) {
			menu.Slots[targetIndex] = source
		}
	case source.IsEmpty():
		if menu.MayPlace(sourceIndex, target) {
			moved := target.Split(uint32(menu.MaxStackSize(sourceIndex)))
			menu.Slots[targetIndex] = target
			menu.Slots[sourceIndex] = moved
		}
	case menu.MayPickup(sourceIndex) && menu.MayPlace(sourceIndex, target):
		limit := menu.MaxStackSize(sourceIndex)
		if target.Count > limit {
			moved := target.Split(uint32(limit))
			menu.Slots[targetIndex] = target
			menu.Slots[sourceIndex] = moved
		} else {
			menu.Slots[targetIndex] = source
			menu.Slots[sourceIndex] = target
		}
	}
}

func (inv *Inventory) pickupAll(c PickupAllClick) {
	menu := inv.Menu()
	sourceIndex := int(c.Slot)
	source, ok := menu.Slot(sourceIndex)
	if !ok {
		return
	}
	target := inv.Carried
	if target.IsEmpty() || (source.IsPresent() && menu.MayPickup(sourceIndex)) {
		return
	}
	for round := range 2 {
		for n := range menu.Len() {
			i := n
			if c.Reversed {
				i = menu.Len() - 1 - n
			}
			// azalea checks the count the cursor had before gathering.
			if target.Count >= maxStack(target) {
				continue
			}
			checking := menu.Slots[i]
			if checking.IsPresent() && canItemQuickReplace(checking, target, true) && menu.MayPickup(i) &&
				(round != 0 || checking.Count != maxStack(checking)) {
				taken := checking.Split(uint32(checking.Count))
				menu.Slots[i] = checking
				inv.Carried.Count += taken.Count
			}
		}
	}
}

// safeInsert puts up to count of stack into a slot and returns what is left.
func (inv *Inventory) safeInsert(slot int, stack item.ItemStack, count int32) item.ItemStack {
	menu := inv.Menu()
	slotItem, ok := menu.Slot(slot)
	if !ok || stack.IsEmpty() {
		return stack
	}
	take := min(count, stack.Count, maxStack(stack)-slotItem.Count)
	if take <= 0 {
		return stack
	}
	if slotItem.IsEmpty() {
		menu.Slots[slot] = stack.Split(uint32(take))
	} else if slotItem.IsSameItemAndComponents(stack) {
		stack.Count -= take
		slotItem.Count += take
		menu.Slots[slot] = slotItem
		stack.UpdateEmpty()
	}
	return stack
}

// tryRemove takes up to count, at most limit, from a slot. As in azalea, the
// slot only changes when everything in it is taken.
func (inv *Inventory) tryRemove(slot int, count, limit int32) (item.ItemStack, bool) {
	menu := inv.Menu()
	if !menu.MayPickup(slot) {
		return item.ItemStack{}, false
	}
	slotItem, ok := menu.Slot(slot)
	if !ok {
		return item.ItemStack{}, false
	}
	if !menu.AllowModification(slot) && limit < slotItem.Count {
		return item.ItemStack{}, false
	}
	count = min(count, limit)
	if count <= 0 {
		return item.ItemStack{}, false
	}
	removed := slotItem.Split(uint32(count))
	if removed.IsPresent() && slotItem.IsEmpty() {
		menu.Slots[slot] = item.ItemStack{}
	}
	return removed, true
}

func canItemQuickReplace(target, stack item.ItemStack, ignoreCount bool) bool {
	if target.IsEmpty() || stack.IsEmpty() || !stack.IsSameItemAndComponents(target) {
		return false
	}
	count := uint16(target.Count)
	if !ignoreCount {
		count += uint16(stack.Count)
	}
	return count <= uint16(maxStack(stack))
}

// HeldItem is the stack in the selected hotbar slot.
func (inv *Inventory) HeldItem() item.ItemStack {
	s, _ := inv.Equipment(item.EquipmentMainhand)
	return s
}

// Equipment is what the player has in an equipment slot. The main hand is
// read from the open menu's hotbar; body and saddle are never set.
func (inv *Inventory) Equipment(slot item.EquipmentSlot) (item.ItemStack, bool) {
	player := inv.InventoryMenu
	switch slot {
	case item.EquipmentMainhand:
		menu := inv.Menu()
		return menu.Slot(menu.HotbarSlotsRange().Start + int(inv.SelectedHotbarSlot))
	case item.EquipmentOffhand:
		return player.Slot(PlayerOffhandSlot)
	case item.EquipmentFeet:
		return player.Slot(PlayerArmorSlots.Start + 3)
	case item.EquipmentLegs:
		return player.Slot(PlayerArmorSlots.Start + 2)
	case item.EquipmentChest:
		return player.Slot(PlayerArmorSlots.Start + 1)
	case item.EquipmentHead:
		return player.Slot(PlayerArmorSlots.Start)
	}
	return item.ItemStack{}, false
}
