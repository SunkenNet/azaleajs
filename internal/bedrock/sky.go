package bedrock

import (
	"encoding/json"
	"fmt"
	"image/color"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// What is behind and between the blocks: time, weather, fog, and the values
// that a server sets for them.
type skyState struct {
	known     bool
	time      int32
	clocks    map[uint64]*worldClock
	rain      float32
	thunder   float32
	fogStack  []string
	waterTick uint64
	layers    []*attributeLayer
	graphics  map[string]graphicsOverride
	shifts    map[string]object
}

type worldClock struct {
	Name    string            `json:"name"`
	Time    int32             `json:"time"`
	Paused  bool              `json:"paused"`
	Markers map[string]object `json:"markers"`
	ids     map[uint64]string
}

type graphicsOverride struct {
	Parameter string     `json:"parameter"`
	Biome     string     `json:"biome,omitempty"`
	Player    string     `json:"player,omitempty"`
	Float     *float32   `json:"float,omitempty"`
	Vector    *vec       `json:"vector,omitempty"`
	Keyframes []keyValue `json:"keyframes,omitempty"`
}

type keyValue struct {
	Time  float32 `json:"time"`
	Value vec     `json:"value"`
}

var graphicsParameters = [...]string{"sky_zenith_color", "sky_horizon_color", "horizon_blend_min", "horizon_blend_max", "horizon_blend_start",
	"horizon_blend_mie_start", "rayleigh_strength", "sun_mie_strength", "moon_mie_strength", "sun_glare_shape", "chlorophyll", "cdom",
	"suspended_sediment", "waves_depth", "waves_frequency", "waves_frequency_scaling", "waves_speed", "waves_speed_scaling", "waves_shape",
	"waves_octaves", "waves_mix", "waves_pull", "waves_direction_increment", "midtones_contrast", "highlights_contrast", "shadows_contrast",
	"highlights_gain", "highlights_gamma", "highlights_offset", "highlights_saturation", "midtones_gain", "midtones_gamma", "midtones_offset",
	"midtones_saturation", "shadows_gain", "shadows_gamma", "shadows_offset", "shadows_saturation", "highlights_min", "shadows_max", "temperature",
	"sun_color", "sun_illuminance", "moon_color", "moon_illuminance", "flash_color", "flash_illuminance", "ambient_color", "ambient_illuminance",
	"emissive_desaturation", "sky_intensity", "orbital_offset_degrees"}

// An attribute layer sets environment attributes of a dimension. Layers with a
// higher priority apply on top of lower ones.
type attributeLayer struct {
	Name       string  `json:"name"`
	Dimension  int32   `json:"dimension"`
	Priority   int32   `json:"priority"`
	Weight     float32 `json:"weight"`
	Enabled    bool    `json:"enabled"`
	Paused     bool    `json:"transitions_paused"`
	attributes map[string]protocol.EnvironmentAttributeData
	since      map[string]uint64
}

const (
	viewDistance = 64
	maxLayers    = 256
)

// fogBand is one setting of a fog: where it starts and ends and its colour.
type fogBand struct {
	Start, End float64
	Color      uint32
	// Render measures in shares of the view distance instead of blocks.
	Render   bool
	hasColor bool
	hasRange bool
	water    *waterFog
}

type waterFog struct {
	start                                    fogBand
	minPercent, midSeconds, midPercent, last float64
}

func (b fogBand) blocks() (float64, float64) {
	if b.Render {
		return b.Start * viewDistance, b.End * viewDistance
	}
	return b.Start, b.End
}

// The fog in use: none before near, nothing but fog from far on.
type fogRange struct{ near, far float64 }

func (f fogRange) amount(z float64) float64 {
	if f.far <= f.near {
		if z >= f.far {
			return 1
		}
		return 0
	}
	return max(0, min(1, (z-f.near)/(f.far-f.near)))
}

// skyLook has the colours of a frame's background, as channels from 0 to 255.
type skyLook struct {
	zenith, horizon [3]float64
	fog             fogRange
	// cover is how much of the sky thick fog hides.
	cover        float64
	sun          vec
	day          float64
	stars        float64
	celest       bool
	setting      string
	horizonSharp float64
}

// Without a pack's fog the last fifth of the view distance fades into the sky.
var engineFog = map[string]fogBand{
	"air":             {Start: .8, End: 1, Color: 0xb0d8ff, Render: true, hasColor: true, hasRange: true},
	"weather":         {Start: .23, End: .7, Color: 0x666666, Render: true, hasColor: true, hasRange: true},
	"water":           {Start: 0, End: 60, Color: 0x44aff5, hasColor: true, hasRange: true},
	"lava":            {Start: 0, End: .64, Color: 0x991a00, hasColor: true, hasRange: true},
	"lava_resistance": {Start: 2, End: 4, Color: 0x991a00, hasColor: true, hasRange: true},
	"powder_snow":     {Start: 0, End: 2, Color: 0x9fbbc8, hasColor: true, hasRange: true},
}

const engineZenith = 0x76a4ff

func parseHex(text string) (uint32, bool) {
	digits := strings.TrimPrefix(strings.TrimSpace(text), "#")
	if len(digits) != 6 && len(digits) != 8 {
		return 0, false
	}
	n, err := strconv.ParseUint(digits, 16, 32)
	return uint32(n), err == nil
}

// jsonColor reads a colour that is a hex string or a list of channels up to 255.
func jsonColor(raw json.RawMessage) (uint32, bool) {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		c, ok := parseHex(text)
		return c & 0xffffff, ok
	}
	var list []float64
	if json.Unmarshal(raw, &list) != nil || len(list) < 3 {
		return 0, false
	}
	scale := 1.0
	if list[0] <= 1 && list[1] <= 1 && list[2] <= 1 {
		scale = 255
	}
	return uint32(channel(list[0]*scale))<<16 | uint32(channel(list[1]*scale))<<8 | uint32(channel(list[2]*scale)), true
}

