package engine

import (
	"cmp"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"azaleajs/internal/block"
	"azaleajs/internal/client"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/inventory"
	"azaleajs/internal/item"
	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/nbt"
	"azaleajs/internal/pathfinder"
	"azaleajs/internal/physics"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
	"azaleajs/internal/registry/data"
	"azaleajs/internal/world"
)

// stallTicks is how long a walk may go without getting closer before it gives up (300 ticks = 15 s).
const stallTicks = 300

// cursorSlot is the slot an item on the cursor reports: Rust's usize::MAX.
const cursorSlot = math.MaxUint64

// BotCtl is the per-bot state the ops keep, the js.Backend of one bot.
type BotCtl struct {
	ID            js.BotID
	Client        *client.Client
	Stats         *Stats
	ticks         func() uint64
	shown         *shownWorlds
	tabCompleteID atomic.Uint32
}

// NewBotCtl is the ops of one bot. ticks is the engine's snapshot tick and shown what the script runtimes know of the
// worlds, both for `worldEntities`.
func NewBotCtl(id js.BotID, c *client.Client, stats *Stats, ticks func() uint64, shown *shownWorlds) *BotCtl {
	ctl := &BotCtl{ID: id, Client: c, Stats: stats, ticks: ticks, shown: shown}
	ctl.tabCompleteID.Store(1)
	return ctl
}

func (ctl *BotCtl) Call(name string, args jsonv.Value) (js.OpResult, error) {
	return Call(ctl, name, args)
}

func (ctl *BotCtl) Scan(params js.ScanParams, out *[]int32) bool {
	return ScanFor(ctl.Client, params, out)
}

func (ctl *BotCtl) Disconnect() {
	ctl.Stats.Quitting.Insert(uint64(ctl.ID))
	ctl.Client.Disconnect()
}

func missingComponent(component string) error {
	return fmt.Errorf("Client is missing a required component: '%s'", component)
}

// argError is an argument an op needs that is missing: the arg readers panic with it and Call returns it.
type argError struct{ error }

func missingArg(kind, key string) {
	panic(argError{fmt.Errorf("missing %s `%s`", kind, key)})
}

func argF64(args jsonv.Value, key string) float64 {
	value, ok := jsonv.AsF64(jsonv.Get(args, key))
	if !ok {
		missingArg("number", key)
	}
	return value
}

func asI64(value jsonv.Value) (int64, bool) {
	number, ok := value.(jsonv.Number)
	if !ok {
		return 0, false
	}
	return number.Int64()
}

func argI64(args jsonv.Value, key string) int64 {
	value, ok := asI64(jsonv.Get(args, key))
	if !ok {
		missingArg("integer", key)
	}
	return value
}

func argStr(args jsonv.Value, key string) string {
	value, ok := jsonv.AsString(jsonv.Get(args, key))
	if !ok {
		missingArg("string", key)
	}
	return value
}

func f64Or(args jsonv.Value, key string, fallback float64) float64 {
	if value, ok := jsonv.AsF64(jsonv.Get(args, key)); ok {
		return value
	}
	return fallback
}

func u64Or(args jsonv.Value, key string, fallback uint64) uint64 {
	if value, ok := jsonv.AsU64(jsonv.Get(args, key)); ok {
		return value
	}
	return fallback
}

func boolOr(args jsonv.Value, key string, fallback bool) bool {
	if value, ok := jsonv.AsBool(jsonv.Get(args, key)); ok {
		return value
	}
	return fallback
}

func strOr(args jsonv.Value, key string, fallback string) string {
	if value, ok := jsonv.AsString(jsonv.Get(args, key)); ok {
		return value
	}
	return fallback
}

func blockPosArg(args jsonv.Value) core.BlockPos {
	return core.BlockPos{X: floorI32(argF64(args, "x")), Y: floorI32(argF64(args, "y")), Z: floorI32(argF64(args, "z"))}
}

// blockPosOf is blockPosArg that does not fail: the zero position and false when a coordinate is missing.
func blockPosOf(value jsonv.Value) (core.BlockPos, bool) {
	x, okX := jsonv.AsF64(jsonv.Get(value, "x"))
	y, okY := jsonv.AsF64(jsonv.Get(value, "y"))
	z, okZ := jsonv.AsF64(jsonv.Get(value, "z"))
	if !okX || !okY || !okZ {
		return core.BlockPos{}, false
	}
	return core.BlockPos{X: floorI32(x), Y: floorI32(y), Z: floorI32(z)}, true
}

func vec3Arg(args jsonv.Value, xKey, yKey, zKey string) core.Vec3 {
	return core.Vec3{X: argF64(args, xKey), Y: argF64(args, yKey), Z: argF64(args, zKey)}
}

func blockPosJSON(pos core.BlockPos) *jsonv.Object {
	return jsonv.Obj("x", jsonv.Int(int64(pos.X)), "y", jsonv.Int(int64(pos.Y)), "z", jsonv.Int(int64(pos.Z)))
}

// ItemJSON is an item stack as the scripts see it: kind, count and the components scripts read; nil for an empty
// stack.
func ItemJSON(slot uint64, stack item.ItemStack) jsonv.Value {
	if stack.IsEmpty() {
		return nil
	}
	name := ShortName(stack.Kind.Name())
	var customName jsonv.Value
	displayName := ""
	if component, ok := item.GetComponent[item.CustomName](stack); ok {
		displayName = TextOf(component.Name)
		customName = displayName
	} else if component, ok := item.GetComponent[item.ItemName](stack); ok {
		displayName = TextOf(component.Name)
	} else {
		displayName = registryDisplayName(name)
	}
	lore := []jsonv.Value{}
	if component, ok := item.GetComponent[item.Lore](stack); ok {
		for _, line := range component.Lines {
			lore = append(lore, TextOf(line))
		}
	}
	var food, damage, maxDamage jsonv.Value
	if points, ok := FoodPoints(name); ok {
		food = jsonv.Uint(uint64(points))
	}
	if max, ok := item.GetComponent[item.MaxDamage](stack); ok {
		maxDamage = jsonv.Int(int64(max.Amount))
		worn := int32(0)
		if component, ok := item.GetComponent[item.Damage](stack); ok {
			worn = component.Amount
		}
		damage = jsonv.Int(int64(worn))
	}
	return jsonv.Obj(
		"slot", jsonv.Uint(slot),
		"name", name,
		"type", jsonv.Uint(uint64(uint32(stack.Kind))),
		"count", jsonv.Int(int64(stack.Count)),
		"displayName", displayName,
		"customName", customName,
		"lore", lore,
		"food", food,
		"damage", damage,
		"maxDamage", maxDamage,
	)
}

// sortedProperties appends a state's properties by name to out. azalea's property map is a HashMap, so Rust's order
// varies from run to run; here it is fixed.
func sortedProperties(out [][2]string, state block.State) [][2]string {
	for _, property := range state.Properties() {
		value, _ := state.ValueName(property)
		out = append(out, [2]string{property.Name(), value})
	}
	slices.SortFunc(out, func(a, b [2]string) int { return strings.Compare(a[0], b[0]) })
	return out
}

