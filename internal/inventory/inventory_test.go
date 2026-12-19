package inventory

import (
	"bytes"
	"testing"

	"azaleajs/internal/buf"
	"azaleajs/internal/entity"
	"azaleajs/internal/item"
	"azaleajs/internal/registry"
)

func ptr[T any](v T) *T { return &v }

func stack(kind registry.ItemKind, count int32) item.ItemStack { return item.NewItemStack(kind, count) }

// The test of azalea-entity's inventory.rs.
func TestSimulateShiftClickInCraftingTable(t *testing.T) {
	planks := stack(registry.ItemKindSprucePlanks, 4)
	crafting, err := MenuFromKind(registry.MenuKindCrafting)
	if err != nil {
		t.Fatal(err)
	}
	crafting.Slots[0] = planks
	inv := NewInventory()
	inv.ID = 1
	inv.ContainerMenu = crafting
	inv.SimulateClick(QuickMoveClick{Slot: 0}, entity.PlayerAbilities{})
	if !inv.Menu().Slots[0].IsEmpty() {
		t.Fatalf("result slot still holds %+v", inv.Menu().Slots[0])
	}
	playerSlots, _ := crafting.FieldSlots("player")
	if playerSlots.Start != 10 || !inv.Menu().Slots[playerSlots.Start].Equal(planks) {
		t.Fatalf("first player slot %d holds %+v", playerSlots.Start, inv.Menu().Slots[playerSlots.Start])
	}
}

func TestMenuLayouts(t *testing.T) {
	lengths := map[registry.MenuKind]int{
		registry.MenuKindGeneric9x1: 45, registry.MenuKindGeneric9x6: 90, registry.MenuKindGeneric3x3: 45,
		registry.MenuKindCrafter3x3: 45, registry.MenuKindAnvil: 39, registry.MenuKindBeacon: 37,
		registry.MenuKindBrewingStand: 41, registry.MenuKindCrafting: 46, registry.MenuKindHopper: 41,
		registry.MenuKindLectern: 37, registry.MenuKindLoom: 40, registry.MenuKindMerchant: 39,
		registry.MenuKindShulkerBox: 63, registry.MenuKindSmithing: 40, registry.MenuKindStonecutter: 38,
	}
	for kind := registry.MenuKind(0); kind < registry.NumMenuKind; kind++ {
		m, err := MenuFromKind(kind)
		if err != nil {
			t.Fatal(err)
		}
		if want, ok := lengths[kind]; ok && m.Len() != want {
			t.Errorf("%s has %d slots, want %d", kind, m.Len(), want)
		}
		r := m.PlayerSlotsRange()
		if r.End != m.Len()-1 || r.Len() != 36 {
			t.Errorf("%s player slots %+v of %d", kind, r, m.Len())
		}
		if m.HotbarSlotsRange() != (SlotRange{r.End - 8, r.End}) || m.PlayerSlotsWithoutHotbarRange() != (SlotRange{r.Start, r.End - 9}) {
			t.Errorf("%s hotbar ranges", kind)
		}
		if len(m.Contents()) != m.Len()-36 {
			t.Errorf("%s contents", kind)
		}
		if loc, _ := m.LocationForSlot(m.Len() - 1); loc != "player" {
			t.Errorf("%s last slot is %s", kind, loc)
		}
		if _, ok := m.LocationForSlot(m.Len()); ok {
			t.Errorf("%s has a slot past its end", kind)
		}
	}
	p := NewPlayerMenu()
	if p.Len() != 46 || p.PlayerSlotsRange() != PlayerInventorySlots || p.HotbarSlotsRange() != PlayerHotbarSlots ||
		p.PlayerSlotsWithoutHotbarRange() != PlayerInventoryWithoutHotbarSlots {
		t.Fatal("player menu ranges")
	}
	for slot, want := range map[int]string{0: "craft_result", 1: "craft", 4: "craft", 5: "armor", 9: "inventory", 44: "inventory", 45: "offhand"} {
		if got, _ := p.LocationForSlot(slot); got != want {
			t.Errorf("player slot %d is %s, want %s", slot, got, want)
		}
	}
	if _, err := MenuFromKind(registry.NumMenuKind); err == nil {
		t.Fatal("unknown menu kind")
	}
}

func TestClickType(t *testing.T) {
	for c := ClickPickup; c < clickTypeCount; c++ {
		w := &buf.Writer{}
		WriteClickType(w, c)
		if !bytes.Equal(w.B, []byte{byte(c)}) || ReadClickType(buf.NewReader(w.B)) != c {
			t.Fatalf("%s", c)
		}
	}
	if ReadClickType(buf.NewReader([]byte{9})) != ClickPickup {
		t.Fatal("unknown click type")
	}
	r := buf.NewReader(nil)
	ReadClickType(r)
	if r.Err() == nil {
		t.Fatal("truncated click type")
	}
}