type fogDef map[string]fogBand

func (a *assets) parseFog(data []byte) error {
	type rawBand struct {
		Start      *float64        `json:"fog_start"`
		End        *float64        `json:"fog_end"`
		Color      json.RawMessage `json:"fog_color"`
		Kind       string          `json:"render_distance_type"`
		Transition *struct {
			Init       json.RawMessage `json:"init_fog"`
			MinPercent float64         `json:"min_percent"`
			MidSeconds float64         `json:"mid_seconds"`
			MidPercent float64         `json:"mid_percent"`
			MaxSeconds float64         `json:"max_seconds"`
		} `json:"transition_fog"`
	}
	var file struct {
		Fog *struct {
			Description struct{ Identifier string }
			Distance    map[string]json.RawMessage
		} `json:"minecraft:fog_settings"`
	}
	if err := decodeJSON(data, &file); err != nil {
		return err
	}
	if file.Fog == nil {
		return nil
	}
	id := strings.ToLower(file.Fog.Description.Identifier)
	if id == "" {
		return fmt.Errorf("fog without an identifier")
	}
	var read func(raw json.RawMessage) (fogBand, error)
	read = func(raw json.RawMessage) (fogBand, error) {
		var r rawBand
		if err := json.Unmarshal(raw, &r); err != nil {
			return fogBand{}, err
		}
		b := fogBand{Render: r.Kind == "render"}
		if r.Kind != "" && r.Kind != "render" && r.Kind != "fixed" {
			return b, fmt.Errorf("unknown render_distance_type %q", r.Kind)
		}
		if r.Start != nil && r.End != nil {
			b.Start, b.End, b.hasRange = finite(*r.Start), finite(*r.End), true
		}
		if len(r.Color) > 0 {
			if b.Color, b.hasColor = jsonColor(r.Color); !b.hasColor {
				return b, fmt.Errorf("bad fog_color %s", clip(string(r.Color), 64))
			}
		}
		if t := r.Transition; t != nil && len(t.Init) > 0 {
			start, err := read(t.Init)
			if err != nil {
				return b, err
			}
			start.water = nil
			b.water = &waterFog{start, t.MinPercent, t.MidSeconds, t.MidPercent, t.MaxSeconds}
		}
		return b, nil
	}
	def := fogDef{}
	for setting, raw := range file.Fog.Distance {
		b, err := read(raw)
		if err != nil {
			return fmt.Errorf("%s %s: %w", id, setting, err)
		}
		def[setting] = b
	}
	a.fogs[id] = def
	return nil
}

// What a pack says of a biome's looks.
type biomeLook struct {
	sky, water, grass, foliage   *uint32
	birch, evergreen, dryFoliage *uint32
	fog                          string
}

func (a *assets) biomeLook(name string) *biomeLook {
	name = shortName(name)
	b := a.biomes[name]
	if b == nil {
		b = &biomeLook{}
		a.biomes[name] = b
	}
	return b
}

// Biomes are in files of their own, or together in the older biomes_client.json.
func (a *assets) parseClientBiome(data []byte) error {
	var file struct {
		Biome *struct {
			Description struct{ Identifier string }
			Components  map[string]map[string]json.RawMessage
		} `json:"minecraft:client_biome"`
	}
	if err := decodeJSON(data, &file); err != nil {
		return err
	}
	if file.Biome == nil {
		return nil
	}
	b := a.biomeLook(file.Biome.Description.Identifier)
	c := file.Biome.Components
	set := func(dst **uint32, raw json.RawMessage) {
		if v, ok := jsonColor(raw); ok {
			*dst = &v
		}
	}
	set(&b.sky, c["minecraft:sky_color"]["sky_color"])
	set(&b.water, c["minecraft:water_appearance"]["surface_color"])
	set(&b.grass, c["minecraft:grass_appearance"]["color"])
	foliage := c["minecraft:foliage_appearance"]
	set(&b.foliage, foliage["color"])
	set(&b.birch, foliage["birch_color"])
	set(&b.evergreen, foliage["evergreen_color"])
	set(&b.dryFoliage, foliage["dry_color"])
	var fog string
	if json.Unmarshal(c["minecraft:fog_appearance"]["fog_identifier"], &fog) == nil && fog != "" {
		b.fog = strings.ToLower(fog)
	}
	return nil
}

