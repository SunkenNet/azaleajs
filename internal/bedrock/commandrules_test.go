package bedrock

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func param(name string, kind uint32, optional bool) protocol.CommandParameter {
	return protocol.CommandParameter{Name: name, Type: kind | protocol.CommandArgValid, Optional: optional}
}

func command(name string, overloads ...[]protocol.CommandParameter) protocol.Command {
	c := protocol.Command{Name: name, AliasesOffset: 1<<32 - 1}
	for _, o := range overloads {
		c.Overloads = append(c.Overloads, protocol.CommandOverload{Parameters: o})
	}
	return c
}

func TestWhatADebugClientCannotTellApartInCommands(t *testing.T) {
	p := &packet.AvailableCommands{
		EnumValues: []string{"stone", "add", "remove", "minecraft:stone", "day"},
		Enums:      []protocol.CommandEnum{{Type: "Block", ValueIndices: []uint32{0}}, {Type: "Change", ValueIndices: []uint32{1, 2, 1}}, {Type: "Item", ValueIndices: []uint32{0, 3}}, {Type: "Time", ValueIndices: []uint32{4}}},
		Commands: []protocol.Command{
			command("help"),
			command("kick", []protocol.CommandParameter{param("who", protocol.CommandArgTypeTarget, false), param("why", protocol.CommandArgTypeMessageRoot, true)}),
			command("say", []protocol.CommandParameter{param("text", protocol.CommandArgTypeMessageRoot, false)}),
			command("time", []protocol.CommandParameter{param("day", protocol.CommandArgEnum|3, false)}, []protocol.CommandParameter{param("name", protocol.CommandArgTypeString, false)}),
			command("tp", []protocol.CommandParameter{param("where", protocol.CommandArgTypePosition, false)}, []protocol.CommandParameter{param("who", protocol.CommandArgTypeTarget, false)},
				[]protocol.CommandParameter{param("who", protocol.CommandArgTypeTarget, false), param("where", protocol.CommandArgTypePosition, false)}),
			command("give", []protocol.CommandParameter{param("count", protocol.CommandArgTypeInt, true)}, []protocol.CommandParameter{param("at", protocol.CommandArgTypeBlockPosition, false)}),
		},
	}
	want := []string{"/help is there already", "the list Block has the name", "the list Change has a value twice", "/kick: the message why is optional", "/time: day and name stand at one place and both may begin with day", "/give: count and at stand"}
	got := commandFaults(p)
	if len(got) != len(want) {
		t.Fatalf("%q", got)
	}
	for i := range want {
		if !strings.HasPrefix(got[i], want[i]) {
			t.Errorf("%q is not %q", got[i], want[i])
		}
	}
	s, _ := plainsSession(t, nil, nil)
	receive(t, s, p)
	if list := s.assertList(); len(list) != len(want) || list[0].Packet != "AvailableCommands" {
		t.Errorf("%+v", list)
	}
	receive(t, s, &packet.AvailableCommands{Commands: p.Commands[2:3]})
	if list := s.assertList(); len(list) != 0 {
		t.Errorf("a good list leaves %+v", list)
	}
}

func TestShapesAndHotbarSlotsOfADebugClient(t *testing.T) {
	s, _ := plainsSession(t, nil, nil)
	receive(t, s, &packet.VoxelShapes{})
	all := protocol.AbilityLayer{Type: protocol.AbilityLayerTypeBase, Abilities: protocol.AbilityCount - 1}
	receive(t, s, &packet.AddPlayer{UUID: uuid.New(), Username: "Ann", EntityRuntimeID: 5, AbilityData: protocol.AbilityData{EntityUniqueID: 5, Layers: []protocol.AbilityLayer{all}}},
		&packet.AddActor{EntityRuntimeID: 6, EntityUniqueID: 6, EntityType: "minecraft:zombie"},
		&packet.MobEquipment{EntityRuntimeID: 6, HotBarSlot: 255}, &packet.MobEquipment{EntityRuntimeID: 5, HotBarSlot: 255})
	list := s.assertList()
	if len(list) != 2 || !strings.Contains(list[0].Reason, "minecraft:empty is not among 0 shapes") || list[1].Packet != "MobEquipment" || !strings.Contains(list[1].Subject, "Ann") {
		t.Errorf("%+v", list)
	}
}

// Packets that a dedicated server sent, which are not kept here, pass without a
// word: BEDROCK_COMMANDS names a folder with them.
func TestCommandsOfADedicatedServer(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(os.Getenv("BEDROCK_COMMANDS"), "*0x4c.bin"))
	if os.Getenv("BEDROCK_COMMANDS") == "" || len(files) == 0 {
		t.Skip("no packets to read")
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		p := &packet.AvailableCommands{}
		p.Marshal(protocol.NewReader(strings.NewReader(string(data)), 0, false))
		if got := commandFaults(p); len(p.Commands) < 50 || len(got) != 0 {
			t.Errorf("%s: %d commands, %s", filepath.Base(file), len(p.Commands), strings.Join(got, "\n"))
		}
	}
}