// appendBlock appends a block state as the scripts see it, the state and the block behaviour scripts read: an object
// that is still open.
func appendBlock(out []byte, pos core.BlockPos, state block.State) []byte {
	name := state.Block().Name()
	hardness, air := state.Behavior().DestroyTime, state.IsAir()
	fluid := name == "water" || name == "lava" || name == "bubble_column"
	out = jsonv.AppendString(append(out, `{"name":`...), name)
	out = strconv.AppendUint(append(out, `,"stateId":`...), uint64(state), 10)
	out = appendBlockPos(append(out, `,"position":`...), pos)
	out = append(out, `,"properties":{`...)
	var pairs [16][2]string
	for index, pair := range sortedProperties(pairs[:0], state) {
		if index > 0 {
			out = append(out, ',')
		}
		out = append(jsonv.AppendString(out, pair[0]), ':')
		out = jsonv.AppendString(out, pair[1])
	}
	if state.IsCollisionEmpty() {
		out = append(out, `},"boundingBox":"empty"`...)
	} else {
		out = append(out, `},"boundingBox":"block"`...)
	}
	out = strconv.AppendBool(append(out, `,"fullCube":`...), state.IsCollisionFull())
	out = jsonv.AppendFloat(append(out, `,"hardness":`...), float64(hardness))
	out = strconv.AppendBool(append(out, `,"diggable":`...), hardness >= 0 && !fluid && !air)
	out = strconv.AppendBool(append(out, `,"needsTool":`...), state.Flags().Has(block.FlagRequiresCorrectToolForDrops))
	out = strconv.AppendBool(append(out, `,"liquid":`...), fluid)
	return strconv.AppendBool(append(out, `,"air":`...), air)
}

func appendBlockPos(out []byte, pos core.BlockPos) []byte {
	out = strconv.AppendInt(append(out, `{"x":`...), int64(pos.X), 10)
	out = strconv.AppendInt(append(out, `,"y":`...), int64(pos.Y), 10)
	out = strconv.AppendInt(append(out, `,"z":`...), int64(pos.Z), 10)
	return append(out, '}')
}

// BlockJSON is a block state as the scripts see it.
func BlockJSON(pos core.BlockPos, state block.State) jsonv.Raw {
	return jsonv.Raw(append(appendBlock(make([]byte, 0, 320), pos, state), '}'))
}

// listJSON is an array of what appendItem appends for each item.
func listJSON[T any](items []T, each int, appendItem func(out []byte, item T) []byte) jsonv.Raw {
	out := append(make([]byte, 0, 2+(each+1)*len(items)), '[')
	for index, item := range items {
		if index > 0 {
			out = append(out, ',')
		}
		out = appendItem(out, item)
	}
	return jsonv.Raw(append(out, ']'))
}

// BlockStateName is `minecraft:name[key=value,...]` for a block state, keys sorted, like prismarine-block's state names.
func BlockStateName(state block.State) string {
	var out strings.Builder
	out.WriteString("minecraft:")
	out.WriteString(state.Block().Name())
	properties := sortedProperties(nil, state)
	if len(properties) > 0 {
		out.WriteByte('[')
		for index, pair := range properties {
			if index > 0 {
				out.WriteByte(',')
			}
			out.WriteString(pair[0])
			out.WriteByte('=')
			out.WriteString(pair[1])
		}
		out.WriteByte(']')
	}
	return out.String()
}

func worldOf(c *client.Client) (*world.World, error) {
	w := c.World()
	if w == nil {
		return nil, missingComponent("azalea_client::local_player::WorldHolder")
	}
	return w, nil
}

// minecraftPath is a registry name's path: the name without `minecraft:`; false for another namespace.
func minecraftPath(name string) (string, bool) {
	if !strings.Contains(name, ":") {
		return name, true
	}
	return strings.CutPrefix(name, "minecraft:")
}

func blockKindByName(name string) (registry.BlockKind, bool) {
	path, ok := minecraftPath(name)
	if !ok {
		return 0, false
	}
	return registry.BlockKindByName(path)
}

func handFor(args jsonv.Value) game.InteractionHand {
	if strOr(args, "hand", "") == "off" {
		return game.InteractionHandOffHand
	}
	return game.InteractionHandMainHand
}

// faceArg is the face an op names (`up` when none), east for a name that is none.
func faceArg(args jsonv.Value) core.Direction {
	face := strOr(args, "face", "up")
	for _, direction := range core.AllDirections {
		if direction.String() == face {
			return direction
		}
	}
	return core.East
}

var walkDirections = map[string]physics.WalkDirection{
	"none": physics.WalkNone, "forward": physics.WalkForward, "backward": physics.WalkBackward, "left": physics.WalkLeft,
	"right": physics.WalkRight, "forwardLeft": physics.WalkForwardLeft, "forwardRight": physics.WalkForwardRight,
	"backwardLeft": physics.WalkBackwardLeft, "backwardRight": physics.WalkBackwardRight,
}

var sprintDirections = map[string]physics.SprintDirection{
	"forward": physics.SprintForward, "forwardLeft": physics.SprintForwardLeft, "forwardRight": physics.SprintForwardRight,
}

var playerActions = map[string]game.PlayerActionKind{
	"start":  game.PlayerActionKindStartDestroyBlock,
	"finish": game.PlayerActionKindStopDestroyBlock,
	"cancel": game.PlayerActionKindAbortDestroyBlock,
}

// ScanFor runs the world scan for a bot into out; false when there is no class table yet or the bot is not in a
// world.
func ScanFor(c *client.Client, params js.ScanParams, out *[]int32) bool {
	table, ok := GetClassTable()
	if !ok {
		return false
	}
	if _, ok := c.Entity(); !ok {
		return false
	}
	position := c.Position()
	w, err := worldOf(c)
	if err != nil {
		return false
	}
	feet := core.BlockPos{X: floorI32(position.X), Y: floorI32(position.Y + 0.2), Z: floorI32(position.Z)}
	eyes := core.Vec3{X: position.X, Y: position.Y + 1.62, Z: position.Z}
	Scan(w, table, feet, eyes, params, out)
	return true
}

func viewInventory(c *client.Client, fn func(*inventory.Inventory)) error {
	if !c.ViewInventory(fn) {
		return missingComponent("azalea_entity::inventory::Inventory")
	}
	return nil
}

// slotItems are the slots that hold an item.
func slotItems(slots []item.ItemStack) []jsonv.Value {
	items := []jsonv.Value{}
	for index, stack := range slots {
		if !stack.IsEmpty() {
			items = append(items, ItemJSON(uint64(index), stack))
		}
	}
	return items
}

// InventoryJSON is the bot's inventory: every slot of its player menu (window 0) that holds an item.
func InventoryJSON(c *client.Client) (jsonv.Value, error) {
	var out jsonv.Value
	err := viewInventory(c, func(inv *inventory.Inventory) {
		slots := inv.InventoryMenu.Slots
		heldIndex := 36 + int(inv.SelectedHotbarSlot)
		var held jsonv.Value
		if heldIndex < len(slots) {
			held = ItemJSON(uint64(heldIndex), slots[heldIndex])
		}
		out = jsonv.Obj(
			"slots", slotItems(slots),
			"size", jsonv.Uint(uint64(len(slots))),
			"heldSlot", jsonv.Uint(uint64(inv.SelectedHotbarSlot)),
			"held", held,
			"cursor", ItemJSON(cursorSlot, inv.Carried),
			"inventoryStart", jsonv.Int(9),
			"inventoryEnd", jsonv.Int(45),
			"hotbarStart", jsonv.Int(36),
		)
	})
	return out, err
}

