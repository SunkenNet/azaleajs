package client

import (
	"fmt"

	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
)

// shown is what the packets since the configuration put before the player, as far as a later one can fail to fit it. Minecraft's own
// client throws on such a packet and leaves with "Network Protocol Error". A bot that went on would hide that from whoever tests with
// it. It is this bot's own, as bots of one swarm may share a world whose servers number their entities alike.
type shown struct {
	kinds      map[core.MinecraftEntityID]registry.EntityKind
	bars       map[core.UUID]struct{}
	objectives map[string]struct{}
	teams      map[string]map[string]struct{}
	teamOf     map[string]string
}

func newShown() shown {
	return shown{
		kinds:      map[core.MinecraftEntityID]registry.EntityKind{},
		bars:       map[core.UUID]struct{}{},
		objectives: map[string]struct{}{},
		teams:      map[string]map[string]struct{}{},
		teamOf:     map[string]string{},
	}
}

// see is what p leaves shown, or why the client fails on it.
func (s *shown) see(p game.ClientboundPacket) (fault string) {
	switch p := p.(type) {
	case *game.ClientboundLogin, *game.ClientboundRespawn:
		clear(s.kinds)
	case *game.ClientboundAddEntity:
		s.kinds[p.EntityID] = p.EntityType
	case *game.ClientboundRemoveEntities:
		for _, id := range p.EntityIds {
			delete(s.kinds, id)
		}
	case *game.ClientboundUpdateAttributes:
		if kind, ok := s.kinds[p.EntityID]; ok {
			if _, living := entity.LivingOf(entity.NewMetadata(kind)); !living {
				return fmt.Sprintf("attributes of a %v, which does not live", kind)
			}
		}
	case *game.ClientboundBossEvent:
		switch p.Operation.(type) {
		case game.BossEventOperationAdd:
			s.bars[p.UUID] = struct{}{}
		case game.BossEventOperationRemove:
			delete(s.bars, p.UUID)
		default:
			if _, ok := s.bars[p.UUID]; !ok {
				return fmt.Sprintf("a change of boss bar %v, which is not there", p.UUID)
			}
		}
	case *game.ClientboundSetObjective:
		switch p.Method.(type) {
		case game.ObjectiveMethodAdd:
			if _, ok := s.objectives[p.ObjectiveName]; ok {
				return fmt.Sprintf("objective %q, which is there already", p.ObjectiveName)
			}
			s.objectives[p.ObjectiveName] = struct{}{}
		case game.ObjectiveMethodRemove:
			delete(s.objectives, p.ObjectiveName)
		}
	case *game.ClientboundSetPlayerTeam:
		return s.team(p.Name, p.Method)
	}
	return ""
}

func (s *shown) team(name string, method game.TeamMethod) (fault string) {
	members, known := s.teams[name]
	if add, ok := method.(game.TeamMethodAdd); ok {
		if !known {
			members = map[string]struct{}{}
			s.teams[name] = members
		}
		s.join(name, members, add.Players)
		return ""
	}
	if !known {
		return ""
	}
	switch m := method.(type) {
	case game.TeamMethodRemove:
		for member := range members {
			delete(s.teamOf, member)
		}
		delete(s.teams, name)
	case game.TeamMethodJoin:
		s.join(name, members, m.Value)
	case game.TeamMethodLeave:
		for _, member := range m.Value {
			if _, ok := members[member]; !ok {
				return fmt.Sprintf("%q leaving team %q, which they are not in", member, name)
			}
			delete(members, member)
			delete(s.teamOf, member)
		}
	}
	return ""
}

func (s *shown) join(name string, members map[string]struct{}, joining []string) {
	for _, member := range joining {
		if before, ok := s.teamOf[member]; ok {
			delete(s.teams[before], member)
		}
		members[member] = struct{}{}
		s.teamOf[member] = name
	}
}

// misfit is why the client fails on these values of the entity, which is `own` for its own player.
func (s *shown) misfit(id core.MinecraftEntityID, own bool, items entity.MetadataItems) (fault string) {
	kind, ok := s.kinds[id]
	if own {
		kind = registry.EntityKindPlayer
	} else if !ok {
		return ""
	}
	if err := entity.ApplyMetadata(entity.NewMetadata(kind), items); err != nil {
		return fmt.Sprintf("a value that a %v does not have: %v", kind, err)
	}
	return ""
}

// fail leaves as Minecraft's client does when a packet does not fit what it shows.
func (c *Client) fail(fault string) {
	reason := chat.Text("Network Protocol Error: the server sent " + fault)
	c.log.Warn("cannot go on", "reason", plain(reason))
	c.msgs.disconnects = append(c.msgs.disconnects, disconnectRequest{reason: reason})
}