func (a *assets) parseBiomes(data []byte) error {
	var file struct {
		Biomes map[string]map[string]json.RawMessage
	}
	if err := decodeJSON(data, &file); err != nil {
		return err
	}
	for name, def := range file.Biomes {
		b := a.biomeLook(name)
		var fog string
		if json.Unmarshal(def["fog_identifier"], &fog) == nil && fog != "" {
			b.fog = strings.ToLower(fog)
		}
		if c, ok := jsonColor(def["water_surface_color"]); ok {
			b.water = &c
		}
		if c, ok := jsonColor(def["sky_color"]); ok {
			b.sky = &c
		}
	}
	return nil
}

// biomeHere is the biome at the camera.
func (s *session) biomeHere() (string, *biomeLook) {
	eye, _, _ := s.eye()
	id := s.biomeAt(floor(eye[0]), floor(eye[1]), floor(eye[2]))
	if id < 0 {
		return "", nil
	}
	name := shortName(biomeName(id, s.registry.biomes))
	if s.assets == nil {
		return name, nil
	}
	return name, s.assets.biomes[name]
}

// biomeColor is the colour a pack or the server gives to what is tinted.
func (s *session) biomeColor(method string) (uint32, bool) {
	_, look := s.biomeHere()
	if look == nil {
		return 0, false
	}
	set := map[string]*uint32{"grass": look.grass, "default_foliage": look.foliage, "birch_foliage": look.birch,
		"evergreen_foliage": look.evergreen, "dry_foliage": look.dryFoliage, "water": look.water}[method]
	if set == nil {
		return 0, false
	}
	return *set, true
}

// fogSetting looks through the fog stack for a setting: what the server set,
// then the biome, then the packs' default, then the engine's.
func (s *session) fogSetting(setting string) (fogBand, string) {
	var out fogBand
	source := "engine"
	use := func(id, from string) {
		if s.assets == nil || id == "" {
			return
		}
		b, ok := s.assets.fogs[strings.ToLower(id)][setting]
		if !ok {
			return
		}
		if !out.hasRange && b.hasRange {
			out.Start, out.End, out.Render, out.hasRange, out.water = b.Start, b.End, b.Render, true, b.water
			source = from
		}
		if !out.hasColor && b.hasColor {
			out.Color, out.hasColor = b.Color, true
			if source == "engine" {
				source = from
			}
		}
	}
	for _, id := range s.sky.fogStack {
		use(id, id)
	}
	if _, look := s.biomeHere(); look != nil {
		use(look.fog, look.fog)
	}
	if s.assets != nil {
		if look := s.assets.biomes["default"]; look != nil {
			use(look.fog, look.fog)
		}
	}
	engine := engineFog[setting]
	if !out.hasRange {
		out.Start, out.End, out.Render = engine.Start, engine.End, engine.Render
	}
	if !out.hasColor {
		out.Color = engine.Color
	}
	return out, source
}

// dayTime is the time of day in ticks. A session that was told none, such as a
// replay, has noon.
func (s *session) timeOfDay() int32 {
	if !s.sky.known {
		return 6000
	}
	return ((s.sky.time % 24000) + 24000) % 24000
}

// sunAngle is the turn of the sky from noon, as a share of a full turn.
func sunAngle(time int32) float64 {
	d := math.Mod(float64(time)/24000+.75, 1)
	e := .5 - math.Cos(d*math.Pi)/2
	return d + (e-d)/3
}

func daylight(angle float64) float64 { return max(0, min(1, math.Cos(angle*2*math.Pi)*2+.5)) }

func (s *session) lightingNow(eye vec) *lighting {
	l := &lighting{light: s.lightAround(eye), tint: [3]float64{1, 1, 1}}
	day := daylight(sunAngle(s.timeOfDay()))
	switch s.data.Dimension {
	case 1:
		l.dark = 8
	case 2:
		l.dark = 6
	default:
		day = 1 - (1-day)*1
		day *= 1 - float64(s.sky.rain)*5/16
		day *= 1 - float64(s.sky.thunder)*5/16
		l.dark = uint8((1 - day) * 11)
	}
	l.night = s.own != nil && s.seesEffects() && s.own.effect(packet.EffectNightVision, s.tick) != nil
	return l
}

// seesEffects tells whether the view shows what the player's effects do to it.
// A camera away from the player does only when its preset says so.
func (s *session) seesEffects() bool {
	if s.freeCamera == nil {
		return true
	}
	switch s.rig.kind {
	case "minecraft:first_person", "minecraft:third_person", "minecraft:third_person_front":
		return true
	}
	return s.rig.preset != "" && s.rig.look.effects
}

func mixRGB(a, b [3]float64, t float64) [3]float64 {
	for k := range a {
		a[k] += (b[k] - a[k]) * t
	}
	return a
}

func toRGB(c uint32) [3]float64 {
	return [3]float64{float64(c >> 16 & 255), float64(c >> 8 & 255), float64(c & 255)}
}