// WindowJSON is the open container, or nil.
func WindowJSON(c *client.Client) (jsonv.Value, error) {
	var out jsonv.Value
	err := viewInventory(c, func(inv *inventory.Inventory) {
		menu := inv.ContainerMenu
		if menu == nil {
			return
		}
		var title, titleJSON jsonv.Value
		if inv.ContainerMenuTitle != nil {
			title = TextOf(inv.ContainerMenuTitle)
			titleJSON = ComponentJSON(inv.ContainerMenuTitle)
		}
		discriminant := 0
		if !menu.IsPlayer {
			discriminant = int(menu.Kind) + 1
		}
		out = jsonv.Obj(
			"id", jsonv.Int(int64(inv.ID)),
			"type", "Discriminant("+strconv.Itoa(discriminant)+")",
			"title", title,
			"titleJson", titleJSON,
			"slots", slotItems(menu.Slots),
			"size", jsonv.Uint(uint64(len(menu.Slots))),
			"inventoryStart", jsonv.Uint(uint64(menu.PlayerSlotsRange().Start)),
			"cursor", ItemJSON(cursorSlot, inv.Carried),
		)
	})
	return out, err
}

// slotModes are the click modes that need a slot, by what they are called.
var slotModes = map[int64]string{1: "shift-click", 2: "swap", 3: "clone", 6: "double click"}

func clickOperation(slot, button, mode int64) (inventory.ClickOperation, error) {
	if name, needs := slotModes[mode]; needs && !(slot >= 0 && slot <= math.MaxUint16) {
		return nil, errors.New(name + " needs a slot")
	}
	switch mode {
	case 0:
		var slotOption *uint16
		if slot >= 0 {
			value := uint16(slot)
			slotOption = &value
		}
		if button == 1 {
			return inventory.PickupClick{Kind: inventory.PickupRight, Slot: slotOption}, nil
		}
		return inventory.PickupClick{Kind: inventory.PickupLeft, Slot: slotOption}, nil
	case 1:
		return inventory.QuickMoveClick{Right: button == 1, Slot: uint16(slot)}, nil
	case 2:
		return inventory.SwapClick{SourceSlot: uint16(slot), TargetSlot: uint8(min(max(button, 0), 40))}, nil
	case 3:
		return inventory.CloneClick{Slot: uint16(slot)}, nil
	case 4:
		if slot < 0 {
			return inventory.PickupClick{Kind: inventory.PickupLeft}, nil
		}
		return inventory.ThrowClick{All: button == 1, Slot: uint16(slot)}, nil
	case 6:
		return inventory.PickupAllClick{Slot: uint16(slot)}, nil
	}
	return nil, fmt.Errorf("click mode %d is not supported", mode)
}

func currentWindowID(c *client.Client) int32 {
	var id int32
	c.ViewInventory(func(inv *inventory.Inventory) { id = inv.ID })
	return id
}

func sendPlayerAction(c *client.Client, action game.PlayerActionKind, pos core.BlockPos, direction core.Direction, seq uint32) {
	c.WritePacket(&game.ServerboundPlayerAction{Action: action, Pos: pos, Direction: direction, Seq: seq})
}

func nextSequence(c *client.Client) uint32 {
	seq, _ := c.PredictionSeq()
	return seq
}

// findItemSlot is the menu slot of an item by name in the player inventory: the hotbar first so equipping does not
// move items around, never the crafting result or grid (0-4), which a swap cannot take from.
func findItemSlot(c *client.Client, name string) (int, bool, error) {
	found := -1
	err := viewInventory(c, func(inv *inventory.Inventory) {
		slots := inv.InventoryMenu.Slots
		wanted := ShortName(name)
		for _, span := range [][2]int{{36, 45}, {9, 36}, {45, len(slots)}, {5, 9}} {
			for index := span[0]; index < min(span[1], len(slots)); index++ {
				if !slots[index].IsEmpty() && ShortName(slots[index].Kind.Name()) == wanted {
					found = index
					return
				}
			}
		}
	})
	return found, found >= 0, err
}

// LookAt turns the bot to look at a point from its eyes, at once.
func LookAt(c *client.Client, target core.Vec3) {
	if _, ok := c.Entity(); !ok {
		return
	}
	direction := client.DirectionLookingAt(c.EyePosition(), target)
	c.SetDirection(direction.YRot, direction.XRot)
}

func done(value jsonv.Value) (js.OpResult, error) { return js.Done{Value: value}, nil }

func blockStateAt(c *client.Client, pos core.BlockPos) (block.State, bool, error) {
	w, err := worldOf(c)
	if err != nil {
		return 0, false, err
	}
	state, ok := w.GetBlockState(pos)
	return state, ok, nil
}

func entityFor(c *client.Client, id int64) (world.Entity, bool) {
	return c.EntityByMinecraftID(core.MinecraftEntityID(int32(id)))
}

func entityRangeArg(args jsonv.Value) float64 {
	return math.Min(f64Or(args, "maxDistance", entityRange), entityRange)
}

// Call runs one op. Unknown ops are errors, and so is an argument the op needs that is missing.
func Call(ctl *BotCtl, op string, args jsonv.Value) (result js.OpResult, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			missing, ok := recovered.(argError)
			if !ok {
				panic(recovered)
			}
			result, err = nil, missing.error
		}
	}()
	return runOp(ctl, op, args)
}