func TestClickOperationFields(t *testing.T) {
	for _, tc := range []struct {
		op     ClickOperation
		slot   int
		button uint8
		kind   ClickType
	}{
		{PickupClick{Kind: PickupLeft, Slot: ptr[uint16](3)}, 3, 0, ClickPickup},
		{PickupClick{Kind: PickupRight, Slot: ptr[uint16](3)}, 3, 1, ClickPickup},
		{PickupClick{Kind: PickupLeftOutside}, -1, 0, ClickPickup},
		{PickupClick{Kind: PickupRightOutside}, -1, 1, ClickPickup},
		{QuickMoveClick{Right: true, Slot: 7}, 7, 1, ClickQuickMove},
		{SwapClick{SourceSlot: 12, TargetSlot: 40}, 12, 40, ClickSwap},
		{CloneClick{Slot: 2}, 2, 2, ClickClone},
		{ThrowClick{All: true, Slot: 5}, 5, 1, ClickThrow},
		{ThrowClick{Slot: 5}, 5, 0, ClickThrow},
		{QuickCraftClick{QuickCraftLeft, QuickCraftStatus{Kind: QuickCraftStart}}, -1, 0, ClickQuickCraft},
		{QuickCraftClick{QuickCraftRight, QuickCraftStatus{Kind: QuickCraftStart}}, -1, 4, ClickQuickCraft},
		{QuickCraftClick{QuickCraftMiddle, QuickCraftStatus{Kind: QuickCraftStart}}, -1, 8, ClickQuickCraft},
		{QuickCraftClick{QuickCraftLeft, QuickCraftStatus{QuickCraftAdd, 9}}, 9, 1, ClickQuickCraft},
		{QuickCraftClick{QuickCraftRight, QuickCraftStatus{QuickCraftAdd, 9}}, 9, 5, ClickQuickCraft},
		{QuickCraftClick{QuickCraftMiddle, QuickCraftStatus{QuickCraftAdd, 9}}, 9, 9, ClickQuickCraft},
		{QuickCraftClick{QuickCraftLeft, QuickCraftStatus{Kind: QuickCraftEnd}}, -1, 2, ClickQuickCraft},
		{QuickCraftClick{QuickCraftRight, QuickCraftStatus{Kind: QuickCraftEnd}}, -1, 6, ClickQuickCraft},
		{QuickCraftClick{QuickCraftMiddle, QuickCraftStatus{Kind: QuickCraftEnd}}, -1, 10, ClickQuickCraft},
		{PickupAllClick{Slot: 4, Reversed: true}, 4, 0, ClickPickupAll},
	} {
		slot, ok := tc.op.SlotNum()
		if (tc.slot < 0) == ok || (ok && int(slot) != tc.slot) || tc.op.ButtonNum() != tc.button || tc.op.ClickType() != tc.kind {
			t.Errorf("%#v: slot %d %v, button %d, type %s", tc.op, slot, ok, tc.op.ButtonNum(), tc.op.ClickType())
		}
	}
}

func playerInventory(slots map[int]item.ItemStack) *Inventory {
	inv := NewInventory()
	for i, s := range slots {
		inv.InventoryMenu.Slots[i] = s
	}
	return inv
}