// skyNow works out the background of a frame.
func (s *session) skyNow(eye vec, bright float64) *skyLook {
	setting := "air"
	switch liquid := s.liquidAt(floor(eye[0]), floor(eye[1]), floor(eye[2])); {
	case liquid == "water":
		setting = "water"
	case liquid == "lava":
		setting = "lava"
		if s.own != nil && s.own.effect(packet.EffectFireResistance, s.tick) != nil {
			setting = "lava_resistance"
		}
	case s.names[s.block(floor(eye[0]), floor(eye[1]), floor(eye[2]))] == "powder_snow":
		setting = "powder_snow"
	case s.data.Dimension == 0 && s.sky.rain > 0:
		setting = "weather"
	}
	band, source := s.fogSetting(setting)
	if setting == "weather" {
		// The weather comes and goes with the strength of the rain.
		air, _ := s.fogSetting("air")
		band = mixBand(air, band, float64(s.sky.rain))
	}
	if setting == "water" && band.water != nil {
		band = band.water.now(band, float64(s.tick-s.sky.waterTick)*tickSeconds)
	}
	look := &skyLook{setting: source + " " + setting, horizonSharp: 12}
	near, far := band.blocks()
	look.fog = fogRange{near, far}
	angle := sunAngle(s.timeOfDay())
	look.day = daylight(angle)
	zenith, horizon := toRGB(engineZenith), toRGB(band.Color)
	if name, b := s.biomeHere(); b != nil && b.sky != nil {
		zenith = toRGB(*b.sky)
	} else if name == "" && s.data.Dimension == 1 {
		zenith = horizon
	}
	switch s.data.Dimension {
	case 0:
		look.celest = s.sky.known && (setting == "air" || setting == "weather")
		look.sun = vec{float32(-math.Sin(angle * 2 * math.Pi)), float32(math.Cos(angle * 2 * math.Pi)), 0}
		dim := look.day * (1 - .6*float64(s.sky.thunder))
		look.stars = (1 - look.day) * (1 - float64(s.sky.rain))
		if setting == "air" || setting == "weather" {
			grey := [3]float64{100, 104, 112}
			zenith = mixRGB(zenith, grey, float64(s.sky.rain)*.75)
			zenith = mixRGB([3]float64{6, 8, 18}, zenith, dim)
			horizon = mixRGB([3]float64{14, 17, 30}, horizon, .06+.94*dim)
			// The horizon glows while the sun is near it.
			if glow := 1 - math.Abs(math.Cos(angle*2*math.Pi))/.4; glow > 0 && look.day < 1 {
				horizon = mixRGB(horizon, [3]float64{226, 120, 62}, glow*.45*(1-float64(s.sky.rain)))
			}
		}
	case 1:
		if source == "engine" {
			zenith, horizon = [3]float64{51, 8, 8}, [3]float64{51, 8, 8}
		}
	case 2:
		if source == "engine" {
			zenith, horizon = [3]float64{12, 10, 18}, [3]float64{20, 17, 28}
		}
	}
	s.applyAttributes(look, &zenith, &horizon)
	if own := s.own; own != nil && s.seesEffects() {
		if own.effect(packet.EffectBlindness, s.tick) != nil {
			look.fog, zenith, horizon = fogRange{1, 5}, [3]float64{}, [3]float64{}
		} else if own.effect(34, s.tick) != nil {
			look.fog, zenith, horizon = fogRange{11, 15}, [3]float64{}, [3]float64{}
		}
	}
	for k := range 3 {
		look.zenith[k], look.horizon[k] = zenith[k]*bright, horizon[k]*bright
	}
	look.cover = max(0, min(1, (viewDistance-look.fog.far)/(viewDistance/2)))
	return look
}

func mixBand(a, b fogBand, t float64) fogBand {
	t = max(0, min(1, t))
	a0, a1 := a.blocks()
	b0, b1 := b.blocks()
	ca, cb := toRGB(a.Color), toRGB(b.Color)
	c := mixRGB(ca, cb, t)
	return fogBand{Start: a0 + (b0-a0)*t, End: a1 + (b1-a1)*t, Color: uint32(c[0])<<16 | uint32(c[1])<<8 | uint32(c[2]), hasColor: true, hasRange: true}
}

// now is the fog some seconds after the camera went into water.
func (w *waterFog) now(to fogBand, seconds float64) fogBand {
	progress := 1.0
	switch {
	case seconds < w.midSeconds:
		progress = w.minPercent + (w.midPercent-w.minPercent)*seconds/w.midSeconds
	case seconds < w.last:
		progress = w.midPercent + (1-w.midPercent)*(seconds-w.midSeconds)/max(.001, w.last-w.midSeconds)
	}
	return mixBand(w.start, to, progress)
}

// at is the background along a ray: haze at the horizon, clear above.
func (k *skyLook) at(ray vec) [3]float64 {
	slope := math.Max(0, float64(ray[1]/ray.Len()))
	// A smooth falloff keeps the upper sky from darkening linearly to the zenith.
	haze := 1 / (1 + k.horizonSharp*slope*slope)
	return mixRGB(mixRGB(k.zenith, k.horizon, haze), k.horizon, k.cover)
}

// starCells is how many stars would fit side by side in one radian.
const starCells = 180

