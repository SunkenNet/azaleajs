package bedrock

import (
	"bytes"
	"fmt"
	"math"
	"slices"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// The player's slots, the window that is open, and moving items between them
// with requests that the server approves.
type window struct {
	id       uint32
	kind     byte
	position protocol.BlockPos
	entity   int64
	title    string
	data     map[int32]int32
	session  *uint64
	trades   any
	tier     int32
	enchants []object
	recipe   int32
	horse    any
}

var windowKinds = []string{"container", "workbench", "furnace", "enchantment", "brewing_stand", "anvil", "dispenser", "dropper", "hopper", "cauldron",
	"cart_chest", "cart_hopper", "horse", "beacon", "structure_editor", "trade", "command_block", "jukebox", "armor", "hand", "compound_creator",
	"element_constructor", "material_reducer", "lab_table", "loom", "lectern", "grindstone", "blast_furnace", "smoker", "stonecutter", "cartography",
	"hud", "jigsaw_editor", "smithing_table", "chest_boat", "decorated_pot", "crafter", "", "disc_press", "virtual_container"}

const (
	maxWindowSlots = 1024
	cursorSlot     = 0
	offhandSlot    = 1
)

func windowKind(kind byte) string {
	if kind == 255 {
		return "inventory"
	}
	return named(windowKinds, int(kind))
}

func (s *session) slots(window uint32) []protocol.ItemInstance { return s.inventory[window] }

func (s *session) setSlots(window uint32, items []protocol.ItemInstance) {
	if s.inventory == nil {
		s.inventory = map[uint32][]protocol.ItemInstance{}
	}
	items = items[:min(len(items), maxWindowSlots)]
	if slots, fixed := s.inventory[window]; fixed && (window == protocol.WindowIDInventory || window == protocol.WindowIDArmour || window == protocol.WindowIDOffHand) {
		clear(slots)
		copy(slots, items)
		if window == protocol.WindowIDArmour {
			s.wear()
		}
		return
	}
	if _, known := s.inventory[window]; known || len(s.inventory) < 256 {
		s.inventory[window] = slices.Clone(items)
	}
}

// wear puts the armour slots on the player's own body.
func (s *session) wear() {
	own, slots := s.self(), s.inventory[protocol.WindowIDArmour]
	for i := range min(len(slots), 5) {
		own.equipment[slotHead+i] = slots[i]
	}
}

func (s *session) setSlot(window uint32, slot uint32, item protocol.ItemInstance) {
	if slot >= maxWindowSlots {
		return
	}
	slots := s.inventory[window]
	if int(slot) >= len(slots) {
		if slots != nil && (window == protocol.WindowIDInventory || window == protocol.WindowIDArmour || window == protocol.WindowIDOffHand) {
			return
		}
		if s.inventory == nil {
			s.inventory = map[uint32][]protocol.ItemInstance{}
		}
		if slots == nil && len(s.inventory) >= 256 {
			return
		}
		slots = append(slots, make([]protocol.ItemInstance, int(slot)+1-len(slots))...)
		s.inventory[window] = slots
	}
	slots[slot] = item
	if window == protocol.WindowIDArmour {
		s.wear()
	}
}

func (s *session) receiveInventory(pk packet.Packet) (bool, error) {
	switch p := pk.(type) {
	case *packet.InventoryContent:
		s.setSlots(p.WindowID, p.Content)
		s.dynamicContainer(p.Container, p.WindowID)
	case *packet.InventorySlot:
		s.setSlot(p.WindowID, p.Slot, p.NewItem)
		if c, ok := p.Container.Value(); ok {
			s.dynamicContainer(c, p.WindowID)
		}
	case *packet.PlayerHotBar:
		if p.SelectHotBarSlot && p.SelectedHotBarSlot < 9 {
			s.held = int(p.SelectedHotBarSlot)
		}
	case *packet.ContainerOpen:
		s.openWindow(&window{id: uint32(p.WindowID), kind: p.ContainerType, position: p.ContainerPosition, entity: p.ContainerEntityUniqueID})
	case *packet.ContainerClose:
		// A close that the player asked for comes back from the server.
		if w := s.window; w != nil && (w.id == uint32(p.WindowID) || p.WindowID == 255) {
			s.window = nil
			if p.ServerSide {
				return true, s.send(&packet.ContainerClose{WindowID: p.WindowID, ContainerType: w.kind})
			}
		}
	case *packet.ContainerSetData:
		if w := s.window; w != nil && w.id == uint32(p.WindowID) && len(w.data) < 256 {
			w.data[p.Key] = p.Value
		}
	case *packet.ContainerRegistryCleanup:
		for _, c := range p.RemovedContainers {
			if id, ok := c.DynamicContainerID.Value(); ok {
				delete(s.dynamic, id)
			}
		}
	case *packet.VirtualContainerOpen:
		id := p.SessionID
		s.openWindow(&window{id: uint32(p.WindowID), kind: protocol.ContainerTypeVirtualContainer, title: s.readText(p.Title), session: &id})
		s.setSlots(uint32(p.WindowID), p.Content)
	case *packet.VirtualContainerClose:
		if w := s.window; w != nil && w.session != nil && *w.session == p.SessionID {
			s.window = nil
			if p.Kind == packet.VirtualContainerCloseKindRequest {
				return true, s.send(&packet.VirtualContainerClose{SessionID: p.SessionID, Kind: packet.VirtualContainerCloseKindConfirmed, Cause: packet.VirtualContainerCloseCauseServerRequested})
			}
		}
	case *packet.UpdateTrade:
		offers, err := decodeNBT(bytes.NewBuffer(p.SerialisedOffers))
		if err != nil && len(p.SerialisedOffers) > 0 {
			s.problem("UpdateTrade: %v", err)
		}
		w := s.window
		if w == nil || w.id != uint32(p.WindowID) {
			w = &window{id: uint32(p.WindowID), kind: protocol.ContainerTypeTrade, entity: p.VillagerUniqueID}
			s.openWindow(w)
		}
		w.title, w.tier, w.trades = s.readText(p.DisplayName), p.TradeTier, plainNBT(offers)
	case *packet.UpdateEquip:
		data, err := decodeNBT(bytes.NewBuffer(p.SerialisedInventoryData))
		if err != nil && len(p.SerialisedInventoryData) > 0 {
			s.problem("UpdateEquip: %v", err)
		}
		if s.window == nil || s.window.id != uint32(p.WindowID) {
			s.openWindow(&window{id: uint32(p.WindowID), kind: protocol.ContainerTypeHorse, entity: p.EntityUniqueID})
		}
		s.window.horse = plainNBT(data)
	case *packet.PlayerEnchantOptions:
		if s.window != nil {
			s.window.enchants = []object{}
			for _, o := range p.Options[:min(len(p.Options), 16)] {
				s.window.enchants = append(s.window.enchants, object{"cost": o.Cost, "name": clip(o.Name, 256), "recipe": o.RecipeNetworkID})
			}
		}
	case *packet.ClientboundStonecutterSetRecipe:
		if s.window != nil {
			s.window.recipe = p.RecipeIndex
		}
	case *packet.ItemStackResponse:
		for _, r := range p.Responses {
			s.stackResponse(r)
		}
	case *packet.InventoryTransaction:
		s.note("InventoryTransaction", object{"kind": fmt.Sprintf("%T", p.TransactionData), "actions": len(p.Actions)})
	case *packet.HurtArmour:
		s.note("HurtArmour", object{"cause": p.Cause, "damage": p.Damage, "slots": p.ArmourSlots})
	case *packet.PlayerArmourDamage:
		list := []object{}
		for _, e := range p.List[:min(len(p.List), 16)] {
			list = append(list, object{"slot": named([]string{"head", "chest", "legs", "feet", "body"}, int(e.ArmourSlot)), "damage": e.Damage})
		}
		s.note("PlayerArmourDamage", object{"pieces": list})
	case *packet.CompletedUsingItem:
		s.note("CompletedUsingItem", object{"item": s.itemName(int32(p.UsedItemID)), "method": p.UseMethod})
		s.using = false
	case *packet.ClientStartItemCooldown:
		if s.cooldowns == nil {
			s.cooldowns = map[string]cooldown{}
		}
		if len(s.cooldowns) < 1024 {
			s.cooldowns[clip(p.Category, 256)] = cooldown{s.tick, uint64(max(0, p.Duration))}
		}
	case *packet.SetPlayerInventoryOptions:
		s.note("SetPlayerInventoryOptions", object{"left_tab": p.LeftInventoryTab, "right_tab": p.RightInventoryTab, "filtering": p.Filtering, "layout": p.InventoryLayout})
	case *packet.SetPlayerFurnaceOptions:
		s.note("SetPlayerFurnaceOptions", object{"type": p.FurnaceType})
	case *packet.SetPlayerGameType:
		s.data.PlayerGameMode = p.GameType
	case *packet.UpdatePlayerGameType:
		if p.PlayerUniqueID == s.data.EntityUniqueID {
			s.data.PlayerGameMode = p.GameType
		} else if a := s.byUnique(p.PlayerUniqueID); a != nil {
			a.notice("game_mode", p.GameType, s.tick)
		}
	case *packet.UpdateAbilities:
		s.setAbilities(p.AbilityData)
		s.checkAbilities("UpdateAbilities", p.AbilityData, s.playerName(p.AbilityData.EntityUniqueID))
	case *packet.ClientCheatAbility:
		s.setAbilities(p.AbilityData)
	case *packet.UpdateAdventureSettings:
		s.adventure = object{"no_pvm": p.NoPvM, "no_mvp": p.NoMvP, "immutable_world": p.ImmutableWorld, "show_name_tags": p.ShowNameTags, "auto_jump": p.AutoJump}
		s.hideNames = !p.ShowNameTags
	case *packet.AdventureSettings:
		s.adventure = object{"flags": p.Flags, "command_permission": p.CommandPermissionLevel, "action_permissions": p.ActionPermissions, "permission": p.PermissionLevel}
	case *packet.PositionTrackingDBServerBroadcast:
		if s.lodestones == nil {
			s.lodestones = map[int32]object{}
		}
		if len(s.lodestones) < 1024 {
			s.lodestones[p.TrackingID] = object{"action": named([]string{"update", "destroy", "not_found"}, int(p.BroadcastAction)), "data": plainNBT(p.Payload)}
		}
	default:
		return false, nil
	}
	return true, nil
}

type cooldown struct{ start, ticks uint64 }

func (s *session) openWindow(w *window) {
	w.data = map[int32]int32{}
	w.recipe = -1
	if w.title == "" {
		if data := s.blockEntity(w.position); data != nil {
			w.title = s.readText(nbtString(data["CustomName"]))
		}
		if a := s.byUnique(w.entity); a != nil && w.title == "" {
			w.title = a.CustomName
		}
	}
	if w.id != protocol.WindowIDInventory {
		delete(s.inventory, w.id)
	}
	s.window = w
}

// Bundles hold items in containers of their own, by number.
func (s *session) dynamicContainer(c protocol.FullContainerName, window uint32) {
	id, ok := c.DynamicContainerID.Value()
	if !ok {
		return
	}
	if s.dynamic == nil {
		s.dynamic = map[uint32][]protocol.ItemInstance{}
	}
	if len(s.dynamic) < 1024 {
		s.dynamic[id] = slices.Clone(s.inventory[window])
	}
}

var abilityNames = [...]string{"build", "mine", "doors_and_switches", "open_containers", "attack_players", "attack_mobs", "operator_commands", "teleport",
	"invulnerable", "flying", "may_fly", "instant_build", "lightning", "fly_speed", "walk_speed", "muted", "world_builder", "no_clip", "privileged_builder", "vertical_fly_speed"}

func (s *session) setAbilities(d protocol.AbilityData) {
	if d.EntityUniqueID != s.data.EntityUniqueID {
		if a := s.byUnique(d.EntityUniqueID); a != nil {
			a.permission = d.PlayerPermissions
		}
		return
	}
	on := map[string]bool{}
	fly, walk := float32(0), float32(0)
	for _, l := range d.Layers[:min(len(d.Layers), 16)] {
		for i, name := range abilityNames {
			if l.Abilities&(1<<i) != 0 {
				on[name] = l.Values&(1<<i) != 0
			}
		}
		if l.Abilities&protocol.AbilityFlySpeed != 0 {
			fly = l.FlySpeed
		}
		if l.Abilities&protocol.AbilityWalkSpeed != 0 {
			walk = l.WalkSpeed
		}
	}
	s.abilities = object{"player_permission": named([]string{"visitor", "member", "operator", "custom"}, int(d.PlayerPermissions)),
		"command_permission": d.CommandPermissions, "abilities": on, "fly_speed": fly, "walk_speed": walk}
}

// A slot as scripts name it: a container and a place in it.
type slotName struct {
	Container string `json:"container"`
	Slot      int    `json:"slot"`
}

type slotPlace struct {
	window    uint32
	index     int
	container byte
	slot      byte
}

// containers by the kind of window that is open, for the slots of a request.
func (s *session) windowContainer(index int) (byte, byte) {
	w := s.window
	pair := func(list ...byte) (byte, byte) {
		if index < len(list) {
			return list[index], byte(index)
		}
		return protocol.ContainerLevelEntity, byte(index)
	}
	switch int(w.kind) {
	case protocol.ContainerTypeFurnace:
		return pair(protocol.ContainerFurnaceIngredient, protocol.ContainerFurnaceFuel, protocol.ContainerFurnaceResult)
	case protocol.ContainerTypeBlastFurnace:
		return pair(protocol.ContainerBlastFurnaceIngredient, protocol.ContainerFurnaceFuel, protocol.ContainerFurnaceResult)
	case protocol.ContainerTypeSmoker:
		return pair(protocol.ContainerSmokerIngredient, protocol.ContainerFurnaceFuel, protocol.ContainerFurnaceResult)
	case protocol.ContainerTypeBrewingStand:
		return pair(protocol.ContainerBrewingStandInput, protocol.ContainerBrewingStandResult, protocol.ContainerBrewingStandResult, protocol.ContainerBrewingStandResult, protocol.ContainerBrewingStandFuel)
	case protocol.ContainerTypeHorse:
		if index == 0 {
			return protocol.ContainerHorseEquip, 0
		}
	case protocol.ContainerTypeVirtualContainer:
		return protocol.ContainerVirtualContainer, byte(index)
	case protocol.ContainerTypeCrafter:
		return protocol.ContainerCrafterLevelEntity, byte(index)
	}
	if data := s.blockEntity(w.position); data != nil {
		switch nbtString(data["id"]) {
		case "ShulkerBox":
			return protocol.ContainerShulkerBox, byte(index)
		case "Barrel":
			return protocol.ContainerBarrel, byte(index)
		}
	}
	return protocol.ContainerLevelEntity, byte(index)
}

func (s *session) place(n slotName) (slotPlace, error) {
	bad := func(limit int) error { return fmt.Errorf("%s has slots 0 to %d, not %d", n.Container, limit-1, n.Slot) }
	check := func(limit int) bool { return n.Slot >= 0 && n.Slot < limit }
	switch n.Container {
	case "inventory", "hotbar", "":
		if !check(36) {
			return slotPlace{}, bad(36)
		}
		container := byte(protocol.ContainerInventory)
		if n.Slot < 9 {
			container = protocol.ContainerHotBar
		}
		return slotPlace{protocol.WindowIDInventory, n.Slot, container, byte(n.Slot)}, nil
	case "armor":
		if !check(5) {
			return slotPlace{}, bad(5)
		}
		return slotPlace{protocol.WindowIDArmour, n.Slot, protocol.ContainerArmor, byte(n.Slot)}, nil
	case "offhand":
		return slotPlace{protocol.WindowIDOffHand, 0, protocol.ContainerOffhand, offhandSlot}, nil
	case "cursor":
		return slotPlace{protocol.WindowIDUI, cursorSlot, protocol.ContainerCursor, 0}, nil
	case "window", "container":
		if s.window == nil {
			return slotPlace{}, fmt.Errorf("no window is open")
		}
		limit := len(s.slots(s.window.id))
		if !check(limit) {
			return slotPlace{}, bad(limit)
		}
		container, slot := s.windowContainer(n.Slot)
		return slotPlace{s.window.id, n.Slot, container, slot}, nil
	case "crafting":
		if !check(9) {
			return slotPlace{}, bad(9)
		}
		first := 28
		if s.window != nil && int(s.window.kind) == protocol.ContainerTypeWorkbench {
			first = 32
		}
		return slotPlace{protocol.WindowIDUI, first + n.Slot, protocol.ContainerCraftingInput, byte(first + n.Slot)}, nil
	}
	return slotPlace{}, unknownName("container", n.Container, "inventory", "hotbar", "armor", "offhand", "cursor", "window", "crafting")
}

func (s *session) itemAt(p slotPlace) protocol.ItemInstance {
	if slots := s.slots(p.window); p.index < len(slots) {
		return slots[p.index]
	}
	return protocol.ItemInstance{}
}

func (s *session) requestSlot(p slotPlace) protocol.StackRequestSlotInfo {
	return protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: p.container}, Slot: p.slot, StackNetworkID: s.itemAt(p).StackNetworkID}
}