func TestPickupClicks(t *testing.T) {
	inv := playerInventory(map[int]item.ItemStack{9: stack(registry.ItemKindStone, 10)})
	inv.SimulateClick(PickupClick{Kind: PickupLeft, Slot: ptr[uint16](9)}, entity.PlayerAbilities{})
	if !inv.Carried.Equal(stack(registry.ItemKindStone, 10)) || inv.InventoryMenu.Slots[9].IsPresent() {
		t.Fatalf("left pickup: carried %+v, slot %+v", inv.Carried, inv.InventoryMenu.Slots[9])
	}
	inv.SimulateClick(PickupClick{Kind: PickupRight, Slot: ptr[uint16](10)}, entity.PlayerAbilities{})
	if inv.Carried.Count != 9 || inv.InventoryMenu.Slots[10].Count != 1 {
		t.Fatalf("right place: carried %+v, slot %+v", inv.Carried, inv.InventoryMenu.Slots[10])
	}
	inv.SimulateClick(PickupClick{Kind: PickupLeft, Slot: ptr[uint16](10)}, entity.PlayerAbilities{})
	if inv.Carried.IsPresent() || inv.InventoryMenu.Slots[10].Count != 10 {
		t.Fatalf("left merge: carried %+v, slot %+v", inv.Carried, inv.InventoryMenu.Slots[10])
	}
	inv.Carried = stack(registry.ItemKindDirt, 3)
	inv.SimulateClick(PickupClick{Kind: PickupLeft, Slot: ptr[uint16](10)}, entity.PlayerAbilities{})
	if !inv.Carried.Equal(stack(registry.ItemKindStone, 10)) || !inv.InventoryMenu.Slots[10].Equal(stack(registry.ItemKindDirt, 3)) {
		t.Fatalf("swap with cursor: carried %+v, slot %+v", inv.Carried, inv.InventoryMenu.Slots[10])
	}
	inv.SimulateClick(PickupClick{Kind: PickupRight}, entity.PlayerAbilities{})
	if inv.Carried.Count != 9 {
		t.Fatalf("right click outside: carried %+v", inv.Carried)
	}
	inv.SimulateClick(PickupClick{Kind: PickupLeft}, entity.PlayerAbilities{})
	if inv.Carried.IsPresent() {
		t.Fatal("left click outside kept the cursor")
	}
	// azalea's try_remove only changes the slot when it takes everything.
	inv.SimulateClick(PickupClick{Kind: PickupRight, Slot: ptr[uint16](10)}, entity.PlayerAbilities{})
	if inv.Carried.Count != 2 || inv.InventoryMenu.Slots[10].Count != 3 {
		t.Fatalf("right pickup: carried %+v, slot %+v", inv.Carried, inv.InventoryMenu.Slots[10])
	}
}

func TestSwapThrowCloneClicks(t *testing.T) {
	inv := playerInventory(map[int]item.ItemStack{9: stack(registry.ItemKindStone, 5), 36: stack(registry.ItemKindDirt, 2)})
	inv.SimulateClick(SwapClick{SourceSlot: 9, TargetSlot: 36}, entity.PlayerAbilities{})
	if !inv.InventoryMenu.Slots[9].Equal(stack(registry.ItemKindDirt, 2)) || !inv.InventoryMenu.Slots[36].Equal(stack(registry.ItemKindStone, 5)) {
		t.Fatal("swap")
	}
	inv.SimulateClick(SwapClick{SourceSlot: 10, TargetSlot: 36}, entity.PlayerAbilities{})
	if !inv.InventoryMenu.Slots[10].Equal(stack(registry.ItemKindStone, 5)) || inv.InventoryMenu.Slots[36].IsPresent() {
		t.Fatal("swap into an empty source")
	}
	inv.SimulateClick(ThrowClick{Slot: 10}, entity.PlayerAbilities{})
	if inv.InventoryMenu.Slots[10].Count != 4 {
		t.Fatal("throw one")
	}
	inv.SimulateClick(ThrowClick{All: true, Slot: 10}, entity.PlayerAbilities{})
	if inv.InventoryMenu.Slots[10].IsPresent() {
		t.Fatal("throw all")
	}
	inv.SimulateClick(CloneClick{Slot: 9}, entity.PlayerAbilities{})
	if inv.Carried.IsPresent() {
		t.Fatal("clone outside creative")
	}
	inv.SimulateClick(CloneClick{Slot: 9}, entity.PlayerAbilities{InstantBreak: true})
	if !inv.Carried.Equal(stack(registry.ItemKindDirt, 64)) || inv.InventoryMenu.Slots[9].Count != 2 {
		t.Fatalf("clone: carried %+v", inv.Carried)
	}
}

func TestPickupAllClick(t *testing.T) {
	inv := playerInventory(map[int]item.ItemStack{
		9: stack(registry.ItemKindStone, 5), 12: stack(registry.ItemKindStone, 64), 20: stack(registry.ItemKindDirt, 3),
	})
	inv.Carried = stack(registry.ItemKindStone, 1)
	inv.SimulateClick(PickupAllClick{Slot: 30}, entity.PlayerAbilities{})
	// The first round skips full stacks; the second takes them, and azalea
	// lets the cursor go past a full stack.
	if inv.Carried.Count != 70 || inv.InventoryMenu.Slots[9].IsPresent() || inv.InventoryMenu.Slots[12].IsPresent() ||
		inv.InventoryMenu.Slots[20].Count != 3 {
		t.Fatalf("carried %+v", inv.Carried)
	}
}