func runOp(ctl *BotCtl, op string, args jsonv.Value) (js.OpResult, error) {
	c := ctl.Client
	switch op {
	case "state":
		return done(BotStateJSON(c))
	case "worldEntities":
		return done(ctl.shown.worldEntities(c, ctl.tick(), args))
	case "entity":
		id, ok := asI64(jsonv.Get(args, "id"))
		if !ok {
			return nil, errors.New("entity needs an id")
		}
		return done(EntityJSON(c, int32(id), entityRange))
	case "entities":
		return done(EntitiesJSON(c, entityRangeArg(args)))
	case "inventory":
		value, err := InventoryJSON(c)
		if err != nil {
			return nil, err
		}
		return done(value)
	case "container":
		value, err := WindowJSON(c)
		if err != nil {
			return nil, err
		}
		return done(value)
	case "players":
		return done(playersJSON(c))
	case "blockAt":
		pos := blockPosArg(args)
		w, err := worldOf(c)
		if err != nil {
			return nil, err
		}
		if state, ok := w.GetBlockState(pos); ok {
			return done(BlockJSON(pos, state))
		}
		return done(nil)
	case "blocksAt":
		list, ok := jsonv.AsArray(jsonv.Get(args, "positions"))
		if !ok {
			return nil, errors.New("positions")
		}
		w, err := worldOf(c)
		if err != nil {
			return nil, err
		}
		return done(listJSON(list, 280, func(out []byte, entry jsonv.Value) []byte {
			pos := blockPosArg(entry)
			state, ok := w.GetBlockState(pos)
			if !ok {
				return append(out, "null"...)
			}
			return append(appendBlock(out, pos, state), '}')
		}))
	case "stateIds":
		return stateIDs(c, args)
	case "stateInfo":
		id := argI64(args, "id")
		state := block.State(uint32(id))
		if !state.Valid() {
			return nil, fmt.Errorf("no block state %d", id)
		}
		return done(BlockJSON(core.BlockPos{}, state))
	case "findBlocks":
		return findBlocks(c, args)
	case "raycast":
		from, to := vec3Arg(args, "x", "y", "z"), vec3Arg(args, "tx", "ty", "tz")
		pick := physics.FluidPickNone
		if boolOr(args, "fluids", false) {
			pick = physics.FluidPickAny
		}
		w, err := worldOf(c)
		if err != nil {
			return nil, err
		}
		hit := physics.Clip(w, physics.ClipContext{From: from, To: to, BlockShape: physics.ShapeOutline, FluidPick: pick})
		if hit.Miss {
			return done(nil)
		}
		state, _ := w.GetBlockState(hit.BlockPos)
		out := appendBlock(nil, hit.BlockPos, state)
		out = jsonv.AppendString(append(out, `,"face":`...), hit.Direction.String())
		out = appendVec3(append(out, `,"intersect":`...), hit.Location)
		return done(jsonv.Raw(append(out, '}')))
	case "lineOfSight":
		return lineOfSight(c, args)
	case "world":
		w, err := worldOf(c)
		if err != nil {
			return nil, err
		}
		return done(jsonv.Obj("minY", jsonv.Int(int64(w.MinY())), "height", jsonv.Uint(uint64(w.Height()))))
	case "loadedColumns":
		out := []jsonv.Value{}
		c.ViewPartialWorld(func(partial *world.PartialWorld) {
			center := partial.Chunks.ViewCenter()
			viewRange := int32(partial.Chunks.ViewRange())
			for dx := -viewRange; dx <= viewRange; dx++ {
				for dz := -viewRange; dz <= viewRange; dz++ {
					pos := core.ChunkPos{X: center.X + dx, Z: center.Z + dz}
					if partial.Chunks.Has(pos) {
						out = append(out, jsonv.Obj("x", jsonv.Int(int64(pos.X)), "z", jsonv.Int(int64(pos.Z))))
					}
				}
			}
		})
		return done(out)
	case "column":
		return columnJSON(c, args)
	case "chat":
		message := argStr(args, "text")
		if command, ok := strings.CutPrefix(message, "/"); ok {
			ctl.Stats.Commands.Add(1)
			c.WriteCommandPacket(command)
		} else {
			ctl.Stats.Chats.Add(1)
			c.WriteChatPacket(message)
		}
		return done(nil)
	case "walk":
		name := argStr(args, "direction")
		direction, ok := walkDirections[name]
		if !ok {
			return nil, fmt.Errorf("unknown walk direction `%s`", name)
		}
		c.Walk(direction)
		return done(nil)
	case "sprint":
		name := argStr(args, "direction")
		direction, ok := sprintDirections[name]
		if !ok {
			return nil, fmt.Errorf("unknown sprint direction `%s`", name)
		}
		c.Sprint(direction)
		return done(nil)
	case "jump":
		c.Jump()
		return done(nil)
	case "setJumping":
		c.SetJumping(boolOr(args, "jumping", false))
		return done(nil)
	case "setCrouching":
		c.SetCrouching(boolOr(args, "crouching", false))
		return done(nil)
	case "sendCommand":
		ctl.Stats.Commands.Add(1)
		c.WriteCommandPacket(strings.TrimLeft(argStr(args, "command"), "/"))
		return done(nil)
	case "setDirection":
		yaw, pitch := argF64(args, "yRot"), argF64(args, "xRot")
		c.SetDirection(float32(yaw), min(max(float32(pitch), -90), 90))
		return done(nil)
	case "lookAt":
		LookAt(c, vec3Arg(args, "x", "y", "z"))
		return done(nil)
	case "swingArm":
		c.SwingArm()
		return done(nil)
	case "attack":
		target, ok := entityFor(c, argI64(args, "id"))
		if !ok {
			return done(false)
		}
		c.Attack(target)
		ctl.Stats.Attacks.Add(1)
		return done(true)
	case "entityInteract":
		target, ok := entityFor(c, argI64(args, "id"))
		if !ok {
			return done(false)
		}
		c.EntityInteract(target)
		return done(true)
	case "startUseItem":
		c.StartUseItem()
		return done(nil)
	case "useItem", "rawUseItem":
		// The held item's own use (eat, drink, draw), whatever is in front: start_use_item right-clicks the block or
		// entity under the crosshair instead, so a bot facing a block within reach could never eat.
		look := c.Direction()
		seq := nextSequence(c)
		c.WritePacket(&game.ServerboundUseItem{Hand: handFor(args), Seq: seq, YRot: look.YRot, XRot: look.XRot})
		return done(jsonv.Obj("seq", jsonv.Uint(uint64(seq))))
	case "playerAction":
		name := argStr(args, "action")
		action, ok := playerActions[name]
		if !ok {
			return nil, fmt.Errorf("no player action `%s` (start, finish or cancel)", name)
		}
		pos := blockPosArg(args)
		seq := nextSequence(c)
		sendPlayerAction(c, action, pos, faceArg(args), seq)
		if action == game.PlayerActionKindStartDestroyBlock {
			ctl.Stats.BreakAttempts.Add(1)
		}
		return done(jsonv.Obj("seq", jsonv.Uint(uint64(seq))))
	case "rawAttack":
		c.WritePacket(&game.ServerboundAttack{EntityID: core.MinecraftEntityID(int32(argI64(args, "id")))})
		ctl.Stats.Attacks.Add(1)
		return done(nil)
	case "rawInteract":
		id := argI64(args, "id")
		// Where the click lands: the entity's position when this client knows it, as azalea's entity_interact does
		// when the entity is not under the crosshair.
		var location core.Vec3
		if target, ok := entityFor(c, id); ok {
			c.ViewEntity(target, func(e *entity.Entity) { location = e.Position })
		}
		c.WritePacket(&game.ServerboundInteract{
			EntityID:             core.MinecraftEntityID(int32(id)),
			Hand:                 handFor(args),
			Location:             core.LpVec3FromVec3(location),
			UsingSecondaryAction: boolOr(args, "sneaking", false),
		})
		return done(nil)
	case "releaseUseItem":
		sendPlayerAction(c, game.PlayerActionKindReleaseUseItem, core.BlockPos{}, core.Down, 0)
		return done(nil)
	case "blockInteract":
		return blockInteract(ctl, args)
	case "mine":
		return mine(ctl, args)
	case "stopMining":
		c.LeftClickMine(false)
		if c.IsMining() {
			// A dig started with start_mining carries on until it is aborted: stopping it sends AbortDestroyBlock
			// and clears the client's mining state.
			c.StopMining()
		} else {
			pos, _ := blockPosOf(args)
			sendPlayerAction(c, game.PlayerActionKindAbortDestroyBlock, pos, core.Down, 0)
		}
		return done(nil)
	case "setSelectedHotbarSlot":
		c.SetSelectedHotbarSlot(uint8(min(max(argI64(args, "slot"), 0), 8)))
		return done(nil)
	case "equip":
		return equip(c, args)
	case "toss":
		slot := argI64(args, "slot")
		window := currentWindowID(c)
		count, ok := asI64(jsonv.Get(args, "count"))
		if !ok {
			c.ContainerClick(window, inventory.ThrowClick{All: true, Slot: uint16(slot)})
		} else {
			for range max(count, 1) {
				c.ContainerClick(window, inventory.ThrowClick{Slot: uint16(slot)})
			}
		}
		return done(nil)
	case "containerClick":
		slot := argI64(args, "slot")
		button, _ := asI64(jsonv.Get(args, "button"))
		mode, _ := asI64(jsonv.Get(args, "mode"))
		var window int32
		if id, ok := asI64(jsonv.Get(args, "window")); ok {
			window = int32(id)
		} else {
			window = currentWindowID(c)
		}
		operation, err := clickOperation(slot, button, mode)
		if err != nil {
			return nil, err
		}
		c.ContainerClick(window, operation)
		return done(nil)
	case "closeContainer":
		id := currentWindowID(c)
		c.CloseContainer(id)
		return done(jsonv.Obj("id", jsonv.Int(int64(id))))
	case "swapHands":
		sendPlayerAction(c, game.PlayerActionKindSwapItemWithOffhand, core.BlockPos{}, core.Down, 0)
		return done(nil)
	case "containerButton":
		id := currentWindowID(c)
		if given, ok := asI64(jsonv.Get(args, "container")); ok {
			id = int32(given)
		}
		c.WritePacket(&game.ServerboundContainerButtonClick{ContainerID: id, ButtonID: uint32(argI64(args, "button"))})
		return done(jsonv.Obj("id", jsonv.Int(int64(id))))
	case "selectTrade":
		c.WritePacket(&game.ServerboundSelectTrade{Item: uint32(argI64(args, "index"))})
		return done(nil)
	case "renameItem":
		c.WritePacket(&game.ServerboundRenameItem{Name: strOr(args, "name", "")})
		return done(nil)
	case "signUpdate":
		var lines [4]string
		list, _ := jsonv.AsArray(jsonv.Get(args, "lines"))
		for index, line := range list[:min(len(list), 4)] {
			lines[index], _ = jsonv.AsString(line)
		}
		pos := blockPosArg(args)
		c.WritePacket(&game.ServerboundSignUpdate{Pos: pos, IsFrontText: boolOr(args, "front", true), Lines: lines})
		return done(nil)
	case "editBook":
		list, _ := jsonv.AsArray(jsonv.Get(args, "pages"))
		pages := make([]string, 0, len(list))
		for _, page := range list {
			text, _ := jsonv.AsString(page)
			pages = append(pages, text)
		}
		slot := argI64(args, "slot")
		var title *string
		if text, ok := jsonv.AsString(jsonv.Get(args, "title")); ok {
			title = &text
		}
		c.WritePacket(&game.ServerboundEditBook{Slot: uint32(slot), Pages: pages, Title: title})
		return done(nil)
	case "biomesAt":
		return biomesAt(c, args)
	case "dropHeld":
		action := game.PlayerActionKindDropItem
		if boolOr(args, "all", false) {
			action = game.PlayerActionKindDropAllItems
		}
		sendPlayerAction(c, action, core.BlockPos{}, core.Down, 0)
		return done(nil)
	case "respawn":
		c.WritePacket(&game.ServerboundClientCommand{Action: game.ClientCommandActionPerformRespawn})
		return done(nil)
	case "requestStats":
		c.WritePacket(&game.ServerboundClientCommand{Action: game.ClientCommandActionRequestStats})
		return done(nil)
	case "sleepingPos":
		var pos *core.BlockPos
		c.ViewSelf(func(e *entity.Entity) {
			if living, ok := entity.LivingOf(e.Metadata); ok && living.SleepingPos != nil {
				copied := *living.SleepingPos
				pos = &copied
			}
		})
		if pos == nil {
			return done(nil)
		}
		return done(blockPosJSON(*pos))
	case "leaveBed":
		id, ok := c.MinecraftID()
		if !ok {
			return nil, missingComponent("azalea_core::entity_id::MinecraftEntityId")
		}
		c.WritePacket(&game.ServerboundPlayerCommand{EntityID: id, Action: game.PlayerCommandActionStopSleeping})
		return done(nil)
	case "disconnect":
		ctl.Disconnect()
		return done(nil)
	case "tabComplete":
		command := argStr(args, "text")
		id := ctl.tabCompleteID.Add(1) - 1
		c.WritePacket(&game.ServerboundCommandSuggestion{RequestID: id, Command: command})
		return done(jsonv.Obj("id", jsonv.Uint(uint64(id))))
	case "setCreativeSlot":
		slot, name := argI64(args, "slot"), argStr(args, "item")
		count := int64(1)
		if given, ok := asI64(jsonv.Get(args, "count")); ok {
			count = given
		}
		kind, ok := registry.ItemKind(0), false
		if path, isMinecraft := minecraftPath(name); isMinecraft {
			kind, ok = registry.ItemKindByName(path)
		}
		if !ok {
			return nil, fmt.Errorf("unknown item `%s`", name)
		}
		c.WritePacket(&game.ServerboundSetCreativeModeSlot{SlotNum: uint16(slot), ItemStack: item.NewItemStack(kind, int32(count))})
		return done(nil)
	case "goto", "startGoto":
		return startGoto(ctl, op, args)
	case "stopPathfinding":
		c.Pathfinder().Stop(boolOr(args, "force", false))
		return done(nil)
	case "pathState":
		pf := c.Pathfinder()
		_, hasGoal := pf.Goal()
		path := jsonv.Raw("[]")
		partial := false
		pf.ViewExecuting(func(executing *pathfinder.ExecutingPath) {
			partial = executing.IsPathPartial
			path = listJSON(executing.Path[:min(len(executing.Path), 64)], 24, func(out []byte, edge pathfinder.PathEdge) []byte {
				for axis, value := range [3]float64{float64(edge.Target.X) + 0.5, float64(edge.Target.Y), float64(edge.Target.Z) + 0.5} {
					out = jsonv.AppendFloat(append(out, "[,,"[axis]), value)
				}
				return append(out, ']')
			})
		})
		return done(jsonv.Obj("calculating", pf.IsCalculatingPath(), "hasGoal", hasGoal, "partial", partial, "path", path))
	case "customClickAction":
		id := argStr(args, "id")
		payload := jsonv.Get(args, "payload")
		c.WritePacket(&game.ServerboundCustomClickAction{ActionID: core.NewIdentifier(id), Payload: ClickPayloadNBT(payload)})
		return done(nil)
	case "ticks":
		return done(jsonv.Uint(c.TicksConnected()))
	case "screenshot":
		return screenshotOp(c, args)
	}
	return nil, fmt.Errorf("unknown op `%s`", op)
}

