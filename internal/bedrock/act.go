package bedrock

import (
	"fmt"
	"math"
	"slices"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// What the player does to the world: using, attacking and picking what it
// points at, and breaking and placing blocks.

const (
	reachEntity = 5
	reachBlock  = 7
)

func (s *session) swingArm(source uint8) error {
	s.self().swing, s.self().swingTicks = s.tick, swingTicks
	return s.send(&packet.Animate{ActionType: packet.AnimateActionSwingArm, EntityRuntimeID: s.data.EntityRuntimeID, SwingSource: source})
}

// reachActor is the point of an entity nearest to the eyes, if the player can
// reach it. The entity may have moved or gone since a script saw it.
func (s *session) reachActor(id uint64) (*actor, vec, bool) {
	a := s.actors[id]
	if a == nil || a.Height <= 0 || a.Width <= 0 {
		return nil, vec{}, false
	}
	d := s.pos.Sub(a.Position)
	half := a.Width / 2
	point := vec{max(-half, min(d[0], half)), max(0, min(d[1], a.Height)), max(-half, min(d[2], half))}
	if d.Sub(point).Len() > reachEntity || !s.visible(s.pos, a.Position.Add(point)) {
		return a, point, false
	}
	return a, point, true
}

func (s *session) useOnActor(id uint64, action int32) (bool, error) {
	_, point, ok := s.reachActor(id)
	if !ok {
		return false, nil
	}
	err := s.send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemOnEntityTransactionData{
		TargetEntityRuntimeID: id, ActionType: action, HotBarSlot: int32(s.held), HeldItem: s.heldStack(), Position: s.pos, ClickedPosition: point,
	}})
	return err == nil, err
}

func (s *session) interact(id uint64) (bool, error) {
	return s.useOnActor(id, protocol.UseItemOnEntityActionInteract)
}

func (s *session) attack(id uint64) (bool, error) {
	if s.actors[id] == nil {
		return false, nil
	}
	if err := s.swingArm(packet.AnimateSwingSourceAttack); err != nil {
		return false, err
	}
	return s.useOnActor(id, protocol.UseItemOnEntityActionAttack)
}

// pointedNow is pointedActor once a tick, for every name tag that asks.
func (s *session) pointedNow() *actor {
	if s.pointedAt != s.tick+1 {
		s.pointed, s.pointedAt = s.pointedActor(), s.tick+1
	}
	return s.pointed
}

// pointedActor is the entity under the crosshair, unless a block is before it.
func (s *session) pointedActor() *actor {
	ray := direction(s.yaw, s.pitch)
	limit := float32(reachEntity)
	if hit := s.pick(s.pos, s.pos.Add(ray.Mul(limit))); hit != nil {
		limit = hit.point.Sub(s.pos).Len()
	}
	var best *actor
	for _, a := range s.actors {
		if a.Width <= 0 || a.Height <= 0 {
			continue
		}
		half := a.Width / 2
		near, far, _ := hitBox([3]float32{-half, 0, -half}, [3]float32{half, a.Height, half}, s.pos.Sub(a.Position), ray)
		if near < far && far > 0 && max(0, near) < limit {
			best, limit = a, max(0, near)
		}
	}
	return best
}

func (s *session) useTransaction(action uint32) *protocol.UseItemTransactionData {
	return &protocol.UseItemTransactionData{ActionType: action, TriggerType: protocol.TriggerTypePlayerInput, Position: s.pos, HotBarSlot: int32(s.held),
		HeldItem: s.heldStack(), BlockFace: -1, ClientPrediction: protocol.ClientPredictionSuccess}
}

func (s *session) click() error {
	use := s.useTransaction(protocol.UseItemActionClickAir)
	if hit := s.pick(s.pos, s.pos.Add(direction(s.yaw, s.pitch).Mul(reachEntity))); hit != nil {
		s.aimUse(use, hit)
	} else {
		s.startUsing()
	}
	return s.send(&packet.InventoryTransaction{TransactionData: use})
}

func (s *session) aimUse(use *protocol.UseItemTransactionData, hit *hitResult) {
	p := hit.block
	use.BlockPosition, use.BlockFace = p, hit.face
	use.BlockRuntimeID = s.networkID(s.block(int(p[0]), int(p[1]), int(p[2])))
	use.ClickedPosition = hit.point.Sub(vec{float32(p[0]), float32(p[1]), float32(p[2])})
	use.ActionType = protocol.UseItemActionClickBlock
}

func (s *session) startUsing() {
	if s.heldStack().Stack.Count > 0 {
		s.using, s.useSince = true, s.tick
	}
}

func faceNumber(name string) (int32, error) {
	if name == "" {
		name = "up"
	}
	i := slices.Index(faces[:], name)
	if i < 0 {
		return 0, unknownName("face", name, faces[:]...)
	}
	return int32(i), nil
}

var faceSteps = [6]protocol.BlockPos{{0, -1, 0}, {0, 1, 0}, {0, 0, -1}, {0, 0, 1}, {-1, 0, 0}, {1, 0, 0}}