func TestQuickMoveInPlayerMenu(t *testing.T) {
	inv := playerInventory(map[int]item.ItemStack{36: stack(registry.ItemKindStone, 10), 9: stack(registry.ItemKindDiamondSword, 1)})
	inv.SimulateClick(QuickMoveClick{Slot: 36}, entity.PlayerAbilities{})
	if inv.InventoryMenu.Slots[36].IsPresent() || !inv.InventoryMenu.Slots[10].Equal(stack(registry.ItemKindStone, 10)) {
		t.Fatal("hotbar to inventory")
	}
	inv.SimulateClick(QuickMoveClick{Slot: 9}, entity.PlayerAbilities{})
	if !inv.InventoryMenu.Slots[36].Equal(stack(registry.ItemKindDiamondSword, 1)) {
		t.Fatal("inventory to hotbar")
	}
	inv.SimulateClick(QuickMoveClick{Slot: 200}, entity.PlayerAbilities{})
}

func TestQuickCraftOnlyStartsInCreativeMiddle(t *testing.T) {
	inv := playerInventory(nil)
	inv.Carried = stack(registry.ItemKindStone, 8)
	inv.SimulateClick(QuickCraftClick{QuickCraftLeft, QuickCraftStatus{Kind: QuickCraftStart}}, entity.PlayerAbilities{})
	if inv.QuickCraftStatus != QuickCraftStart || inv.QuickCraftKind != QuickCraftLeft {
		t.Fatalf("left drag start: %+v", inv)
	}
	creative := entity.PlayerAbilities{InstantBreak: true}
	inv.SimulateClick(QuickCraftClick{QuickCraftMiddle, QuickCraftStatus{Kind: QuickCraftStart}}, creative)
	if inv.QuickCraftStatus != QuickCraftAdd {
		t.Fatal("middle drag did not start")
	}
	inv.InventoryMenu.Slots[9] = stack(registry.ItemKindStone, 1)
	inv.SimulateClick(QuickCraftClick{QuickCraftMiddle, QuickCraftStatus{QuickCraftAdd, 9}}, creative)
	inv.SimulateClick(QuickCraftClick{QuickCraftMiddle, QuickCraftStatus{QuickCraftAdd, 9}}, creative)
	if len(inv.QuickCraftSlots) != 1 || inv.QuickCraftSlots[0] != 9 {
		t.Fatalf("drag slots %v", inv.QuickCraftSlots)
	}
	inv.SimulateClick(QuickCraftClick{QuickCraftMiddle, QuickCraftStatus{Kind: QuickCraftEnd}}, creative)
	if inv.QuickCraftStatus != QuickCraftStart || len(inv.QuickCraftSlots) != 0 {
		t.Fatal("end did not reset")
	}
	inv.Carried = item.ItemStack{}
	inv.SimulateClick(QuickCraftClick{QuickCraftLeft, QuickCraftStatus{Kind: QuickCraftStart}}, entity.PlayerAbilities{})
	if inv.QuickCraftStatus != QuickCraftStart {
		t.Fatal("drag with an empty cursor")
	}
}

func TestEquipment(t *testing.T) {
	inv := playerInventory(map[int]item.ItemStack{
		36: stack(registry.ItemKindStone, 1), 38: stack(registry.ItemKindDirt, 1), 5: stack(registry.ItemKindDiamondHelmet, 1),
		8: stack(registry.ItemKindDiamondBoots, 1), 45: stack(registry.ItemKindShield, 1),
	})
	if !inv.HeldItem().Equal(stack(registry.ItemKindStone, 1)) {
		t.Fatal("held item")
	}
	inv.SelectedHotbarSlot = 2
	if !inv.HeldItem().Equal(stack(registry.ItemKindDirt, 1)) {
		t.Fatal("held item in slot 2")
	}
	for slot, want := range map[item.EquipmentSlot]registry.ItemKind{
		item.EquipmentHead: registry.ItemKindDiamondHelmet, item.EquipmentFeet: registry.ItemKindDiamondBoots,
		item.EquipmentOffhand: registry.ItemKindShield,
	} {
		if s, ok := inv.Equipment(slot); !ok || s.Kind != want {
			t.Errorf("%s holds %+v", slot, s)
		}
	}
	if _, ok := inv.Equipment(item.EquipmentBody); ok {
		t.Fatal("body slot")
	}
}

func TestTiers(t *testing.T) {
	tier, ok := ItemTier(registry.ItemKindGoldenPickaxe)
	if !ok || tier != TierGold || tier.Level() != 0 || tier.Speed() != 12 {
		t.Fatal("gold")
	}
	tier, ok = ItemTier(registry.ItemKindNetheriteSword)
	if !ok || tier.Level() != 4 || tier.Speed() != 9 {
		t.Fatal("netherite")
	}
	if _, ok := ItemTier(registry.ItemKindStick); ok {
		t.Fatal("stick has a tier")
	}
}