func (ctl *BotCtl) tick() uint64 {
	if ctl.ticks == nil {
		return 0
	}
	return ctl.ticks()
}

// playersJSON is the tab list. azalea's tab list is a HashMap, so Rust's order varies; here it is by username, then
// UUID.
func playersJSON(c *client.Client) jsonv.Value {
	infos := slices.Collect(maps.Values(c.TabList()))
	slices.SortFunc(infos, func(a, b client.PlayerInfo) int {
		return cmp.Or(strings.Compare(a.Profile.Name, b.Profile.Name), strings.Compare(a.UUID.String(), b.UUID.String()))
	})
	players := make([]jsonv.Value, 0, len(infos))
	for _, info := range infos {
		players = append(players, jsonv.Obj(
			"uuid", info.UUID.String(),
			"username", info.Profile.Name,
			"gamemode", info.GameMode.Name(),
			"ping", jsonv.Int(int64(info.Latency)),
			"displayName", optionalText(info.DisplayName),
		))
	}
	return players
}

func stateIDs(c *client.Client, args jsonv.Value) (js.OpResult, error) {
	x0, y0, z0 := int32(argI64(args, "x0")), int32(argI64(args, "y0")), int32(argI64(args, "z0"))
	x1, y1, z1 := int32(argI64(args, "x1")), int32(argI64(args, "y1")), int32(argI64(args, "z1"))
	volume := int64(x1-x0+1) * int64(y1-y0+1) * int64(z1-z0+1)
	if volume < 0 || volume > 262_144 {
		return nil, fmt.Errorf("stateIds box is too large (%d blocks)", volume)
	}
	w, err := worldOf(c)
	if err != nil {
		return nil, err
	}
	out := make([]jsonv.Value, 0, volume)
	for y := y0; y <= y1; y++ {
		for z := z0; z <= z1; z++ {
			for x := x0; x <= x1; x++ {
				if state, ok := w.GetBlockState(core.BlockPos{X: x, Y: y, Z: z}); ok {
					out = append(out, jsonv.Int(int64(state)))
				} else {
					out = append(out, jsonv.Int(-1))
				}
			}
		}
	}
	return done(out)
}