// useBlock clicks a side of a block, which places a held block against it.
func (s *session) useBlock(at protocol.BlockPos, face string) (object, error) {
	side, err := faceNumber(face)
	if err != nil {
		return nil, err
	}
	step := faceSteps[side]
	local := vec{.5 + float32(step[0])/2, .5 + float32(step[1])/2, .5 + float32(step[2])/2}
	point := vec{float32(at[0]), float32(at[1]), float32(at[2])}.Add(local)
	if point.Sub(s.pos).Len() > reachBlock {
		return nil, fmt.Errorf("block %v is out of reach", at)
	}
	use := s.useTransaction(protocol.UseItemActionClickBlock)
	s.aimUse(use, &hitResult{at, point, side})
	if err := s.swingArm(packet.AnimateSwingSourceInteract); err != nil {
		return nil, err
	}
	placed := protocol.BlockPos{at[0] + step[0], at[1] + step[1], at[2] + step[2]}
	return object{"block": s.names[s.block(int(at[0]), int(at[1]), int(at[2]))], "item": s.itemName(use.HeldItem.Stack.NetworkID), "beside": placed},
		s.send(&packet.InventoryTransaction{TransactionData: use})
}

// useItem uses the held item itself, wherever the player looks.
func (s *session) useItem() error {
	s.startUsing()
	return s.send(&packet.InventoryTransaction{TransactionData: s.useTransaction(protocol.UseItemActionClickAir)})
}

func (s *session) releaseItem() error {
	s.using = false
	return s.send(&packet.InventoryTransaction{TransactionData: &protocol.ReleaseItemTransactionData{ActionType: protocol.ReleaseItemActionRelease,
		HotBarSlot: int32(s.held), HeldItem: s.heldStack(), HeadPosition: s.pos}})
}

// digging is a block that the player is breaking.
type digging struct {
	at     protocol.BlockPos
	face   int32
	ticks  uint64
	total  uint64
	begun  bool
	stop   bool
	result string
}

// dig starts to break a block. It takes the time that the block says, or that
// the caller knows better.
func (s *session) dig(at protocol.BlockPos, seconds *float64) (object, error) {
	id := s.block(int(at[0]), int(at[1]), int(at[2]))
	if id == 0 {
		return nil, fmt.Errorf("there is no block at %v", at)
	}
	if blockCenter(at).Sub(s.pos).Len() > reachBlock {
		return nil, fmt.Errorf("block %v is out of reach", at)
	}
	d := &digging{at: at, face: 1, result: "breaking"}
	if hit := s.pick(s.pos, blockCenter(at)); hit != nil && hit.block == at {
		d.face = hit.face
	}
	time := s.breakSeconds(id)
	if seconds != nil {
		time = *seconds
	}
	if s.data.PlayerGameMode == packet.GameTypeCreative {
		time = 0
	}
	d.total = uint64(math.Ceil(max(0, min(600, finite(time))) / tickSeconds))
	s.digs = d
	return object{"block": s.names[id], "ticks": d.total, "face": faces[d.face]}, nil
}

// How long a hand takes for a block. Of the game's own blocks this client only
// knows the order of size.
func (s *session) breakSeconds(id uint16) float64 {
	state := s.stateOf(id)
	if state.custom != nil {
		if l := state.custom.look(state.index); l.seconds > 0 {
			return l.seconds
		}
		return 0
	}
	m := s.model(id)
	switch {
	case len(m.collision) == 0:
		return 0
	case m.solid:
		return 7.5
	}
	return 3
}

func (s *session) stopDigging() {
	if s.digs != nil {
		s.digs.stop = true
	}
}

// stepDigging puts the breaking of a block into the input of a tick, as the
// server times it from there.
func (s *session) stepDigging(in *packet.PlayerAuthInput) {
	d := s.digs
	if d == nil {
		return
	}
	var actions []protocol.PlayerBlockAction
	act := func(kind int32) {
		actions = append(actions, protocol.PlayerBlockAction{Action: kind, BlockPos: d.at, Face: d.face})
	}
	gone := s.block(int(d.at[0]), int(d.at[1]), int(d.at[2])) == 0
	switch {
	case d.stop || gone && d.begun:
		act(protocol.PlayerActionAbortBreak)
		d.result = "stopped"
		if gone {
			d.result = "broken"
		}
	case !d.begun:
		d.begun = true
		act(protocol.PlayerActionStartBreak)
		if d.total == 0 {
			d.result = "broken"
			act(protocol.PlayerActionPredictDestroyBlock)
		}
	case d.ticks >= d.total:
		act(protocol.PlayerActionPredictDestroyBlock)
		d.result = "broken"
	default:
		act(protocol.PlayerActionContinueDestroyBlock)
	}
	d.ticks++
	if s.self().swing+swingTicks <= s.tick || s.self().swingTicks == 0 {
		_ = s.swingArm(packet.AnimateSwingSourceMine)
	}
	if d.result == "broken" {
		use := s.useTransaction(protocol.UseItemActionBreakBlock)
		use.BlockPosition, use.BlockFace = d.at, d.face
		use.BlockRuntimeID = s.networkID(s.block(int(d.at[0]), int(d.at[1]), int(d.at[2])))
		in.ItemInteractionData = protocol.Option(*use)
		in.InputData.Set(packet.InputFlagPerformItemInteraction)
	}
	if d.result != "breaking" {
		s.lastDig, s.digs = object{"position": d.at, "result": d.result, "ticks": d.ticks, "tick": s.tick}, nil
	}
	in.BlockActions = protocol.Option(actions)
	in.InputData.Set(packet.InputFlagPerformBlockActions)
}