// stackRequest is a change this client has shown before the server agreed.
type stackRequest struct {
	before map[slotPlace]protocol.ItemInstance
	tick   uint64
}

const maxRequests = 256

func sameItem(a, b protocol.ItemStack) bool {
	return a.NetworkID == b.NetworkID && a.MetadataValue == b.MetadataValue && a.BlockRuntimeID == b.BlockRuntimeID && len(a.NBTData) == len(b.NBTData)
}

func (s *session) request(touched []slotPlace, actions ...protocol.StackRequestAction) (int32, error) {
	// Requests of a client count down in twos from -1.
	s.requestID -= 2
	id := s.requestID + 1
	r := &stackRequest{before: map[slotPlace]protocol.ItemInstance{}, tick: s.tick}
	for _, p := range touched {
		r.before[p] = s.itemAt(p)
	}
	if s.requests == nil {
		s.requests = map[int32]*stackRequest{}
	}
	if len(s.requests) >= maxRequests {
		clear(s.requests)
	}
	s.requests[id] = r
	return id, s.send(&packet.ItemStackRequest{Requests: []protocol.ItemStackRequest{{RequestID: id, Actions: actions}}})
}

// moveItem moves items between two slots. Different items change places.
func (s *session) moveItem(from, to slotName, count int) (object, error) {
	a, err := s.place(from)
	if err != nil {
		return nil, err
	}
	b, err := s.place(to)
	if err != nil {
		return nil, err
	}
	source, target := s.itemAt(a), s.itemAt(b)
	if source.Stack.Count == 0 {
		return nil, fmt.Errorf("%s slot %d is empty", from.Container, from.Slot)
	}
	if a == b {
		return nil, fmt.Errorf("both are the same slot")
	}
	if count <= 0 || count > int(source.Stack.Count) {
		count = int(source.Stack.Count)
	}
	var id int32
	if target.Stack.Count > 0 && !sameItem(source.Stack, target.Stack) {
		if count != int(source.Stack.Count) {
			return nil, fmt.Errorf("%s slot %d holds another item", to.Container, to.Slot)
		}
		id, err = s.request([]slotPlace{a, b}, &protocol.SwapStackRequestAction{Source: s.requestSlot(a), Destination: s.requestSlot(b)})
		s.setSlot(a.window, uint32(a.index), target)
		s.setSlot(b.window, uint32(b.index), source)
		return object{"request": id, "moved": count, "swapped": true}, err
	}
	limit := 64
	if d := s.registry.itemsByID[source.Stack.NetworkID]; d != nil {
		limit = d.MaxStack
	}
	if count = min(count, limit-int(target.Stack.Count)); count <= 0 {
		return nil, fmt.Errorf("%s slot %d is full", to.Container, to.Slot)
	}
	take := b.container == protocol.ContainerCursor || b.window == protocol.WindowIDInventory && a.window != protocol.WindowIDInventory && a.container != protocol.ContainerCursor
	if take {
		action := &protocol.TakeStackRequestAction{}
		action.Count, action.Source, action.Destination = byte(count), s.requestSlot(a), s.requestSlot(b)
		id, err = s.request([]slotPlace{a, b}, action)
	} else {
		action := &protocol.PlaceStackRequestAction{}
		action.Count, action.Source, action.Destination = byte(count), s.requestSlot(a), s.requestSlot(b)
		id, err = s.request([]slotPlace{a, b}, action)
	}
	moved := source
	moved.Stack.Count = target.Stack.Count + uint16(count)
	if target.Stack.Count > 0 {
		moved.StackNetworkID = target.StackNetworkID
	}
	s.setSlot(b.window, uint32(b.index), moved)
	if source.Stack.Count -= uint16(count); source.Stack.Count == 0 {
		source = protocol.ItemInstance{}
	}
	s.setSlot(a.window, uint32(a.index), source)
	return object{"request": id, "moved": count, "swapped": false}, err
}

