package engine

import (
	"math"
	"math/rand/v2"
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/client"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/physics"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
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

// stateValues is what appendState writes, built as values.
func stateValues(s client.SelfView) jsonv.Value {
	body := s.Body
	var health, food, saturation, experience, entityID, dimension, heldSlot, gameMode jsonv.Value
	if value, ok := s.Entity.Health(); ok {
		health = f32JSON(value)
	}
	if hunger := body.Player.Hunger; hunger != nil {
		food, saturation = jsonv.Uint(uint64(hunger.Food)), f32JSON(hunger.Saturation)
	}
	if xp := s.Experience; xp != nil {
		experience = jsonv.Obj("level", jsonv.Uint(uint64(xp.Level)), "points", jsonv.Uint(uint64(xp.Total)), "progress", f32JSON(xp.Progress))
		heldSlot = jsonv.Uint(uint64(s.HeldSlot))
	}
	if s.HasID {
		entityID = jsonv.Int(int64(s.MinecraftID))
	}
	if s.WorldName != nil {
		dimension = s.WorldName.String()
	}
	if s.HasGameMode {
		gameMode = s.GameMode.Name()
	}
	state := jsonv.Obj(
		"position", Vec3JSON(body.Position),
		"velocity", Vec3JSON(body.Physics.Velocity),
		"yRot", f32JSON(body.Look.YRot),
		"xRot", f32JSON(body.Look.XRot),
		"onGround", body.Physics.OnGround,
		"isInWater", body.Physics.WasTouchingWater,
		"isInLava", body.Physics.LavaFluidHeight > 0,
		"horizontalCollision", body.Physics.HorizontalCollision,
		"health", health,
		"food", food,
		"saturation", saturation,
		"oxygen", jsonv.Int(int64(s.Entity.Metadata.AsEntity().AirSupply/15)),
		"experience", experience,
		"height", f32JSON(body.Dimensions.Height),
		"width", f32JSON(body.Dimensions.Width),
		"eyeHeight", f32JSON(body.Dimensions.EyeHeight),
		"entityId", entityID,
		"dimension", dimension,
		"heldSlot", heldSlot,
		"dead", s.Entity.Dead,
		"gameMode", gameMode,
		"onFire", s.Entity.Metadata.AsEntity().OnFire,
		"fallDistance", jsonv.Float(body.Physics.FallDistance),
	)
	if len(s.Entity.Effects) > 0 {
		list := []jsonv.Value{}
		for effect := range registry.MobEffect(registry.NumMobEffect) {
			if data, ok := s.Entity.Effects[effect]; ok {
				list = append(list, []jsonv.Value{ShortName(effect.String()), jsonv.Int(int64(data.Amplifier)), jsonv.Int(int64(data.Duration))})
			}
		}
		state.Set("effects", list)
	}
	return state
}

func TestStateJSONTextMatchesTheValues(t *testing.T) {
	random := rand.New(rand.NewPCG(5, 23))
	yes := func() bool { return random.IntN(2) == 0 }
	number := func() float64 {
		if random.IntN(8) == 0 {
			return []float64{0, math.Copysign(0, -1), 1e-9, 1e18, math.NaN(), math.Inf(-1)}[random.IntN(6)]
		}
		return random.NormFloat64() * 300
	}
	somewhere := func() core.Vec3 { return core.Vec3{X: number(), Y: number(), Z: number()} }
	for index := range 3000 {
		body := physics.NewPlayer(somewhere())
		body.Physics.Velocity = somewhere()
		body.Physics.OnGround, body.Physics.WasTouchingWater, body.Physics.HorizontalCollision = yes(), yes(), yes()
		body.Physics.LavaFluidHeight, body.Physics.FallDistance = max(0, number()), number()
		body.Look = core.LookDirection{YRot: float32(number()), XRot: float32(number())}
		if yes() {
			body.Player.Hunger = &physics.Hunger{Food: random.Uint32N(21), Saturation: float32(number())}
		}
		// An arrow has no health.
		kind := []registry.EntityKind{registry.EntityKindPlayer, registry.EntityKindArrow}[random.IntN(2)]
		self := entity.New(core.UUID{}, 7, body.Position, kind, world.NewWorldName("overworld"))
		self.Dead = yes()
		self.Metadata.AsEntity().AirSupply = random.Int32N(400) - 50
		self.Metadata.AsEntity().OnFire = yes()
		for range random.IntN(4) {
			self.Effects[registry.MobEffect(random.IntN(registry.NumMobEffect))] = entity.MobEffectData{
				Amplifier: random.Int32N(5), Duration: random.Int32N(4000) - 1}
		}
		view := client.SelfView{Body: body, Entity: self, HeldSlot: uint8(random.IntN(9)),
			MinecraftID: core.MinecraftEntityID(random.Int32()), HasID: yes(), GameMode: core.GameMode(random.IntN(4)), HasGameMode: yes()}
		if yes() {
			view.Experience = &client.Experience{Progress: float32(number()), Level: random.Uint32(), Total: random.Uint32()}
		}
		if yes() {
			name := world.NewWorldName([]string{"overworld", "custom:the_nether", `a "quoted" name`}[random.IntN(3)])
			view.WorldName = &name
		}
		want := jsonv.Marshal(stateValues(view))
		if got := string(appendState(nil, view)); got != want {
			t.Fatalf("state %d:\n got %s\nwant %s", index, got, want)
		}
	}
}

// blockValues is what BlockJSON writes, built as values.
func blockValues(pos core.BlockPos, state block.State) jsonv.Value {
	properties := jsonv.NewObject()
	for _, pair := range sortedProperties(nil, state) {
		properties.Set(pair[0], pair[1])
	}
	name := state.Block().Name()
	hardness := state.Behavior().DestroyTime
	fluid := name == "water" || name == "lava" || name == "bubble_column"
	boundingBox := "block"
	if state.IsCollisionEmpty() {
		boundingBox = "empty"
	}
	return jsonv.Obj(
		"name", name,
		"stateId", jsonv.Uint(uint64(state)),
		"position", blockPosJSON(pos),
		"properties", properties,
		"boundingBox", boundingBox,
		"fullCube", state.IsCollisionFull(),
		"hardness", f32JSON(hardness),
		"diggable", hardness >= 0 && !fluid && !state.IsAir(),
		"needsTool", state.Flags().Has(block.FlagRequiresCorrectToolForDrops),
		"liquid", fluid,
		"air", state.IsAir(),
	)
}

func TestBlockJSONTextMatchesTheValues(t *testing.T) {
	random := rand.New(rand.NewPCG(8, 2))
	for state := range block.State(block.StateCount) {
		pos := core.BlockPos{X: random.Int32(), Y: -random.Int32N(64), Z: random.Int32() - math.MaxInt32}
		want := jsonv.Marshal(blockValues(pos, state))
		if got := string(BlockJSON(pos, state)); got != want {
			t.Fatalf("state %d:\n got %s\nwant %s", state, got, want)
		}
	}
}
