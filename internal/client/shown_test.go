package client

import (
	"testing"

	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
)

func TestShown(t *testing.T) {
	s := newShown()
	bar, other := core.UUID{1}, core.UUID{2}
	for i, step := range []struct {
		packet game.ClientboundPacket
		fails  bool
	}{
		{&game.ClientboundBossEvent{UUID: bar, Operation: game.BossEventOperationAdd{}}, false},
		{&game.ClientboundBossEvent{UUID: bar, Operation: game.BossEventOperationUpdateProgress{Value: 0.5}}, false},
		{&game.ClientboundBossEvent{UUID: other, Operation: game.BossEventOperationUpdateProgress{Value: 0.5}}, true},
		{&game.ClientboundBossEvent{UUID: bar, Operation: game.BossEventOperationRemove{}}, false},
		{&game.ClientboundBossEvent{UUID: bar, Operation: game.BossEventOperationRemove{}}, false},
		{&game.ClientboundBossEvent{UUID: bar, Operation: game.BossEventOperationUpdateName{}}, true},

		{&game.ClientboundSetObjective{ObjectiveName: "a", Method: game.ObjectiveMethodAdd{}}, false},
		{&game.ClientboundSetObjective{ObjectiveName: "a", Method: game.ObjectiveMethodAdd{}}, true},
		{&game.ClientboundSetObjective{ObjectiveName: "a", Method: game.ObjectiveMethodRemove{}}, false},
		{&game.ClientboundSetObjective{ObjectiveName: "a", Method: game.ObjectiveMethodAdd{}}, false},
		{&game.ClientboundSetObjective{ObjectiveName: "b", Method: game.ObjectiveMethodChange{}}, false},

		{&game.ClientboundSetPlayerTeam{Name: "red", Method: game.TeamMethodAdd{Players: []string{"one", "two"}}}, false},
		{&game.ClientboundSetPlayerTeam{Name: "blue", Method: game.TeamMethodAdd{Players: []string{"two"}}}, false},
		{&game.ClientboundSetPlayerTeam{Name: "red", Method: game.TeamMethodLeave{Value: []string{"one"}}}, false},
		{&game.ClientboundSetPlayerTeam{Name: "red", Method: game.TeamMethodLeave{Value: []string{"two"}}}, true},
		{&game.ClientboundSetPlayerTeam{Name: "red", Method: game.TeamMethodJoin{Value: []string{"two"}}}, false},
		{&game.ClientboundSetPlayerTeam{Name: "red", Method: game.TeamMethodRemove{}}, false},
		{&game.ClientboundSetPlayerTeam{Name: "red", Method: game.TeamMethodLeave{Value: []string{"two"}}}, false},

		{&game.ClientboundAddEntity{EntityID: 7, EntityType: registry.EntityKindItem}, false},
		{&game.ClientboundUpdateAttributes{EntityID: 7}, true},
		{&game.ClientboundAddEntity{EntityID: 7, EntityType: registry.EntityKindCow}, false},
		{&game.ClientboundUpdateAttributes{EntityID: 7}, false},
		{&game.ClientboundUpdateAttributes{EntityID: 8}, false},
	} {
		if fault := s.see(step.packet); (fault != "") != step.fails {
			t.Errorf("step %d, %T: %q", i, step.packet, fault)
		}
	}
}

// The profile of a mannequin, sent of a player: "Invalid entity data item type for field 17".
func TestMisfit(t *testing.T) {
	s := newShown()
	profile := entity.MetadataItems{{Index: 17, Value: entity.ResolvableProfileValue{}}}
	absorption := entity.MetadataItems{{Index: 17, Value: entity.FloatValue(4)}}
	s.see(&game.ClientboundAddEntity{EntityID: 7, EntityType: registry.EntityKindPlayer})
	s.see(&game.ClientboundAddEntity{EntityID: 8, EntityType: registry.EntityKindMannequin})
	for i, step := range []struct {
		id    core.MinecraftEntityID
		own   bool
		items entity.MetadataItems
		fails bool
	}{
		{7, false, absorption, false},
		{7, false, profile, true},
		{8, false, profile, false},
		{8, false, absorption, true},
		{1, true, profile, true},
		{1, true, absorption, false},
		// the client takes no value of an entity that it does not have
		{9, false, profile, false},
	} {
		if fault := s.misfit(step.id, step.own, step.items); (fault != "") != step.fails {
			t.Errorf("step %d: %q", i, fault)
		}
	}
}