// equipItem puts a stack of this item in the hand, from wherever it is.
func (s *session) equipItem(name string) (object, error) {
	slots := s.slots(protocol.WindowIDInventory)
	found := -1
	for i, it := range slots {
		if it.Stack.Count > 0 && shortName(s.itemName(it.Stack.NetworkID)) == shortName(name) && (found < 0 || i == s.held) {
			found = i
		}
	}
	switch {
	case found < 0:
		return nil, fmt.Errorf("no %s in the inventory", name)
	case found < 9:
		return object{"slot": found}, s.selectSlot(found)
	}
	out, err := s.moveItem(slotName{"inventory", found}, slotName{"inventory", s.held}, 0)
	if err != nil {
		return nil, err
	}
	out["slot"] = s.held
	return out, nil
}

// dropItem throws items out of a slot.
func (s *session) dropItem(from slotName, count int) (object, error) {
	a, err := s.place(from)
	if err != nil {
		return nil, err
	}
	source := s.itemAt(a)
	if source.Stack.Count == 0 {
		return nil, fmt.Errorf("%s slot %d is empty", from.Container, from.Slot)
	}
	if count <= 0 || count > int(source.Stack.Count) {
		count = int(source.Stack.Count)
	}
	id, err := s.request([]slotPlace{a}, &protocol.DropStackRequestAction{Count: byte(count), Source: s.requestSlot(a)})
	if source.Stack.Count -= uint16(count); source.Stack.Count == 0 {
		source = protocol.ItemInstance{}
	}
	s.setSlot(a.window, uint32(a.index), source)
	return object{"request": id, "dropped": count}, err
}

