package physics

import (
	"reflect"
	"slices"
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/registry"
)

func TestReplayIsDeterministic(t *testing.T) {
	for _, sc := range parityScenarios(t) {
		first, second := runScenario(sc), runScenario(sc)
		if !reflect.DeepEqual(first, second) {
			t.Fatalf("%s: two runs differ", sc.Name)
		}
	}
}

func TestCloneSimulatesAhead(t *testing.T) {
	env := sceneEnv("azalea:simulation", sceneChunks(), newSceneWorld(t).floor(63, block.Default(registry.BlockKindStone)).list())
	b := NewPlayer(core.Vec3{X: 0.5, Y: 64, Z: 0.5})
	b.Sprint(SprintForward)
	b.Jumping = true
	for range 10 {
		Tick(env, b)
	}
	ahead := b.Clone()
	for range 15 {
		Tick(env, ahead)
	}
	for range 15 {
		Tick(env, b)
	}
	if !reflect.DeepEqual(snapshotOf(ahead), snapshotOf(b)) {
		t.Fatal("a clone run ahead differs from the body run the same ticks")
	}
	ahead.Attributes.MovementSpeed.Remove(SprintingModifier().ID)
	if len(b.Attributes.MovementSpeed.Modifiers()) != 1 {
		t.Fatal("a clone shares attribute modifiers with its body")
	}
}

func TestPlayerPackets(t *testing.T) {
	env := sceneEnv("azalea:simulation", sceneChunks(), newSceneWorld(t).floor(63, block.Default(registry.BlockKindStone)).list())
	b := NewPlayer(core.Vec3{X: 0.5, Y: 64.5, Z: 0.5})
	b.Player.LastSentLook = &core.LookDirection{}

	packets := Tick(env, b)
	want := []Packet{PlayerLoadedPacket{}}
	if !slices.Equal(packets, want) {
		t.Fatalf("first tick sent %v, want %v", packets, want)
	}

	var sent []Packet
	for range 5 {
		sent = append(sent, Tick(env, b)...)
	}
	if !slices.ContainsFunc(sent, func(p Packet) bool {
		m, ok := p.(MovePlayerPacket)
		return ok && m.Kind == MovePos && m.Flags.OnGround
	}) {
		t.Fatalf("landing sent %v, want a position packet on the ground", sent)
	}

	b.Sprint(SprintForward)
	packets = Tick(env, b)
	if !slices.Contains(packets, Packet(PlayerInputPacket{PlayerInput{Forward: true, Sprint: true}})) ||
		!slices.Contains(packets, Packet(PlayerCommandPacket{StartSprinting})) {
		t.Fatalf("sprinting sent %v", packets)
	}
	if m, ok := packets[len(packets)-1].(MovePlayerPacket); !ok || m.Kind != MovePos || m.Pos != b.Position {
		t.Fatalf("sprinting sent %v, want a position packet last", packets)
	}

	b.Walk(WalkNone)
	for range 20 {
		Tick(env, b)
	}
	b.Look = core.LookDirection{YRot: 90}
	packets = Tick(env, b)
	if m, ok := packets[len(packets)-1].(MovePlayerPacket); !ok || m.Kind != MoveRot || m.Look != b.Look {
		t.Fatalf("turning sent %v, want a rotation packet", packets)
	}

	quiet := 0
	for range 20 {
		packets = Tick(env, b)
		if len(packets) == 0 {
			quiet++
			continue
		}
		if m, ok := packets[0].(MovePlayerPacket); !ok || m.Kind != MovePos {
			t.Fatalf("standing still sent %v", packets)
		}
	}
	if quiet != 19 {
		t.Fatalf("standing still for 20 ticks sent %d packets, want one reminder", 20-quiet)
	}
}

func TestStepInput(t *testing.T) {
	env := sceneEnv("azalea:simulation", sceneChunks(), newSceneWorld(t).floor(63, block.Default(registry.BlockKindStone)).list())
	b := NewPlayer(core.Vec3{X: 0.5, Y: 64, Z: 0.5})
	for range 20 {
		Step(env, b, Input{Direction: WalkForward, Sprint: true, Look: core.LookDirection{YRot: -90}})
	}
	if !b.Player.Sprinting || !(b.Position.X > 4) || b.Position.Z != 0.5 {
		t.Fatalf("sprinting east: sprinting %v at %v", b.Player.Sprinting, b.Position)
	}
	Step(env, b, Input{Direction: WalkForward, Look: core.LookDirection{YRot: -90}})
	if b.Player.Sprinting {
		t.Fatal("walking should stop sprinting")
	}
	for range 10 {
		Step(env, b, Input{Crouch: true})
	}
	if b.Player.Pose != entity.PoseCrouching || !b.Player.Crouching {
		t.Fatalf("crouching: pose %v, crouching %v", b.Player.Pose, b.Player.Crouching)
	}
}