func (s *session) pickBlock(at protocol.BlockPos, data bool) error {
	return s.send(&packet.BlockPickRequest{Position: at, AddBlockNBT: data, HotBarSlot: byte(s.held)})
}

func (s *session) pickActor(id uint64, data bool) (bool, error) {
	a := s.actors[id]
	if a == nil {
		return false, nil
	}
	return true, s.send(&packet.ActorPickRequest{EntityUniqueID: a.unique, HotBarSlot: byte(s.held), WithData: data})
}

func (s *session) selectSlot(slot int) error {
	if slot < 0 || slot > 8 {
		return fmt.Errorf("a hotbar slot is 0 to 8, not %d", slot)
	}
	s.held, s.using = slot, false
	s.screen.itemText = timedText{}
	return s.send(&packet.MobEquipment{EntityRuntimeID: s.data.EntityRuntimeID, NewItem: s.heldStack(), InventorySlot: byte(slot), HotBarSlot: byte(slot)})
}

// dismount leaves what the player rides.
func (s *session) dismount() error {
	l, ok := s.links[s.data.EntityUniqueID]
	if !ok {
		return fmt.Errorf("the player rides nothing")
	}
	if s.locked(packet.ClientInputLockDismount) {
		return fmt.Errorf("the server has locked dismounting")
	}
	vehicle := uint64(l.RiddenEntityUniqueID)
	if a := s.byUnique(l.RiddenEntityUniqueID); a != nil {
		vehicle = a.ID
	}
	return s.send(&packet.Interact{ActionType: packet.InteractActionLeaveVehicle, TargetEntityRuntimeID: vehicle, Position: protocol.Option(s.pos)})
}

// writeSign answers the request to edit a sign with the texts of its sides.
func (s *session) writeSign(front, back *string) error {
	sign := s.screen.sign
	if sign == nil {
		return fmt.Errorf("the server did not open a sign")
	}
	data := s.blockEntity(sign.position)
	side := func(key string, text *string) map[string]any {
		m := map[string]any{}
		for k, v := range nbtMap(data[key]) {
			m[k] = v
		}
		if m["Text"] == nil {
			m["Text"] = ""
		}
		if text != nil {
			m["Text"] = clip(*text, 1024)
		}
		for k, v := range map[string]any{"TextOwner": "", "SignTextColor": int32(-0x1000000), "IgnoreLighting": byte(0), "HideGlowOutline": byte(0), "PersistFormatting": byte(1)} {
			if m[k] == nil {
				m[k] = v
			}
		}
		return m
	}
	id := nbtString(data["id"])
	if id == "" {
		id = "Sign"
	}
	p := sign.position
	out := map[string]any{"id": id, "x": p[0], "y": p[1], "z": p[2], "isMovable": byte(1), "IsWaxed": byte(0), "FrontText": side("FrontText", front), "BackText": side("BackText", back)}
	s.screen.sign = nil
	return s.send(&packet.BlockActorData{Position: p, NBTData: out})
}

func (s *session) editBook(slot int, pages []string, title string) error {
	if slot < 0 || slot > 35 {
		return fmt.Errorf("a book is in slot 0 to 35, not %d", slot)
	}
	for i, page := range pages[:min(len(pages), 50)] {
		if err := s.send(&packet.BookEdit{InventorySlot: int32(slot), ActionType: packet.BookActionReplacePage, PageNumber: int32(i), Text: clip(page, 256)}); err != nil {
			return err
		}
	}
	if title == "" {
		return nil
	}
	return s.send(&packet.BookEdit{InventorySlot: int32(slot), ActionType: packet.BookActionSign, Title: clip(title, 64), Author: s.ownName()})
}

func (s *session) playerState() object {
	own := s.self()
	out := object{"abilities": s.abilities, "adventure": s.adventure, "using_item": s.using, "riding": own.Riding, "attributes": own.Attribute, "properties": own.Properties,
		"flags": own.flagList(), "teleports": s.teleports, "corrections": s.corrections, "server_position": s.serverPos, "digging": nil, "last_dig": s.lastDig, "effects": own.activeEffects(s.tick),
		"events": own.Events, "scale": own.scale()}
	if d := s.digs; d != nil {
		out["digging"] = object{"position": d.at, "ticks": d.ticks, "total": d.total}
	}
	if s.using {
		out["using_ticks"] = s.tick - s.useSince
	}
	return out
}
