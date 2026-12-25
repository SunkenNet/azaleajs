package client

import (
	"azaleajs/internal/core"
	"azaleajs/internal/nbt"
	"azaleajs/internal/physics"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/config"
	"azaleajs/internal/protocol/packets/login"
	"azaleajs/internal/registry/data"
)

// handleConfig is azalea's configuration packet handler.
func (c *Client) handleConfig(p config.ClientboundPacket) {
	switch p := p.(type) {
	case *config.ClientboundRegistryData:
		entries := make([]data.RegistryEntry, len(p.Entries))
		for i, e := range p.Entries {
			entries[i].Key = e.Key
			if e.Value != nil {
				c.tagRefs.element(p.RegistryID.String()+"/"+e.Key.String(), e.Value)
				v := nbt.WrapInCompound(e.Value)
				entries[i].Value = &v
			}
		}
		if err := c.holder.Shared.Registries().Append(p.RegistryID, entries); err != nil {
			c.log.Warn("registry data", "registry", p.RegistryID, "err", err)
		}
	case *config.ClientboundDisconnect:
		c.log.Warn("got disconnect packet", "reason", plain(p.Reason))
		c.msgs.disconnects = append(c.msgs.disconnects, disconnectRequest{reason: p.Reason})
	case *config.ClientboundUpdateTags:
		c.tagRefs.tags(p)
	case *config.ClientboundFinishConfiguration:
		if reason := c.tagRefs.missing(); reason != nil {
			c.log.Warn("cannot finish the configuration", "reason", plain(reason))
			c.msgs.disconnects = append(c.msgs.disconnects, disconnectRequest{reason: reason})
			return
		}
		c.setState(packetid.Play)
		c.sendConfig(&config.ServerboundFinishConfiguration{})
		c.inConfig = false
		c.insertJoined()
	case *config.ClientboundKeepAlive:
		c.emit(KeepAliveEvent{ID: p.KeepAliveID})
		c.sendConfig(&config.ServerboundKeepAlive{KeepAliveID: p.KeepAliveID})
	case *config.ClientboundPing:
		c.sendConfig(&config.ServerboundPong{PingID: p.PingID})
	case *config.ClientboundResourcePackPush:
		c.msgs.resourcePacks = append(c.msgs.resourcePacks, ResourcePackEvent{UUID: p.UUID, URL: p.URL, Hash: p.Hash, Required: p.Required, Prompt: p.Prompt})
	case *config.ClientboundCookieRequest:
		c.requestCookie(p.Key)
	case *config.ClientboundStoreCookie:
		c.storeCookie(p.Key, p.Payload)
	case *config.ClientboundSelectKnownPacks:
		c.sendConfig(&config.ServerboundSelectKnownPacks{KnownPacks: []config.KnownPack{}})
	case *config.ClientboundCodeOfConduct:
		c.sendConfig(&config.ServerboundAcceptCodeOfConduct{})
	}
}

// insertJoined is finish_configuration inserting JoinedClientBundle and
// LocalEntity.
func (c *Client) insertJoined() {
	c.joined = newJoinedState()
	p := c.body.Player
	p.Movement = physics.MovementState{}
	p.Hunger = &physics.Hunger{Food: 20, Saturation: 5}
	p.LastSentLook = &core.LookDirection{}
	c.lastSentHotbar = nil
	c.lastEquipment = nil
	c.mining = nil
	c.miningQueued = nil
	c.attackQueued = nil
	c.startUseItem = nil
}

// handleLoginPacket handles a login-state packet arriving after the
// connecting goroutine has finished login, which only happens in manual
// clients.
func (c *Client) handleLoginPacket(p login.ClientboundPacket) {
	c.emit(LoginPacketEvent{Packet: p})
	switch p := p.(type) {
	case *login.ClientboundLoginDisconnect:
		c.msgs.disconnects = append(c.msgs.disconnects, disconnectRequest{reason: p.Reason})
	case *login.ClientboundLoginFinished:
		c.sendLogin(&login.ServerboundLoginAcknowledged{})
		c.profile = p.GameProfile
		c.inConfig = true
		c.setState(packetid.Configuration)
	case *login.ClientboundCustomQuery:
		c.msgs.customQueries = append(c.msgs.customQueries, p.TransactionID)
	case *login.ClientboundCookieRequest:
		c.sendLogin(&login.ServerboundCookieResponse{Key: p.Key})
	}
}