// celestial adds the sun, the moon and stars to the background along a ray.
func (k *skyLook) celestial(ray vec, c [3]float64) [3]float64 {
	if !k.celest || k.cover >= 1 || ray[1] < 0 {
		return c
	}
	d := ray.Normalize()
	show := 1 - k.cover
	disc := func(toward vec, size float32) bool {
		if d.Dot(toward) <= 0 {
			return false
		}
		q := d.Mul(1 / d.Dot(toward)).Sub(toward)
		// Both are squares whose sides follow their way across the sky.
		across := vec{0, 0, 1}
		along := toward.Cross(across)
		a, b := q.Dot(across), q.Dot(along)
		return max(a, -a) < size && max(b, -b) < size
	}
	if disc(k.sun, .11) {
		return mixRGB(c, [3]float64{255, 244, 200}, show*max(.2, 1-float64(k.fogged())))
	}
	if disc(k.sun.Mul(-1), .075) {
		return mixRGB(c, [3]float64{214, 220, 232}, show*(1-k.day))
	}
	if k.stars > 0 {
		// A star is a cell of a grid on the turning sky, with fewer cells in
		// the rings near its poles.
		angle := math.Atan2(float64(d[0]), float64(d[1])) - math.Atan2(float64(k.sun[0]), float64(k.sun[1]))
		v := int(math.Floor(math.Asin(max(-1, min(1, float64(d[2])))) * starCells))
		u := int(math.Floor((angle + 4*math.Pi) * starCells * math.Cos((float64(v)+.5)/starCells)))
		h := uint32(u*73856093 ^ v*19349663)
		h = (h ^ h>>13) * 1274126177
		if h>>16&1023 < 2 {
			return mixRGB(c, [3]float64{230, 234, 255}, show*k.stars*.8)
		}
	}
	return c
}

func (k *skyLook) fogged() float64 { return k.cover }

// The environment attributes that this client draws, by the end of their name.
func (s *session) applyAttributes(look *skyLook, zenith, horizon *[3]float64) {
	set := s.attributesNow()
	paint := func(dst *[3]float64, names ...string) {
		for _, name := range names {
			if v, ok := set[name]; ok && v.Type == protocol.AttributeDataTypeColour {
				*dst = [3]float64{float64(v.ColourValue.R), float64(v.ColourValue.G), float64(v.ColourValue.B)}
			}
		}
	}
	number := func(names ...string) (float64, bool) {
		for _, name := range names {
			if v, ok := set[name]; ok && v.Type == protocol.AttributeDataTypeFloat {
				return finite(float64(v.FloatValue)), true
			}
		}
		return 0, false
	}
	paint(zenith, "sky_color", "visual/sky_color", "sky_zenith_color")
	paint(horizon, "fog_color", "visual/fog_color", "sky_horizon_color")
	if v, ok := number("fog_start_distance", "visual/fog_start_distance", "fog_start"); ok {
		look.fog.near = v
	}
	if v, ok := number("fog_end_distance", "visual/fog_end_distance", "fog_end"); ok {
		look.fog.far = v
	}
	if v, ok := number("star_brightness", "visual/star_brightness"); ok {
		look.stars = max(0, min(1, v))
	}
	for _, g := range s.sky.graphics {
		if !s.graphicsApply(g) {
			continue
		}
		v, ok := g.value(float64(s.timeOfDay()) / 24000)
		if !ok {
			continue
		}
		if v[0] <= 1 && v[1] <= 1 && v[2] <= 1 {
			v = [3]float64{v[0] * 255, v[1] * 255, v[2] * 255}
		}
		switch g.Parameter {
		case "sky_zenith_color":
			*zenith = v
		case "sky_horizon_color":
			*horizon = v
		}
	}
}

func (s *session) graphicsApply(g graphicsOverride) bool {
	if g.Biome == "" {
		return true
	}
	name, _ := s.biomeHere()
	return shortName(g.Biome) == name
}

// value is the parameter at a time of day from 0 to 1.
func (g graphicsOverride) value(day float64) ([3]float64, bool) {
	to := func(v vec) [3]float64 { return [3]float64{float64(v[0]), float64(v[1]), float64(v[2])} }
	if g.Vector != nil {
		return to(*g.Vector), true
	}
	if len(g.Keyframes) == 0 {
		return [3]float64{}, false
	}
	k := g.Keyframes
	for i := 1; i < len(k); i++ {
		if day <= float64(k[i].Time) {
			t := (day - float64(k[i-1].Time)) / max(1e-6, float64(k[i].Time-k[i-1].Time))
			return mixRGB(to(k[i-1].Value), to(k[i].Value), max(0, min(1, t))), true
		}
	}
	return to(k[len(k)-1].Value), true
}

func (s *session) sortedLayers() []*attributeLayer {
	out := slices.Clone(s.sky.layers)
	slices.SortStableFunc(out, func(a, b *attributeLayer) int { return int(a.Priority) - int(b.Priority) })
	return out
}

func attributeKey(name string) string { return shortName(clip(name, 256)) }

// attributesNow are the environment's attributes after every layer.
func (s *session) attributesNow() map[string]protocol.AttributeData {
	out := map[string]protocol.AttributeData{}
	for _, l := range s.sortedLayers() {
		if !l.Enabled || l.Dimension != s.data.Dimension {
			continue
		}
		for name, a := range l.attributes {
			v := a.Attribute
			if a.PayloadType != protocol.EnvironmentAttributePayloadTypeConstant {
				v = l.transition(name, a, s.tick)
			}
			key := attributeKey(name)
			old, has := out[key]
			out[key] = applyAttribute(old, v, has, float64(l.Weight))
		}
	}
	return out
}