// Containers of a response, back to this client's windows.
func (s *session) responsePlace(c byte, slot byte) (slotPlace, bool) {
	switch int(c) {
	case protocol.ContainerHotBar, protocol.ContainerInventory, protocol.ContainerCombinedHotBarAndInventory:
		return slotPlace{protocol.WindowIDInventory, int(slot), c, slot}, slot < 36
	case protocol.ContainerArmor:
		return slotPlace{protocol.WindowIDArmour, int(slot), c, slot}, slot < 5
	case protocol.ContainerOffhand:
		return slotPlace{protocol.WindowIDOffHand, 0, c, slot}, true
	case protocol.ContainerCursor:
		return slotPlace{protocol.WindowIDUI, cursorSlot, c, slot}, true
	case protocol.ContainerCraftingInput, protocol.ContainerCreatedOutput:
		return slotPlace{protocol.WindowIDUI, int(slot), c, slot}, true
	}
	if s.window == nil {
		return slotPlace{}, false
	}
	return slotPlace{s.window.id, int(slot), c, slot}, true
}

func (s *session) stackResponse(r protocol.ItemStackResponse) {
	row := object{"request": r.RequestID, "ok": r.Status == protocol.ItemStackResponseStatusOK, "status": r.Status, "tick": s.tick}
	if len(s.stackAnswers) == 32 {
		s.stackAnswers = s.stackAnswers[1:]
	}
	s.stackAnswers = append(s.stackAnswers, row)
	known := s.requests[r.RequestID]
	delete(s.requests, r.RequestID)
	if r.Status != protocol.ItemStackResponseStatusOK {
		if known != nil {
			for p, item := range known.before {
				s.setSlot(p.window, uint32(p.index), item)
			}
		}
		return
	}
	for _, c := range r.ContainerInfo {
		for _, info := range c.SlotInfo {
			p, ok := s.responsePlace(c.Container.ContainerID, info.Slot)
			if !ok {
				continue
			}
			item := s.itemAt(p)
			if info.Count == 0 {
				s.setSlot(p.window, uint32(p.index), protocol.ItemInstance{})
				continue
			}
			item.Stack.Count, item.StackNetworkID = uint16(info.Count), info.StackNetworkID
			s.setSlot(p.window, uint32(p.index), item)
		}
	}
}

