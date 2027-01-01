package bedrock

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"maps"
	"math"
	"strings"
	"sync"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Events of the world that a client shows by itself: weather, blocks that
// break, and puffs of particles. The particles here are this project's own, as
// it has no copy of the game's.

var levelEventNames = map[int32]string{
	packet.LevelEventParticlesShoot: "shoot", packet.LevelEventParticlesDestroyBlock: "destroy_block", packet.LevelEventParticlesPotionSplash: "potion_splash",
	packet.LevelEventParticlesEyeOfEnderDeath: "eye_of_ender_death", packet.LevelEventParticlesMobBlockSpawn: "mob_block_spawn", packet.LevelEventParticleCropGrowth: "crop_growth",
	packet.LevelEventParticleDeathSmoke: "death_smoke", packet.LevelEventParticleDenyBlock: "deny_block", packet.LevelEventParticlesCritical: "critical",
	packet.LevelEventParticlesTeleport: "teleport", packet.LevelEventParticlesCrackBlock: "crack_block", packet.LevelEventParticlesBubble: "bubble",
	packet.LevelEventParticlesEvaporate: "evaporate", packet.LevelEventParticlesDestroyArmorStand: "destroy_armor_stand",
	packet.LevelEventParticlesEvaporateWater: "evaporate_water", packet.LevelEventParticlesDestroyBlockNoSound: "destroy_block_no_sound",
	packet.LevelEventParticlesExplosion: "explosion", packet.LevelEventParticlesBlockExplosion: "block_explosion", packet.LevelEventParticlesFizzEffect: "fizz",
	packet.LevelEventWaxOn: "wax_on", packet.LevelEventWaxOff: "wax_off", packet.LevelEventScrape: "scrape", packet.LevelEventParticlesElectricSpark: "electric_spark",
	packet.LevelEventSonicExplosion: "sonic_explosion", packet.LevelEventStartRaining: "start_raining", packet.LevelEventStartThunderstorm: "start_thunderstorm",
	packet.LevelEventStopRaining: "stop_raining", packet.LevelEventStopThunderstorm: "stop_thunderstorm", packet.LevelEventStartBlockCracking: "start_block_cracking",
	packet.LevelEventStopBlockCracking: "stop_block_cracking", packet.LevelEventUpdateBlockCracking: "update_block_cracking",
	packet.LevelEventSimTimeStep: "sim_time_step", packet.LevelEventSimTimeScale: "sim_time_scale", packet.LevelEventGlobalPause: "global_pause",
	packet.LevelEventAllPlayersSleeping: "all_players_sleeping", packet.LevelEventSleepingPlayers: "sleeping_players", packet.LevelEventJumpPrevented: "jump_prevented",
	packet.LevelEventParticlesWindExplosion: "wind_explosion", packet.LevelEventParticlesBreezeWindExplosion: "breeze_wind_explosion",
	packet.LevelEventParticlesKnockbackRoar: "knockback_roar", packet.LevelEventParticleSmashAttackGroundDust: "smash_ground_dust",
	packet.LevelEventQueueCustomMusic: "queue_custom_music", packet.LevelEventPlayCustomMusic: "play_custom_music", packet.LevelEventStopCustomMusic: "stop_custom_music",
	packet.LevelEventSetMusicVolume: "set_music_volume"}

// Which puff stands for an event of the game.
var levelEventBursts = map[string]string{"shoot": "smoke", "potion_splash": "magic", "eye_of_ender_death": "portal", "mob_block_spawn": "flame", "crop_growth": "happy",
	"death_smoke": "smoke", "deny_block": "smoke", "critical": "critical_hit", "teleport": "portal", "bubble": "bubble", "evaporate": "smoke", "evaporate_water": "smoke",
	"destroy_armor_stand": "smoke", "explosion": "explosion", "block_explosion": "explosion", "fizz": "smoke", "wax_on": "wax", "wax_off": "wax", "scrape": "wax",
	"electric_spark": "critical_hit", "sonic_explosion": "explosion", "wind_explosion": "explosion", "breeze_wind_explosion": "explosion", "knockback_roar": "explosion",
	"smash_ground_dust": "smoke"}

const recentEvents = 32