func (l *attributeLayer) transition(name string, a protocol.EnvironmentAttributeData, tick uint64) protocol.AttributeData {
	total, current, ease := a.TransitionSettings.TotalTransitionTicks, a.TransitionSettings.CurrentTransitionTicks, a.TransitionSettings.EaseType
	if a.PayloadType == protocol.EnvironmentAttributePayloadTypeNoiseTransition {
		n := a.NoiseTransitionSettings
		total, current, ease = n.TotalTransitionTicks, n.CurrentTransitionTicks, n.EaseType
	}
	t := 1.0
	if total > 0 {
		passed := float64(current)
		if !l.Paused {
			passed += float64(tick - l.since[name])
		}
		t = easing(ease, max(0, min(1, passed/float64(total))))
	}
	return mixAttribute(a.FromAttribute, a.ToAttribute, t)
}

func mixAttribute(a, b protocol.AttributeData, t float64) protocol.AttributeData {
	if a.Type != b.Type {
		return b
	}
	switch b.Type {
	case protocol.AttributeDataTypeFloat:
		b.FloatValue = float32(float64(a.FloatValue) + float64(b.FloatValue-a.FloatValue)*t)
	case protocol.AttributeDataTypeColour:
		f := func(x, y uint8) uint8 { return channel(float64(x) + (float64(y)-float64(x))*t) }
		b.ColourValue = color.RGBA{R: f(a.ColourValue.R, b.ColourValue.R), G: f(a.ColourValue.G, b.ColourValue.G), B: f(a.ColourValue.B, b.ColourValue.B), A: f(a.ColourValue.A, b.ColourValue.A)}
	default:
		if t < .5 {
			return a
		}
	}
	return b
}

func applyAttribute(old, v protocol.AttributeData, has bool, weight float64) protocol.AttributeData {
	if !has || old.Type != v.Type {
		return v
	}
	weight = max(0, min(1, weight))
	switch v.Type {
	case protocol.AttributeDataTypeFloat:
		a, b := float64(old.FloatValue), float64(v.FloatValue)
		switch v.FloatOperation {
		case protocol.AttributeFloatOperationAlphaBlend:
			b = a + (b-a)*weight
		case protocol.AttributeFloatOperationAdd:
			b = a + b*weight
		case protocol.AttributeFloatOperationSubtract:
			b = a - b*weight
		case protocol.AttributeFloatOperationMultiply:
			b = a * (1 + (b-1)*weight)
		case protocol.AttributeFloatOperationMinimum:
			b = min(a, b)
		case protocol.AttributeFloatOperationMaximum:
			b = max(a, b)
		}
		if lo, ok := v.FloatConstraintMin.Value(); ok {
			b = max(b, float64(lo))
		}
		if hi, ok := v.FloatConstraintMax.Value(); ok {
			b = min(b, float64(hi))
		}
		v.FloatValue = float32(finite(b))
	case protocol.AttributeDataTypeColour:
		f := func(x, y uint8) uint8 {
			a, b := float64(x), float64(y)
			switch v.ColourOperation {
			case protocol.AttributeColourOperationAlphaBlend:
				b = a + (b-a)*weight*float64(v.ColourValue.A)/255
			case protocol.AttributeColourOperationAdd:
				b = a + b*weight
			case protocol.AttributeColourOperationSubtract:
				b = a - b*weight
			case protocol.AttributeColourOperationMultiply:
				b = a * (1 + (b/255-1)*weight)
			}
			return channel(b)
		}
		v.ColourValue = color.RGBA{R: f(old.ColourValue.R, v.ColourValue.R), G: f(old.ColourValue.G, v.ColourValue.G), B: f(old.ColourValue.B, v.ColourValue.B), A: 255}
	case protocol.AttributeDataTypeBool:
		a, b := old.BoolValue, v.BoolValue
		switch v.BoolOperation {
		case protocol.AttributeBoolOperationAnd:
			b = a && b
		case protocol.AttributeBoolOperationNand:
			b = !(a && b)
		case protocol.AttributeBoolOperationOr:
			b = a || b
		case protocol.AttributeBoolOperationNor:
			b = !(a || b)
		case protocol.AttributeBoolOperationXor:
			b = a != b
		case protocol.AttributeBoolOperationXnor:
			b = a == b
		}
		v.BoolValue = b
	}
	return v
}

