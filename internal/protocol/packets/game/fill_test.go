package game_test

import (
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/protocol/packets/packettest"
)

func stepCount(delta game.VecDelta) uint32 {
	if stepped, ok := delta.(game.VecDeltaStepped); ok {
		return uint32(len(stepped.Value))
	}
	return 0
}

func init() {
	packettest.RegisterFixup(func(p *game.ClientboundMoveEntityPos, _ int) {
		p.Properties = p.Properties.WithStepCount(stepCount(p.Delta))
	})
	packettest.RegisterFixup(func(p *game.ClientboundMoveEntityPosRot, _ int) {
		p.Properties = p.Properties.WithStepCount(stepCount(p.Delta))
	})
	packettest.RegisterFixup(func(a *game.NodeTypeArgument, seed int) {
		types := []string{"ask_server", "available_sounds", "summonable_entities", "post_effects", "literal"}
		if a.SuggestionsType != nil {
			*a.SuggestionsType = core.MinecraftID(types[seed%len(types)])
		}
		if a.SuggestionsType == nil || seed%len(types) != 4 {
			a.SuggestedValues = nil
		}
	})
	packettest.RegisterFixup(func(p *game.ServerboundSeenAdvancements, seed int) {
		p.Tab = nil
		if p.Action == game.SeenAdvancementsActionOpenedTab {
			tab := packettest.New[core.Identifier](seed)
			p.Tab = &tab
		}
	})
}