// inSight is whether nothing solid lies between the point and each of the entities, at four fifths of its height: a 1 or
// a 0 for each id, 0 too for one that the bot does not have.
func inSight(c *client.Client, from core.Vec3, ids []jsonv.Value) (js.OpResult, error) {
	w, err := worldOf(c)
	if err != nil {
		return nil, err
	}
	store, seen := c.Store(), make([]byte, len(ids))
	for index, value := range ids {
		seen[index] = '0'
		id, ok := asI64(value)
		if !ok {
			return nil, errors.New("ids")
		}
		handle, ok := c.EntityByMinecraftID(core.MinecraftEntityID(id))
		if !ok {
			continue
		}
		var to core.Vec3
		if !store.View(handle, func(e *entity.Entity) { to = e.Position.Up(float64(e.Dimensions.Height) * 0.8) }) {
			continue
		}
		if isClear(w, from, to) {
			seen[index] = '1'
		}
	}
	return done(string(seen))
}

// isClear is whether nothing solid lies on the line, but for the last tenth of a block.
func isClear(w *world.World, from, to core.Vec3) bool {
	distance := to.DistanceTo(from)
	if distance < 0.01 {
		return true
	}
	hit := physics.Clip(w, physics.ClipContext{From: from, To: to, BlockShape: physics.ShapeOutline, FluidPick: physics.FluidPickNone})
	return hit.Miss || hit.Location.DistanceTo(from) >= distance-0.1
}

// lineOfSight is whether nothing solid lies on each line: those of `pairs`, six numbers each from one point to another,
// or those from x, y, z to each of `targets`.
func lineOfSight(c *client.Client, args jsonv.Value) (js.OpResult, error) {
	if ids, ok := jsonv.AsArray(jsonv.Get(args, "ids")); ok {
		return inSight(c, vec3Arg(args, "x", "y", "z"), ids)
	}
	var ends func(line jsonv.Value) (from, to core.Vec3)
	lines, ok := jsonv.AsArray(jsonv.Get(args, "pairs"))
	if ok {
		ends = func(pair jsonv.Value) (core.Vec3, core.Vec3) {
			var at [6]float64
			for index := range at {
				value, ok := jsonv.AsF64(jsonv.At(pair, index))
				if !ok {
					missingArg("number", "pairs")
				}
				at[index] = value
			}
			return core.Vec3{X: at[0], Y: at[1], Z: at[2]}, core.Vec3{X: at[3], Y: at[4], Z: at[5]}
		}
	} else {
		from := vec3Arg(args, "x", "y", "z")
		if lines, ok = jsonv.AsArray(jsonv.Get(args, "targets")); !ok {
			return nil, errors.New("targets")
		}
		ends = func(target jsonv.Value) (core.Vec3, core.Vec3) { return from, vec3Arg(target, "x", "y", "z") }
	}
	w, err := worldOf(c)
	if err != nil {
		return nil, err
	}
	return done(listJSON(lines, len("false"), func(out []byte, line jsonv.Value) []byte {
		from, to := ends(line)
		return strconv.AppendBool(out, isClear(w, from, to))
	}))
}

func findBlocks(c *client.Client, args jsonv.Value) (js.OpResult, error) {
	list, ok := jsonv.AsArray(jsonv.Get(args, "names"))
	if !ok {
		return nil, errors.New("names")
	}
	maxDistance, count := f64Or(args, "maxDistance", 16), u64Or(args, "count", 1)
	var origin core.Vec3
	if point, isObject := jsonv.AsObject(jsonv.Get(args, "point")); isObject {
		origin = vec3Arg(point, "x", "y", "z")
	} else {
		// A bot that is not in a world just now (dead, respawning, between connections) finds nothing.
		if _, ok := c.Entity(); !ok {
			return done([]jsonv.Value{})
		}
		origin = c.Position()
	}
	var kinds []registry.BlockKind
	for _, entry := range list {
		name, ok := jsonv.AsString(entry)
		if !ok {
			continue
		}
		if kind, ok := blockKindByName(name); ok {
			kinds = append(kinds, kind)
		}
	}
	states := world.BlockKindStates(kinds...)
	w, err := worldOf(c)
	if err != nil {
		return nil, err
	}
	found := findBlocksWithin(w, origin, maxDistance, states, count)
	return done(listJSON(found, 32, func(out []byte, entry foundBlock) []byte { return appendBlockPos(out, entry.pos) }))
}

type foundBlock struct {
	distance float64
	pos      core.BlockPos
}

// findBlocksWithin is the nearest count blocks among states within maxDistance of origin, nearest first and, at equal
// distances, in scan order (chunk by chunk, section by section, index by index), as a stable sort of every match would
// give. Unlike azalea's find_blocks it only looks at the chunk sections the sphere touches, so a search for a block
// that isn't there costs those sections, not every loaded chunk.
func findBlocksWithin(w *world.World, origin core.Vec3, maxDistance float64, states world.BlockStates, count uint64) []foundBlock {
	if states.IsEmpty() || count == 0 {
		return nil
	}
	found := nearestBlocks{limit: count}
	minY := w.MinY()
	radius := math.Max(maxDistance, 0)
	chunkMinX := floorI32((origin.X - radius) / 16)
	chunkMaxX := floorI32((origin.X + radius) / 16)
	chunkMinZ := floorI32((origin.Z - radius) / 16)
	chunkMaxZ := floorI32((origin.Z + radius) / 16)
	lowY := floorI32(origin.Y - radius)
	highY := saturatingI32(math.Ceil(origin.Y + radius))
	var ids [4096]uint32
	var matches [256]bool
	for chunkX := chunkMinX; chunkX <= chunkMaxX; chunkX++ {
		for chunkZ := chunkMinZ; chunkZ <= chunkMaxZ; chunkZ++ {
			shared := w.Chunks.Get(core.ChunkPos{X: chunkX, Z: chunkZ})
			if shared == nil {
				continue
			}
			shared.Read(func(chunk *world.Chunk) {
				for sectionIndex := range chunk.Sections {
					container := &chunk.Sections[sectionIndex].States
					sectionLow := minY + int32(sectionIndex)*16
					if sectionLow+15 < lowY || sectionLow > highY {
						continue
					}
					// a section entirely farther than the sphere, or than the farthest block kept, has nothing to add;
					// the margin covers rounding, since the blocks' centres lie inside the section
					near := sectionDistance(origin, chunkX*16, sectionLow, chunkZ*16)
					if near > radius+1 || near > found.worst()+1 {
						continue
					}
					if !container.MaybeHas(states.Contains) || container.Storage().Size() != len(ids) {
						continue
					}
					global := container.Kind() == world.Global
					if !global {
						values := container.Palette()
						for id := range matches {
							state := block.State(0)
							if id < len(values) {
								state = values[id]
							}
							matches[id] = states.Contains(state)
						}
					}
					unpackIDs(container.Storage(), &ids)
					for index, id := range ids {
						var match bool
						switch {
						case global:
							match = states.Contains(block.State(id))
						case id < uint32(len(matches)):
							match = matches[id]
						default:
							match = states.Contains(0)
						}
						if !match {
							continue
						}
						x, y, z := container.PosFromIndex(index)
						pos := core.BlockPos{X: chunkX*16 + int32(x), Y: sectionLow + int32(y), Z: chunkZ*16 + int32(z)}
						distance := pos.Center().DistanceTo(origin)
						if distance <= radius {
							found.offer(foundBlock{distance, pos})
						}
					}
				}
			})
		}
	}
	return found.sorted()
}

func sectionDistance(origin core.Vec3, x, y, z int32) float64 {
	gap := func(value float64, low int32) float64 {
		return math.Max(math.Max(float64(low)-value, value-float64(low+16)), 0)
	}
	dx, dy, dz := gap(origin.X, x), gap(origin.Y, y), gap(origin.Z, z)
	return math.Sqrt(dx*dx + dy*dy + dz*dz)
}