func (s *session) syncLayers(p *packet.ClientBoundAttributeLayerSync) {
	find := func(name string, dimension int32) *attributeLayer {
		for _, l := range s.sky.layers {
			if l.Name == name && l.Dimension == dimension {
				return l
			}
		}
		return nil
	}
	settings := func(l *attributeLayer, v protocol.AttributeLayerSettings) {
		l.Priority, l.Weight, l.Enabled, l.Paused = v.Priority, v.FloatWeight, v.Enabled, v.TransitionsPaused
	}
	update := func(l *attributeLayer, list []protocol.EnvironmentAttributeData) {
		for _, a := range list[:min(len(list), 1024)] {
			name := clip(a.AttributeName, 256)
			if _, known := l.attributes[name]; known || len(l.attributes) < 1024 {
				l.attributes[name], l.since[name] = a, s.tick
			}
		}
	}
	switch p.PayloadType {
	case protocol.AttributeLayerPayloadTypeUpdateLayers:
		for _, d := range p.Layers[:min(len(p.Layers), maxLayers)] {
			name := clip(d.Name, 256)
			l := find(name, d.DimensionID)
			if l == nil {
				if len(s.sky.layers) >= maxLayers {
					continue
				}
				l = &attributeLayer{Name: name, Dimension: d.DimensionID}
				s.sky.layers = append(s.sky.layers, l)
			}
			l.attributes, l.since = map[string]protocol.EnvironmentAttributeData{}, map[string]uint64{}
			settings(l, d.Settings)
			update(l, d.EnvironmentAttributes)
		}
	case protocol.AttributeLayerPayloadTypeUpdateSettings:
		if l := find(p.LayerName, p.DimensionID); l != nil {
			settings(l, p.Settings)
		}
	case protocol.AttributeLayerPayloadTypeUpdateEnvironment:
		if l := find(p.LayerName, p.DimensionID); l != nil {
			update(l, p.EnvironmentAttributes)
		}
	case protocol.AttributeLayerPayloadTypeRemoveEnvironment:
		if l := find(p.LayerName, p.DimensionID); l != nil {
			for _, name := range p.RemoveAttributeNames {
				delete(l.attributes, name)
			}
		}
	}
}

func (s *session) overrideGraphics(p *packet.GraphicsOverrideParameter) {
	g := graphicsOverride{Parameter: "parameter_" + strconv.Itoa(int(p.ParameterType)), Biome: clip(p.BiomeIdentifier, 256)}
	if int(p.ParameterType) < len(graphicsParameters) {
		g.Parameter = graphicsParameters[p.ParameterType]
	}
	g.Player, _ = p.PlayerIdentifier.Value()
	g.Player = clip(g.Player, 256)
	key := g.Parameter + "\x00" + g.Biome
	if p.Reset {
		delete(s.sky.graphics, key)
		return
	}
	if v, ok := p.FloatValue.Value(); ok {
		g.Float = &v
	}
	if v, ok := p.Vec3Value.Value(); ok {
		at := vec(v)
		g.Vector = &at
	}
	for _, k := range p.Values[:min(len(p.Values), 256)] {
		g.Keyframes = append(g.Keyframes, keyValue{k.Time, k.Value})
	}
	slices.SortStableFunc(g.Keyframes, func(a, b keyValue) int { return int(math.Copysign(1, float64(a.Time-b.Time))) })
	if s.sky.graphics == nil {
		s.sky.graphics = map[string]graphicsOverride{}
	}
	if len(s.sky.graphics) < 1024 {
		s.sky.graphics[key] = g
	}
}

func (s *session) syncClocks(p *packet.SyncWorldClocks) {
	if s.sky.clocks == nil {
		s.sky.clocks = map[uint64]*worldClock{}
	}
	mark := func(c *worldClock, m protocol.TimeMarkerData) {
		if len(c.Markers) >= 256 {
			return
		}
		name := clip(m.Name, 256)
		period, repeats := m.Period.Value()
		row := object{"time": m.Time}
		if repeats {
			row["period"] = period
		}
		c.Markers[name], c.ids[m.ID] = row, name
	}
	switch p.PayloadType {
	case protocol.ClockPayloadTypeInitializeRegistry:
		clear(s.sky.clocks)
		for _, d := range p.Clocks[:min(len(p.Clocks), 256)] {
			c := &worldClock{Name: clip(d.Name, 256), Time: d.Time, Paused: d.Paused, Markers: map[string]object{}, ids: map[uint64]string{}}
			for _, m := range d.TimeMarkers[:min(len(d.TimeMarkers), 256)] {
				mark(c, m)
			}
			s.sky.clocks[d.ID] = c
		}
	case protocol.ClockPayloadTypeSyncState:
		for _, d := range p.SyncStates[:min(len(p.SyncStates), 256)] {
			if c := s.sky.clocks[d.ClockID]; c != nil {
				c.Time, c.Paused = d.Time, d.Paused
			}
		}
	case protocol.ClockPayloadTypeAddTimeMarker:
		if c := s.sky.clocks[p.AddClockID]; c != nil {
			for _, m := range p.AddTimeMarkers[:min(len(p.AddTimeMarkers), 256)] {
				mark(c, m)
			}
		}
	case protocol.ClockPayloadTypeRemoveTimeMarker:
		if c := s.sky.clocks[p.RemoveClockID]; c != nil {
			for _, id := range p.RemoveTimeMarkerIDs {
				delete(c.Markers, c.ids[id])
				delete(c.ids, id)
			}
		}
	}
}

func (s *session) setTime(time int32) {
	s.sky.time, s.sky.known = time, true
	s.dayTime = time
}

// stepSky lets time pass between two messages of the server.
func (s *session) stepSky() {
	if s.sky.known {
		if on, set := s.registry.rules["dodaylightcycle"].(bool); !set || on {
			s.sky.time++
			s.dayTime = s.sky.time
		}
	}
	for _, c := range s.sky.clocks {
		if !c.Paused {
			c.Time++
		}
	}
	eye, _, _ := s.eye()
	if s.liquidAt(floor(eye[0]), floor(eye[1]), floor(eye[2])) != "water" {
		s.sky.waterTick = s.tick
	}
}