func (s *session) levelEvent(kind int32, at vec, data int32) {
	name := levelEventNames[kind]
	if name == "" {
		name = fmt.Sprintf("event_%d", kind)
	}
	if len(s.worldEvents) == recentEvents {
		s.worldEvents = s.worldEvents[1:]
	}
	s.worldEvents = append(s.worldEvents, object{"event": name, "id": kind, "position": at, "data": data, "tick": s.tick})
	block := protocol.BlockPos{int32(floor(at[0])), int32(floor(at[1])), int32(floor(at[2]))}
	switch kind {
	case packet.LevelEventStartRaining:
		s.weather(true, true, data)
	case packet.LevelEventStopRaining:
		s.weather(true, false, 0)
	case packet.LevelEventStartThunderstorm:
		s.weather(false, true, data)
	case packet.LevelEventStopThunderstorm:
		s.weather(false, false, 0)
	case packet.LevelEventStartBlockCracking, packet.LevelEventUpdateBlockCracking:
		s.startCrack(block, data)
	case packet.LevelEventStopBlockCracking:
		delete(s.screen.cracks, block)
	case packet.LevelEventParticlesDestroyBlock, packet.LevelEventParticlesDestroyBlockNoSound:
		s.debris(block, uint32(data), 24)
	case packet.LevelEventParticlesCrackBlock, packet.LevelEventParticlesCrackBlockDown, packet.LevelEventParticlesCrackBlockUp, packet.LevelEventParticlesCrackBlockNorth,
		packet.LevelEventParticlesCrackBlockSouth, packet.LevelEventParticlesCrackBlockWest, packet.LevelEventParticlesCrackBlockEast:
		s.debris(block, uint32(data)&0xffffff, 3)
	default:
		if burst := levelEventBursts[name]; burst != "" {
			color := uint32(0)
			if name == "potion_splash" {
				color = uint32(data)
			}
			s.burst(burst, at, color)
		} else if kind&packet.LevelEventParticleLegacyEvent != 0 {
			// Particles of the game by number.
			s.burst(legacyParticle(kind&^packet.LevelEventParticleLegacyEvent), at, uint32(data))
		}
	}
}

func legacyParticle(kind int32) string {
	switch kind {
	case packet.ParticleTypeHeart:
		return "heart"
	case packet.ParticleTypeFlame, packet.ParticleTypeMobFlame, packet.ParticleTypeLava:
		return "flame"
	case packet.ParticleTypeCrit:
		return "critical_hit"
	case packet.ParticleTypePortal, packet.ParticleTypeMobPortal:
		return "portal"
	case packet.ParticleTypeExplode, packet.ParticleTypeLargeExplode, packet.ParticleTypeHugeExplosion:
		return "explosion"
	case packet.ParticleTypeBubble, packet.ParticleTypeBubbleManual, packet.ParticleTypeWaterSplash, packet.ParticleTypeWaterWake:
		return "bubble"
	case packet.ParticleTypeMobSpell, packet.ParticleTypeMobSpellAmbient, packet.ParticleTypeRedDust:
		return "magic"
	}
	return "smoke"
}

func (s *session) genericEvent(p *packet.LevelEventGeneric) {
	// The tags come without the compound around them.
	data := append([]byte{10, 0}, p.SerialisedEventData...)
	m, err := decodeNBT(bytes.NewBuffer(append(data, 0)))
	if err != nil {
		s.problem("LevelEventGeneric %d: %v", p.EventID, err)
	}
	at := vec{float32(nbtFloat(m["originX"], 0)), float32(nbtFloat(m["originY"], 0)), float32(nbtFloat(m["originZ"], 0))}
	s.levelEvent(p.EventID, finiteVec(at), 0)
	s.worldEvents[len(s.worldEvents)-1]["fields"] = plainNBT(m)
}

// A crack grows over a block until it stops or breaks.
type crack struct {
	since uint64
	ticks float64
	base  float64
}

func (s *session) startCrack(at protocol.BlockPos, data int32) {
	x := &s.screen
	if x.cracks == nil {
		x.cracks = map[protocol.BlockPos]*crack{}
	}
	if data <= 0 || len(x.cracks) >= 1024 && x.cracks[at] == nil {
		return
	}
	// The value is a tick's share of the work, out of 65535.
	c := &crack{since: s.tick, ticks: 65535 / float64(data)}
	if old := x.cracks[at]; old != nil {
		c.base = old.progress(s.tick)
	}
	x.cracks[at] = c
}

func (c *crack) progress(tick uint64) float64 {
	return min(1, c.base+float64(tick-c.since)/max(1, c.ticks))
}

