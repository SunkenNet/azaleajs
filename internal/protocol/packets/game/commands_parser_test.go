package game_test

import (
	"bytes"
	"reflect"
	"testing"

	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packets/game"
)

// The ids are positions in vanilla 26.3's command_argument_type registry; a
// captured commands packet that uses dialog, feature or uuid arguments put
// azalea's older numbering out of step.
func TestBrigadierParserRegistryIDs(t *testing.T) {
	for id, parser := range map[int32]game.BrigadierParser{
		0:  game.BrigadierParserBool{},
		55: game.BrigadierParserContextFloatProvider{},
		56: game.BrigadierParserContextIntProvider{},
		57: game.BrigadierParserSlotSource{},
		58: game.BrigadierParserDialog{},
		59: game.BrigadierParserFeature{},
		60: game.BrigadierParserSwingAnimation{},
		61: game.BrigadierParserUUID{},
	} {
		var w buf.Writer
		game.WriteBrigadierParser(&w, parser)
		if want := buf.AppendVarInt(nil, id); !bytes.Equal(w.B, want) {
			t.Errorf("%T written as % x, want % x", parser, w.B, want)
		}
		r := buf.NewReader(buf.AppendVarInt(nil, id))
		if got := game.ReadBrigadierParser(r); r.Err() != nil || !reflect.DeepEqual(got, parser) {
			t.Errorf("id %d read as %T (%v), want %T", id, got, r.Err(), parser)
		}
	}
	r := buf.NewReader(buf.AppendVarInt(nil, 62))
	if game.ReadBrigadierParser(r); r.Err() == nil {
		t.Error("an unknown argument type id read without error")
	}
}