func (s *session) receiveSky(pk packet.Packet) (bool, error) {
	switch p := pk.(type) {
	case *packet.SetTime:
		s.setTime(p.Time)
	case *packet.SyncWorldClocks:
		s.syncClocks(p)
	case *packet.PlayerFog:
		s.sky.fogStack = clipAll(p.Stack, 64, 256)
		for _, id := range s.sky.fogStack {
			if s.assets != nil && s.assets.fogs[strings.ToLower(id)] == nil {
				s.problem("fog %s is in no pack of the server", id)
			}
		}
	case *packet.ClientBoundAttributeLayerSync:
		s.syncLayers(p)
	case *packet.GraphicsOverrideParameter:
		s.overrideGraphics(p)
	case *packet.ClientBoundTextureShift:
		if s.sky.shifts == nil {
			s.sky.shifts = map[string]object{}
		}
		if name := clip(p.CollectionName, 256); len(s.sky.shifts) < 256 {
			s.sky.shifts[name] = object{"action": p.ActionID, "from": clip(p.FromStep, 256), "to": clip(p.ToStep, 256), "steps": clipAll(p.AllSteps, 256, 256),
				"current_ticks": p.CurrentLengthTicks, "total_ticks": p.TotalLengthTicks, "enabled": p.Enabled, "tick": s.tick}
		}
	default:
		return false, nil
	}
	return true, nil
}

// weather sets how hard it rains, from the strength an event carries.
func (s *session) weather(rain, on bool, strength int32) {
	level := float32(0)
	if on {
		level = float32(max(0, min(65535, strength))) / 65535
		if strength <= 0 {
			level = 1
		}
	}
	if rain {
		s.sky.rain = level
	} else {
		s.sky.thunder = level
	}
}

func attributeView(a protocol.AttributeData) any {
	switch a.Type {
	case protocol.AttributeDataTypeBool:
		return a.BoolValue
	case protocol.AttributeDataTypeFloat:
		return finite(float64(a.FloatValue))
	case protocol.AttributeDataTypeColour:
		return fmt.Sprintf("#%02x%02x%02x", a.ColourValue.R, a.ColourValue.G, a.ColourValue.B)
	}
	return clip(a.StringValue, 1024)
}

func (s *session) skyState() object {
	eye, _, _ := s.eye()
	look := s.skyNow(eye, 1)
	attributes := map[string]any{}
	for name, a := range s.attributesNow() {
		attributes[name] = attributeView(a)
	}
	graphics := make([]graphicsOverride, 0, len(s.sky.graphics))
	for _, key := range slices.Sorted(maps.Keys(s.sky.graphics)) {
		graphics = append(graphics, s.sky.graphics[key])
	}
	clocks := map[string]*worldClock{}
	for id, c := range s.sky.clocks {
		clocks[strconv.FormatUint(id, 10)] = c
	}
	shade := func(c [3]float64) string {
		return fmt.Sprintf("#%02x%02x%02x", channel(c[0]), channel(c[1]), channel(c[2]))
	}
	known := []string{}
	if s.assets != nil {
		known = slices.Sorted(maps.Keys(s.assets.fogs))
	}
	return object{"time": s.sky.time, "time_of_day": s.timeOfDay(), "day": s.sky.time / 24000, "daylight": round3(look.day), "rain": s.sky.rain, "thunder": s.sky.thunder,
		"clocks": clocks, "fog": object{"stack": s.sky.fogStack, "using": look.setting, "near": round3(look.fog.near), "far": round3(look.fog.far), "known": known},
		"zenith_color": shade(look.zenith), "horizon_color": shade(look.horizon), "attribute_layers": s.sortedLayers(), "attributes": attributes,
		"graphics_overrides": graphics, "texture_shifts": s.sky.shifts}
}

// worldQuery answers the queries that are the same for every effect and entity.
func (s *session) worldQuery(name string, args []value) (value, bool) {
	day := s.timeOfDay()
	switch name {
	case "time_of_day":
		return num(math.Mod(float64(day)/24000+.25, 1)), true
	case "day":
		return num(math.Floor(float64(s.sky.time) / 24000)), true
	case "time_stamp":
		return num(float64(s.sky.time)), true
	case "moon_phase":
		return num(float64((s.sky.time/24000%8 + 8) % 8)), true
	case "moon_brightness":
		return num([8]float64{1, .75, .5, .25, 0, .25, .5, .75}[(s.sky.time/24000%8+8)%8]), true
	case "camera_rotation":
		_, yaw, pitch := s.eye()
		if len(args) > 0 && args[0].n != 0 {
			return num(float64(yaw)), true
		}
		return num(float64(pitch)), true
	case "client_max_render_distance":
		return num(float64(s.data.ChunkRadius)), true
	case "client_memory_tier":
		return num(4), true
	case "graphics_mode_is_any":
		for _, a := range args {
			if a.s == "fancy" {
				return num(1), true
			}
		}
		return value{}, true
	case "last_input_mode_is_any":
		for _, a := range args {
			if a.s == "keyboard_and_mouse" {
				return num(1), true
			}
		}
		return value{}, true
	}
	return value{}, false
}