func (s *session) stepCracks() {
	for at, c := range s.screen.cracks {
		if s.tick-c.since > 1200 || s.block(int(at[0]), int(at[1]), int(at[2])) == 0 {
			delete(s.screen.cracks, at)
		}
	}
}

// debris are pieces of a block that fly from where it was.
func (s *session) debris(at protocol.BlockPos, state uint32, count int) {
	id := s.material(state)
	if id == 0 {
		return
	}
	color := [3]float32{.55, .55, .55}
	if m := s.model(id); len(m.boxes) > 0 {
		color = m.boxes[0].faces[sideNorth].average()
	} else if len(m.quads) > 0 {
		color = m.quads[0].face.average()
	}
	s.burstWith("debris", blockCenter(at), map[string]value{"r": num(float64(color[0])), "g": num(float64(color[1])), "b": num(float64(color[2])), "count": num(float64(count))})
}

func (f *facePaint) average() [3]float32 {
	c := f.color
	if f.tex != nil {
		last := f.tex.levels[len(f.tex.levels)-1]
		for k := range 3 {
			c[k] *= float32(last.Pix[k]) / 255
		}
	}
	return c
}

const burstPrefix = "azaleajs:burst_"

func (s *session) burst(kind string, at vec, color uint32) {
	vars := map[string]value{}
	if color != 0 {
		c := rgb(color)
		vars["r"], vars["g"], vars["b"] = num(float64(c[0])), num(float64(c[1])), num(float64(c[2]))
	}
	s.burstWith(kind, at, vars)
}

func (s *session) burstWith(kind string, at vec, vars map[string]value) {
	s.emitWith(burstPrefix+kind, at, func(e *emitter) { maps.Copy(e.vars, vars) })
}

// builtinEffects are the puffs above, written in the packs' own format.
var builtinEffects = sync.OnceValue(func() map[string]*effect {
	type burst struct {
		sprite       string
		count, life  string
		size, speed  string
		gravity      float64
		radius       float64
		color        string
		add          bool
		shape, curve string
	}
	out := map[string]*effect{}
	for name, b := range map[string]burst{
		"heart":              {"heart", "7", "1", "0.15", "0.6", 1, .5, `[1, 1, 1, 1]`, false, "sphere", ""},
		"smoke":              {"puff", "12", "math.random(0.5, 1.1)", "0.14 * (1 - variable.particle_age / variable.particle_lifetime * 0.6)", "0.5", .8, .4, `[0.45, 0.45, 0.47, 0.8]`, false, "sphere", ""},
		"happy":              {"spark", "10", "1", "0.1", "0.2", 0, .7, `[0.3, 0.95, 0.35, 1]`, false, "sphere", ""},
		"angry":              {"cross", "5", "1", "0.16", "0.3", 1, .4, `[0.55, 0.3, 0.25, 1]`, false, "sphere", ""},
		"magic":              {"ring", "16", "1", "0.1", "0.6", 1.5, .5, `[variable.r ?? 0.7, variable.g ?? 0.35, variable.b ?? 0.95, 0.9]`, false, "sphere", ""},
		"portal":             {"puff", "24", "1", "0.08", "1", 0, .8, `[0.65, 0.25, 0.9, 1]`, true, "sphere", ""},
		"flame":              {"puff", "10", "0.8", "0.12 * (1 - variable.particle_age)", "0.3", 1, .4, `[1, 0.65, 0.2, 1]`, true, "sphere", ""},
		"bubble":             {"ring", "8", "0.8", "0.07", "0.4", 1.2, .3, `[0.7, 0.85, 1, 0.9]`, false, "sphere", ""},
		"wax":                {"spark", "12", "0.7", "0.08", "0.5", 0, .7, `[1, 0.8, 0.35, 1]`, false, "sphere", ""},
		"critical_hit":       {"spark", "14", "0.5", "0.08", "3", -4, .2, `[1, 0.95, 0.75, 1]`, false, "sphere", ""},
		"magic_critical_hit": {"spark", "14", "0.5", "0.08", "3", -4, .2, `[0.45, 0.9, 1, 1]`, false, "sphere", ""},
		"explosion":          {"puff", "40", "math.random(0.4, 0.9)", "0.5 * (0.4 + variable.particle_age)", "5", 0, .5, `[0.85, 0.85, 0.85, 0.7]`, false, "sphere", ""},
		"firework":           {"spark", "60", "1.2", "0.1", "5", -3, .1, `[math.random(0.5, 1), math.random(0.4, 1), math.random(0.4, 1), 1]`, true, "sphere", ""},
		"totem":              {"spark", "60", "1.5", "0.1", "4", -5, .5, `[0.75, 0.95, 0.25, 1]`, false, "sphere", ""},
		"debris":             {"square", "variable.count", "math.random(0.3, 0.9)", "math.random(0.04, 0.09)", "1.6", -9.8, .45, `[variable.r, variable.g, variable.b, 1]`, false, "sphere", ""},
	} {
		material := "particles_blend"
		if b.add {
			material = "particles_add"
		}
		// The size is drawn once, as a random number would change every tick.
		file := fmt.Sprintf(`{"format_version": "1.10.0", "particle_effect": {
			"description": {"identifier": %q, "basic_render_parameters": {"material": %q, "texture": %q}},
			"components": {
				"minecraft:emitter_lifetime_once": {"active_time": 0.05},
				"minecraft:emitter_rate_instant": {"num_particles": %q},
				"minecraft:emitter_shape_sphere": {"radius": %v},
				"minecraft:particle_initial_speed": %q,
				"minecraft:particle_lifetime_expression": {"max_lifetime": %q},
				"minecraft:particle_motion_dynamic": {"linear_acceleration": [0, %v, 0], "linear_drag_coefficient": 1.5},
				"minecraft:particle_appearance_billboard": {"size": [%q, %q], "facing_camera_mode": "lookat_xyz"},
				"minecraft:particle_appearance_tinting": {"color": %s}}}}`,
			burstPrefix+name, material, spritePrefix+b.sprite, b.count, b.radius, b.speed, b.life, b.gravity, b.size, b.size, quoteList(b.color))
		id, e, err := parseEffect([]byte(file))
		if err != nil {
			panic(name + ": " + err.Error())
		}
		out[id] = e
	}
	return out
})

