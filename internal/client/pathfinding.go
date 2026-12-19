package client

import (
	"azaleajs/internal/core"
	"azaleajs/internal/inventory"
	"azaleajs/internal/pathfinder"
	"azaleajs/internal/physics"
	"azaleajs/internal/world"
)

// Pathfinder is the client's pathfinder, azalea's Pathfinder component:
// Goto and Stop on it take effect in the client's next frame, which runs
// its Update and its game ticks run its Tick, in azalea's schedule order.
func (c *Client) Pathfinder() *pathfinder.Pathfinder { return c.pf }

// pathBot is the client as the pathfinder sees it. Its methods read and
// write the client without its lock, so they may only be called from the
// client's own frame (the pathfinder's Update and Tick).
type pathBot struct{ c *Client }

func (b pathBot) Position() core.Vec3 { return b.c.body.Position }

func (b pathBot) Physics() *physics.Physics { return &b.c.body.Physics }

func (b pathBot) World() *world.World {
	if b.c.worldName == nil || !b.c.hasEntity {
		return nil
	}
	return b.c.holder.Shared
}

func (b pathBot) Menu() *inventory.Menu {
	if b.c.joined == nil {
		return nil
	}
	return b.c.joined.inventory.InventoryMenu
}

func (b pathBot) Mining() (core.BlockPos, bool) {
	if b.c.mining == nil {
		return core.BlockPos{}, false
	}
	return b.c.mining.Pos, true
}

// The look, walk, sprint, jump and mining writes are azalea's messages,
// read by the next frame's Update; crouching and the hotbar slot are a
// component write and an observer there, so they apply at once.

func (b pathBot) LookAt(position core.Vec3) {
	b.c.actions = append(b.c.actions, func() { b.c.lookAt(position) })
}

func (b pathBot) Walk(direction physics.WalkDirection) {
	b.c.actions = append(b.c.actions, func() { b.c.body.Walk(direction) })
}

func (b pathBot) Sprint(direction physics.SprintDirection) {
	b.c.actions = append(b.c.actions, func() { b.c.body.Sprint(direction) })
}

func (b pathBot) Jump() { b.c.actions = append(b.c.actions, b.c.jumpOnce) }

func (b pathBot) SetCrouching(crouching bool) { b.c.body.SetCrouching(crouching) }

func (b pathBot) SetSelectedHotbarSlot(slot uint8) {
	if b.c.joined != nil && slot < 9 {
		b.c.joined.inventory.SelectedHotbarSlot = slot
	}
}

func (b pathBot) StartMining(pos core.BlockPos) {
	b.c.msgs.startMining = append(b.c.msgs.startMining, startMiningRequest{pos: pos, force: true})
}

func (b pathBot) SendChat(message string) {
	b.c.msgs.sendChat = append(b.c.msgs.sendChat, sendChatRequest{message, chatKindAuto})
}
