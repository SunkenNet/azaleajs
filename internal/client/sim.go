package client

import (
	"azaleajs/internal/auth"
	"azaleajs/internal/core"
	"azaleajs/internal/physics"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/world"
)

// NewSimulated creates a manual client already standing in a world, with
// no connection: azalea's pathfinder simulation player. It has an
// inventory, mining and a game mode, but no hunger and no last sent look,
// so it may always sprint and never sends movement packets. Frames run with
// RunFrame; packets it would send only reach Options.OnSend.
func NewSimulated(opts Options, shared *world.World, pos core.Vec3) *Client {
	c := newClient(opts)
	c.manual = true
	c.mu.Lock()
	defer c.mu.Unlock()
	c.session = 1
	c.state = packetid.Play
	c.profile.UUID = core.UUID{}
	c.detached.UUID = core.UUID{}
	c.joined = newJoinedState()
	c.body.Player.Movement = physics.MovementState{}
	c.holder = WorldHolder{Shared: shared, Partial: world.NewPartialWorld(8, world.NoEntity)}
	c.insertEntityBundle(0, shared.Name)
	c.loginAdded = false
	c.setGameMode(core.Survival)
	b := c.body
	b.Position = pos
	b.LastSentPosition = pos
	b.Physics = physics.NewPhysics(b.Dimensions, pos)
	c.pushSelf()
	c.events = nil
	return c
}

// Physics is a copy of the client's physics state.
func (c *Client) Physics() physics.Physics {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.body.Physics
}

// SetProfile replaces the game profile, as a simulation's
// GameProfileComponent.
func (c *Client) SetProfile(p auth.GameProfile) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.profile = p
}

// MineBlockPos is the block the mining progress counts for, azalea's
// MineBlockPos.
func (c *Client) MineBlockPos() (core.BlockPos, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.joined == nil || c.joined.minePos == nil {
		return core.BlockPos{}, false
	}
	return *c.joined.minePos, true
}
