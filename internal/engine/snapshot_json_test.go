package engine

import (
	"math"
	"math/rand/v2"
	"testing"

	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/registry"
)

func TestEntityJSONTextMatchesTheValues(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 11))
	names := []string{"bot_1", `quote " and \ slash`, "tab\tnew\nline\x01", "ünïcode ✓"}
	floats := []float64{0, math.Copysign(0, -1), 1, -2.5, 1e-7, 1e17, math.NaN(), math.Inf(1), 123.456}
	pick := func() float64 {
		if random.IntN(3) == 0 {
			return floats[random.IntN(len(floats))]
		}
		return random.NormFloat64() * 300
	}
	for index := range 5000 {
		var uuid core.UUID
		for i := range uuid {
			uuid[i] = byte(random.IntN(256))
		}
		s := entitySnapshot{
			minecraftID: int32(random.Uint32()),
			position:    core.Vec3{X: pick(), Y: pick(), Z: pick()},
			kind:        registry.EntityKind(random.IntN(registry.NumEntityKind)),
			uuid:        uuid,
			velocity:    core.Vec3{X: pick(), Y: pick(), Z: pick()},
			onGround:    random.IntN(2) == 0,
			yaw:         float32(pick()),
			pitch:       float32(pick()),
			height:      float32(pick()),
			width:       float32(pick()),
			health:      float32(pick()),
			hasHealth:   random.IntN(2) == 0,
			dead:        random.IntN(2) == 0,
			isBot:       random.IntN(2) == 0,
			traits:      uint8(random.IntN(32)),
		}
		if random.IntN(2) == 0 {
			name := names[random.IntN(len(names))]
			s.username = &name
		}
		if random.IntN(3) == 0 {
			name := names[random.IntN(len(names))]
			s.customName = &name
		}
		if random.IntN(4) == 0 {
			s.item = jsonv.Obj("slot", jsonv.Uint(0), "name", "stone", "count", jsonv.Uint(3))
		}
		if random.IntN(4) == 0 {
			owner := uuid
			owner[0] ^= 0xff
			s.owner = &owner
		}
		if random.IntN(4) == 0 {
			s.villager = &entity.VillagerData{Profession: registry.VillagerProfession(random.IntN(registry.NumVillagerProfession)),
				Level: random.Uint32()}
		}
		distance := pick()
		want := jsonv.Marshal(s.json(distance))
		if got := string(s.appendJSON(nil, distance)); got != want {
			t.Fatalf("entity %d:\n got %s\nwant %s", index, got, want)
		}
	}
}
