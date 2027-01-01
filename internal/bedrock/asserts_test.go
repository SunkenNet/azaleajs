package bedrock

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func TestPlayersWithoutAbilitiesStopADebugClient(t *testing.T) {
	s, _ := plainsSession(t, nil, nil)
	add := func(id uint64, name string, layers ...protocol.AbilityLayer) {
		receive(t, s, &packet.AddPlayer{UUID: uuid.New(), Username: name, EntityRuntimeID: id, AbilityData: protocol.AbilityData{EntityUniqueID: int64(id), Layers: layers}})
	}
	all := protocol.AbilityLayer{Type: protocol.AbilityLayerTypeBase, Abilities: protocol.AbilityCount - 1}
	add(5, "Whole", all)
	add(6, "Empty")
	// Two layers can have the values between them.
	add(7, "Split", protocol.AbilityLayer{Abilities: 0xff}, protocol.AbilityLayer{Type: 1, Abilities: (protocol.AbilityCount - 1) &^ 0xff})
	add(8, "Nearly", protocol.AbilityLayer{Abilities: (protocol.AbilityCount - 1) &^ protocol.AbilityFlying &^ protocol.AbilityMuted})
	got := s.assertList()
	if len(got) != 2 || got[0].Packet != "AddPlayer" || !strings.Contains(got[0].Subject, "Empty") || !strings.Contains(got[0].Reason, "build, mine") || !strings.Contains(got[0].Reason, "0 ability layers") {
		t.Fatalf("%+v", got)
	}
	if !strings.Contains(got[1].Reason, "no value for flying, muted in any") {
		t.Errorf("%+v", got[1])
	}
	receive(t, s, &packet.UpdateAbilities{AbilityData: protocol.AbilityData{EntityUniqueID: 6, Layers: []protocol.AbilityLayer{all}}})
	if got = s.assertList(); len(got) != 1 || !strings.Contains(got[0].Subject, "Nearly") {
		t.Errorf("after the values came: %+v", got)
	}
	if at(t, s.topic(t, "asserts"), 0, "packet") != "AddPlayer" || at(t, s.state(), "asserts", 0, "packet") != "AddPlayer" {
		t.Error("scripts cannot read them")
	}
}

func TestBindingsOfTheWrongTypeStopADebugClient(t *testing.T) {
	s, _ := uiSession(t, map[string]string{
		"ui/_ui_defs.json": `{"ui_defs": ["ui/server_form.json"]}`,
		"ui/server_form.json": `{"namespace": "server_form", "third_party_server_screen": {"type": "panel", "factory": {"name": "server_form_factory", "control_ids": {"long_form": "server_form.long_form"}}},
			"long_form": {"type": "panel", "controls": [{"title": {"type": "label", "text": "#text", "bindings": [{"binding_type": "view", "source_property_name": "(0 + 1)", "target_property_name": "#text"}]}}]}}`,
	}, nil)
	receive(t, s, &packet.ModalFormRequest{FormID: 1, FormData: []byte(`{"type":"form","title":"t","content":"","buttons":[]}`)})
	stepTicksScreen(s, 1)
	got := s.assertList()
	if len(got) != 1 || got[0].Packet != "ModalFormRequest" || got[0].Subject != "server_form.third_party_server_screen: long_form/title" || got[0].Reason != "#text takes a text, and the binding (0 + 1) gives it a number" {
		t.Errorf("%+v", got)
	}
}