func (s *session) itemList(window uint32) []object {
	slots := s.slots(window)
	out := make([]object, len(slots))
	for i, it := range slots {
		out[i] = s.itemView(it.Stack)
	}
	return out
}

func (s *session) windowState() any {
	w := s.window
	if w == nil {
		return nil
	}
	data := map[string]int32{}
	for k, v := range w.data {
		data[formatNumber(float64(k))] = v
	}
	out := object{"id": w.id, "type": windowKind(w.kind), "title": w.title, "position": w.position, "slots": s.itemList(w.id), "data": data}
	if w.entity != 0 && w.entity != -1 {
		out["entity"] = formatID(w.entity)
	}
	if w.trades != nil {
		out["trades"], out["tier"] = w.trades, w.tier
	}
	if w.enchants != nil {
		out["enchants"] = w.enchants
	}
	if w.horse != nil {
		out["equipment"] = w.horse
	}
	if w.recipe >= 0 {
		out["recipe"] = w.recipe
	}
	return out
}

func (s *session) inventoryState() object {
	first := func(list []object) object {
		if len(list) == 0 {
			return nil
		}
		return list[0]
	}
	cooling := map[string]uint64{}
	for name, c := range s.cooldowns {
		if end := c.start + c.ticks; end > s.tick {
			cooling[name] = end - s.tick
		} else {
			delete(s.cooldowns, name)
		}
	}
	return object{"inventory": s.itemList(protocol.WindowIDInventory), "armor": s.itemList(protocol.WindowIDArmour),
		"offhand": first(s.itemList(protocol.WindowIDOffHand)), "cursor": first(s.itemList(protocol.WindowIDUI)), "window": s.windowState(),
		"held_slot": s.held, "requests": append([]object{}, s.stackAnswers...), "cooldowns": cooling, "bundles": len(s.dynamic), "lodestones": s.lodestones}
}

func (s *session) closeWindow() (object, error) {
	w := s.window
	if w == nil {
		return nil, nil
	}
	s.window = nil
	out := object{"title": w.title, "type": windowKind(w.kind)}
	if w.session != nil {
		return out, s.send(&packet.VirtualContainerClose{SessionID: *w.session, Kind: packet.VirtualContainerCloseKindClosed, Cause: packet.VirtualContainerCloseCauseUserClosed})
	}
	return out, s.send(&packet.ContainerClose{WindowID: byte(min(w.id, math.MaxUint8)), ContainerType: w.kind})
}