// unpackIDs reads a 4096-entry storage word by word, as Get would read each index.
func unpackIDs(storage *world.BitStorage, out *[4096]uint32) {
	data, bits := storage.Data(), storage.Bits()
	if len(data) == 0 || bits == 0 {
		*out = [4096]uint32{}
		return
	}
	perWord := 64 / bits
	mask := uint64(1)<<bits - 1
	index := 0
	for _, word := range data {
		for range perWord {
			if index == len(out) {
				return
			}
			out[index] = uint32(word & mask)
			word >>= bits
			index++
		}
	}
	clear(out[index:])
}

// nearestBlocks keeps the nearest limit blocks offered, ties in the order offered; past keptNearest it keeps every
// block and sorts them at the end, as before.
type nearestBlocks struct {
	limit uint64
	all   []foundBlock
}

const keptNearest = 256

func (n *nearestBlocks) worst() float64 {
	if n.limit > keptNearest || uint64(len(n.all)) < n.limit {
		return math.Inf(1)
	}
	return n.all[len(n.all)-1].distance
}

func (n *nearestBlocks) offer(b foundBlock) {
	if n.limit > keptNearest {
		n.all = append(n.all, b)
		return
	}
	full := uint64(len(n.all)) == n.limit
	if full && b.distance >= n.all[len(n.all)-1].distance {
		return
	}
	at, _ := slices.BinarySearchFunc(n.all, b.distance, func(kept foundBlock, distance float64) int {
		if kept.distance <= distance {
			return -1
		}
		return 1
	})
	if !full {
		n.all = append(n.all, foundBlock{})
	}
	copy(n.all[at+1:], n.all[at:len(n.all)-1])
	n.all[at] = b
}

func (n *nearestBlocks) sorted() []foundBlock {
	if n.limit > keptNearest {
		slices.SortStableFunc(n.all, func(a, b foundBlock) int { return cmp.Compare(a.distance, b.distance) })
		if uint64(len(n.all)) > n.limit {
			n.all = n.all[:n.limit]
		}
	}
	return n.all
}

func columnJSON(c *client.Client, args jsonv.Value) (js.OpResult, error) {
	cx, cz := int32(argI64(args, "x")), int32(argI64(args, "z"))
	w, err := worldOf(c)
	if err != nil {
		return nil, err
	}
	minY := w.MinY()
	height := int32(w.Height())
	sections := []jsonv.Value{}
	for sectionY := minY; sectionY < minY+height; sectionY += 16 {
		palette := []jsonv.Value{}
		lookup := map[block.State]uint16{}
		indices := make([]jsonv.Value, 0, 4096)
		anySolid := false
		for y := range int32(16) {
			for z := range int32(16) {
				for x := range int32(16) {
					state, _ := w.GetBlockState(core.BlockPos{X: cx*16 + x, Y: sectionY + y, Z: cz*16 + z})
					if !state.IsAir() {
						anySolid = true
					}
					index, ok := lookup[state]
					if !ok {
						palette = append(palette, BlockStateName(state))
						index = uint16(len(palette) - 1)
						lookup[state] = index
					}
					indices = append(indices, jsonv.Uint(uint64(index)))
				}
			}
		}
		if anySolid {
			sections = append(sections, jsonv.Obj("y", jsonv.Int(int64(sectionY)), "palette", palette, "indices", indices))
		}
	}
	return done(jsonv.Obj("x", jsonv.Int(int64(cx)), "z", jsonv.Int(int64(cz)), "sections", sections))
}

func blockInteract(ctl *BotCtl, args jsonv.Value) (js.OpResult, error) {
	c := ctl.Client
	pos := blockPosArg(args)
	direction := faceArg(args)
	normal := direction.Normal()
	var offset core.Vec3
	if cursor := jsonv.Get(args, "cursor"); cursor != nil {
		offset = vec3Arg(cursor, "x", "y", "z")
	} else {
		offset = core.Vec3{X: 0.5 + float64(normal.X)*0.5, Y: 0.5 + float64(normal.Y)*0.5, Z: 0.5 + float64(normal.Z)*0.5}
	}
	location := core.Vec3{X: float64(pos.X) + offset.X, Y: float64(pos.Y) + offset.Y, Z: float64(pos.Z) + offset.Z}
	seq := nextSequence(c)
	c.WritePacket(&game.ServerboundUseItemOn{
		Hand:     handFor(args),
		BlockHit: game.BlockHit{BlockPos: pos, Direction: direction, Location: location},
		Seq:      seq,
	})
	c.SwingArm()
	if boolOr(args, "place", false) {
		ctl.Stats.Places.Add(1)
		ctl.Stats.PlaceAttempts.Add(1)
	}
	return done(jsonv.Obj("seq", jsonv.Uint(uint64(seq))))
}

func mine(ctl *BotCtl, args jsonv.Value) (js.OpResult, error) {
	c := ctl.Client
	pos := blockPosArg(args)
	original, loaded, err := blockStateAt(c, pos)
	if err != nil {
		return nil, err
	}
	if !loaded {
		return nil, fmt.Errorf("the block at %s is not loaded", pos)
	}
	if original.IsAir() {
		return nil, fmt.Errorf("there is nothing to dig at %s", pos)
	}
	if !boolOr(args, "noLook", false) {
		LookAt(c, pos.Center())
	}
	c.StartMining(pos)
	ctl.Stats.BreakAttempts.Add(1)
	stats := ctl.Stats
	startedTick := c.TicksConnected()
	seenMining := false
	idle := false
	var idleSince uint64
	debug := os.Getenv("AZALEAJS_DEBUG_DIG") != ""
	return js.Pending{Poll: func() (bool, jsonv.Value, error) {
		// Count game ticks, not calls: a busy runtime may run this several times for one tick, or once for many.
		now := c.TicksConnected()
		ticks := saturatingSub(now, startedTick)
		current, ok, _ := blockStateAt(c, pos)
		if ok && current != original {
			stats.Digs.Add(1)
			return true, jsonv.Obj("broken", true, "stateId", jsonv.Uint(uint64(current))), nil
		}
		mining := c.IsMining()
		if debug {
			shown := "None"
			if ok {
				shown = "Some(" + strconv.FormatUint(uint64(current), 10) + ")"
			}
			fmt.Fprintf(os.Stderr, "dig tick %d mining=%t state=%s\n", ticks, mining, shown)
		}
		if mining {
			seenMining = true
			idle = false
		} else {
			if !idle {
				idle = true
				idleSince = now
			}
			// Mining starts a tick after the request; once it stops, the server takes a moment to confirm.
			limit := uint64(40)
			if seenMining {
				limit = 20
			}
			if saturatingSub(now, idleSince) > limit && ticks > limit {
				return true, nil, errors.New("mining stopped before the block broke")
			}
		}
		return false, nil, nil
	}}, nil
}

func saturatingSub(a, b uint64) uint64 {
	if a < b {
		return 0
	}
	return a - b
}

func equip(c *client.Client, args jsonv.Value) (js.OpResult, error) {
	name, destination := argStr(args, "name"), strOr(args, "destination", "hand")
	slot, found, err := findItemSlot(c, name)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("no %s in the inventory", name)
	}
	held, _ := c.SelectedHotbarSlot()
	switch {
	case destination == "off-hand":
		c.ContainerClick(0, inventory.SwapClick{SourceSlot: uint16(slot), TargetSlot: 40})
	case slot >= 36 && slot < 45:
		c.SetSelectedHotbarSlot(uint8(slot - 36))
	default:
		c.ContainerClick(0, inventory.SwapClick{SourceSlot: uint16(slot), TargetSlot: held})
	}
	return done(jsonv.Obj("slot", jsonv.Uint(uint64(slot))))
}