// quoteList turns the expressions of a list into JSON strings.
func quoteList(list string) string {
	depth, start := 0, 1
	var parts []string
	for i := 1; i < len(list); i++ {
		switch c := list[i]; {
		case c == '(':
			depth++
		case c == ')':
			depth--
		case depth == 0 && (c == ',' || c == ']'):
			text, _ := json.Marshal(strings.TrimSpace(list[start:i]))
			parts = append(parts, string(text))
			start = i + 1
		}
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

const spritePrefix = "azaleajs/"

// sprites are the pictures of the puffs, drawn from formulas.
var sprites = sync.OnceValue(func() map[string]*image.NRGBA {
	draw := func(size int, at func(x, y float64) float64) *image.NRGBA {
		im := image.NewNRGBA(image.Rect(0, 0, size, size))
		for y := range size {
			for x := range size {
				a := at((float64(x)+.5)/float64(size)*2-1, (float64(y)+.5)/float64(size)*2-1)
				o := im.PixOffset(x, y)
				im.Pix[o], im.Pix[o+1], im.Pix[o+2], im.Pix[o+3] = 255, 255, 255, channel(a*255)
			}
		}
		return im
	}
	out := map[string]*image.NRGBA{
		"puff":   draw(16, func(x, y float64) float64 { return 1.6 * (1 - math.Hypot(x, y)) }),
		"square": draw(2, func(x, y float64) float64 { return 1 }),
		"ring":   draw(16, func(x, y float64) float64 { return 1 - math.Abs(math.Hypot(x, y)-.65)*5 }),
		"spark":  draw(15, func(x, y float64) float64 { return 1.3 - 9*math.Abs(x*y) - math.Hypot(x, y) }),
		"cross": draw(15, func(x, y float64) float64 {
			return boolFloat(math.Abs(math.Abs(x)-math.Abs(y)) < .28 && math.Hypot(x, y) < 1)
		}),
		"heart": draw(16, func(x, y float64) float64 {
			y = -y*1.15 + .15
			f := x*x + y*y - .55
			return boolFloat(f*f*f-x*x*y*y*y*1.6 < 0)
		}),
	}
	heart := out["heart"]
	for o := 0; o < len(heart.Pix); o += 4 {
		heart.Pix[o], heart.Pix[o+1], heart.Pix[o+2] = 226, 38, 54
	}
	return out
})

func (s *session) addOrb(p *packet.SpawnExperienceOrb) {
	s.burst("happy", finiteVec(p.Position), 0)
}