func biomesAt(c *client.Client, args jsonv.Value) (js.OpResult, error) {
	list, ok := jsonv.AsArray(jsonv.Get(args, "positions"))
	if !ok {
		return nil, errors.New("positions")
	}
	w, err := worldOf(c)
	if err != nil {
		return nil, err
	}
	type found struct {
		biome data.Biome
		ok    bool
	}
	biomes := make([]found, 0, len(list))
	for _, entry := range list {
		var biome found
		if pos, ok := blockPosOf(entry); ok {
			biome.biome, biome.ok = w.GetBiome(pos)
		}
		biomes = append(biomes, biome)
	}
	names := make([]jsonv.Value, 0, len(biomes))
	c.WithRegistryHolder(func(registries *data.RegistryHolder) {
		for _, entry := range biomes {
			var name jsonv.Value
			if entry.ok && registries != nil {
				if key, ok := registries.ProtocolIDToIdentifier(core.MinecraftID("worldgen/biome"), uint32(entry.biome)); ok {
					name = ShortName(key.String())
				}
			}
			names = append(names, name)
		}
	})
	return done(names)
}

func startGoto(ctl *BotCtl, op string, args jsonv.Value) (js.OpResult, error) {
	c := ctl.Client
	value := jsonv.Get(args, "goal")
	if value == nil {
		return nil, errors.New("goal")
	}
	goal, err := ParseGoal(value)
	if err != nil {
		return nil, err
	}
	// `retryOnNoPath: false`: a search that finds no way at all ends the walk (not reached) instead of being searched
	// again every tick until the stall.
	opts := pathfinder.NewOpts()
	opts.AllowMining = boolOr(args, "allowMining", false)
	opts.RetryOnNoPath = boolOr(args, "retryOnNoPath", true)
	pf := c.Pathfinder()
	pf.GotoWithOpts(goal, opts)
	if op == "startGoto" {
		return done(nil)
	}
	stats := ctl.Stats
	startedTick := c.TicksConnected()
	target, hasTarget := GoalTarget(goal)
	bestDistance := math.Inf(1)
	bestTick := startedTick
	return js.Pending{Poll: func() (bool, jsonv.Value, error) {
		// Give the goto a couple of game ticks to be handled before checking whether the pathfinder is idle.
		now := c.TicksConnected()
		waited := saturatingSub(now, startedTick)
		if _, ok := c.Entity(); !ok {
			return false, nil, nil
		}
		position := c.Position()
		// A goal the pathfinder can't reach it keeps trying; give up after 15 s without getting closer.
		if hasTarget {
			dx := position.X - target.X
			dz := position.Z - target.Z
			dy := 0.0
			if !math.IsNaN(target.Y) {
				dy = position.Y - target.Y
			}
			distance := math.Sqrt(dx*dx + dy*dy + dz*dz)
			if distance < bestDistance-0.5 {
				bestDistance = distance
				bestTick = now
			}
			if saturatingSub(now, bestTick) > stallTicks && !GoalReached(goal, position) {
				pf.Stop(true)
				stats.GoalsFailed.Add(1)
				return true, jsonv.Obj("reached", false, "stalled", true, "position", Vec3JSON(position)), nil
			}
		}
		if waited < 3 || !pf.IsGotoTargetReached() {
			return false, nil, nil
		}
		reached := GoalReached(goal, position)
		if reached {
			stats.GoalsReached.Add(1)
		} else {
			stats.GoalsFailed.Add(1)
		}
		return true, jsonv.Obj("reached", reached, "position", Vec3JSON(position)), nil
	}}, nil
}

func screenshotOp(c *client.Client, args jsonv.Value) (js.OpResult, error) {
	width := min(max(u64Or(args, "width", 640), 16), 1920)
	height := min(max(u64Or(args, "height", 360), 16), 1080)
	shot, err := Screenshot(c, uint32(width), uint32(height), f64Or(args, "fov", 70), f64Or(args, "reach", 48))
	if err != nil {
		return nil, err
	}
	var note jsonv.Value
	if shot.Note != nil {
		note = *shot.Note
	}
	return done(jsonv.Obj(
		"png", base64.StdEncoding.EncodeToString(shot.PNG),
		"width", jsonv.Uint(width),
		"height", jsonv.Uint(height),
		"textured", shot.Textured,
		"note", note,
		"packs", jsonStrings(shot.Packs),
	))
}

// ClickPayloadNBT is a dialog's inputs (JSON) as custom_click_action's NBT: strings, numbers (as ints or floats),
// booleans (as bytes), objects and arrays; nil unless it is an object.
func ClickPayloadNBT(value jsonv.Value) nbt.Tag {
	if _, ok := value.(*jsonv.Object); !ok {
		return nil
	}
	compound, ok := clickTag(value).(nbt.Compound)
	if !ok {
		return nil
	}
	return compound
}

func clickTag(value jsonv.Value) nbt.Tag {
	switch typed := value.(type) {
	case nil:
		return nbt.Byte(0)
	case bool:
		if typed {
			return nbt.Byte(1)
		}
		return nbt.Byte(0)
	case jsonv.Number:
		if integer, ok := typed.Int64(); ok && integer >= math.MinInt32 && integer <= math.MaxInt32 {
			return nbt.Int(int32(integer))
		}
		return nbt.Float(float32(typed.Float64()))
	case string:
		return nbt.String(typed)
	case []jsonv.Value:
		strings := make([]nbt.Tag, 0, len(typed))
		for _, entry := range typed {
			strings = append(strings, nbt.String(jsonv.Marshal(entry)))
		}
		return nbt.List{ElementID: nbt.StringID, Elements: strings}
	case *jsonv.Object:
		if kind, ok := typed.Get("$nbt"); ok {
			entry, _ := typed.Get("value")
			number, _ := jsonv.AsF64(entry)
			kindName, _ := jsonv.AsString(kind)
			switch kindName {
			case "byte":
				return nbt.Byte(int8(rustCastInt(number, math.MinInt8, math.MaxInt8)))
			case "short":
				return nbt.Short(int16(rustCastInt(number, math.MinInt16, math.MaxInt16)))
			case "int":
				return nbt.Int(int32(rustCastInt(number, math.MinInt32, math.MaxInt32)))
			case "long":
				return nbt.Long(rustCastInt(number, math.MinInt64, math.MaxInt64))
			case "float":
				return nbt.Float(float32(number))
			case "double":
				return nbt.Double(number)
			}
			if text, ok := jsonv.AsString(entry); ok {
				return nbt.String(text)
			}
			return nbt.String(jsonv.Marshal(entry))
		}
		compound := nbt.Compound{}
		for _, key := range typed.Keys() {
			entry, _ := typed.Get(key)
			compound = setCompound(compound, key, clickTag(entry))
		}
		return compound
	}
	return nbt.Byte(0)
}

func setCompound(compound nbt.Compound, name string, tag nbt.Tag) nbt.Compound {
	for index := range compound {
		if compound[index].Name == name {
			compound[index].Value = tag
			return compound
		}
	}
	return append(compound, nbt.Entry{Name: name, Value: tag})
}

// rustCastInt is Rust's saturating `f64 as iN`: NaN is 0.
func rustCastInt(value float64, low, high int64) int64 {
	switch {
	case math.IsNaN(value):
		return 0
	case value <= float64(low):
		return low
	case value >= float64(high):
		return high
	}
	return int64(value)
}
