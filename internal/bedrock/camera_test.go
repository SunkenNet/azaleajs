package bedrock

import (
	"image/color"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func some[T any](v T) protocol.Optional[T] { return protocol.Option(v) }

var testPresets = &packet.CameraPresets{Presets: []protocol.CameraPreset{
	{Name: "minecraft:free", PosX: some(float32(0)), PosY: some(float32(0)), PosZ: some(float32(0)), RotX: some(float32(0)), RotY: some(float32(0))},
	{Name: "minecraft:first_person"}, {Name: "minecraft:third_person"},
	{Name: "test:high", Parent: "minecraft:free", PosY: some(float32(30)), RotX: some(float32(90)), PlayerEffects: some(true)},
	{Name: "test:higher", Parent: "test:high", PosX: some(float32(5))},
	{Name: "minecraft:follow_orbit", Radius: some(float32(6))},
	{Name: "test:track", Parent: "minecraft:free", RotationSpeed: some(float32(90)), ContinueTargeting: some(true)},
}}

func useCamera(t testing.TB, s *session, set protocol.CameraInstructionSet) {
	t.Helper()
	receive(t, s, &packet.CameraInstruction{Set: some(set)})
}

func TestCameraPresetsInheritAndEase(t *testing.T) {
	s, _ := plainsSession(t, nil, nil)
	receive(t, s, testPresets)
	useCamera(t, s, protocol.CameraInstructionSet{Preset: 4})
	if c := s.freeCamera; c == nil || c.Position != (vec{5, 30, 0}) || c.Pitch != 90 {
		t.Fatal("a preset has what its parents say", c)
	}
	if state := s.topic(t, "camera"); at(t, state, "preset") != "test:higher" || at(t, state, "kind") != "minecraft:free" || at(t, state, "player_effects") != true || at(t, state, "detached") != true {
		t.Error(state)
	}
	// Each easing starts and ends where it should, and is half way at its own value.
	for kind, half := range map[int32]float32{protocol.EasingTypeLinear: .5, protocol.EasingTypeInQuad: .25, protocol.EasingTypeOutQuad: .75, protocol.EasingTypeInOutCubic: .5,
		protocol.EasingTypeInCubic: .125, protocol.EasingTypeInSine: float32(1 - math.Cos(math.Pi/4)), protocol.EasingTypeInExpo: .03125} {
		useCamera(t, s, protocol.CameraInstructionSet{Position: some(mgl32.Vec3{0, 10, 0}), Rotation: some(mgl32.Vec2{0, 0})})
		useCamera(t, s, protocol.CameraInstructionSet{Position: some(mgl32.Vec3{10, 10, 0}), Rotation: some(mgl32.Vec2{20, -170}), Ease: some(protocol.CameraEase{Type: uint8(kind), Duration: 1})})
		if got := s.freeCamera.Position[0]; got != 0 {
			t.Error("the start", kind, got)
		}
		for range 10 {
			s.step()
		}
		if got := s.freeCamera; math.Abs(float64(got.Position[0]/10-half)) > 1e-3 || math.Abs(float64(got.Pitch-20*half)) > 1e-2 || math.Abs(float64(got.Yaw+170*half)) > .1 {
			t.Errorf("%s half way: %v, want %v", easingName(kind), *got, half)
		}
		for range 10 {
			s.step()
		}
		if got := s.freeCamera.Position[0]; got != 10 {
			t.Error("the end", kind, got)
		}
	}
	// Looking at a point, and back to the player's eyes over time.
	useCamera(t, s, protocol.CameraInstructionSet{Position: some(mgl32.Vec3{0, 10, 0}), Facing: some(mgl32.Vec3{0, 10, 10})})
	if c := s.freeCamera; math.Abs(float64(c.Yaw)) > 1e-3 || math.Abs(float64(c.Pitch)) > 1e-3 {
		t.Error("facing", c)
	}
	useCamera(t, s, protocol.CameraInstructionSet{Preset: 1, Ease: some(protocol.CameraEase{Duration: .5})})
	if s.freeCamera == nil {
		t.Error("the camera moves to the eyes")
	}
	for range 11 {
		s.step()
	}
	if s.freeCamera != nil {
		t.Error("the camera is at the eyes", s.freeCamera)
	}
	useCamera(t, s, protocol.CameraInstructionSet{Preset: 2})
	if d := s.freeCamera.Position.Sub(s.pos).Len(); d < 3.5 || d > 4.5 {
		t.Error("the third person stands behind", d)
	}
	picture(t, "camera-third-person", s.shot(960, 540))
	useCamera(t, s, protocol.CameraInstructionSet{Preset: 5, Rotation: some(mgl32.Vec2{30, 90})})
	if d := s.freeCamera.Position.Sub(s.pos.Sub(vec{0, eyeHeight - playerHeight/2, 0})).Len(); math.Abs(float64(d-6)) > .01 {
		t.Error("the orbit's radius", d)
	}
	receive(t, s, &packet.CameraInstruction{Clear: some(true)})
	if s.freeCamera != nil || at(t, s.topic(t, "camera"), "preset") != "" {
		t.Error("cleared")
	}
}

func TestCameraFadeViewTargetSplineAndAttachment(t *testing.T) {
	s, _ := plainsSession(t, nil, nil)
	receive(t, s, testPresets, &packet.CameraInstruction{Fade: some(protocol.CameraInstructionFade{Colour: some(color.RGBA{R: 200, A: 255}),
		TimeData: some(protocol.CameraFadeTimeData{FadeInDuration: .5, WaitDuration: .5, FadeOutDuration: .5})})})
	alphas := []float64{}
	for range 6 {
		_, a := s.fadeNow()
		alphas = append(alphas, math.Round(a*100)/100)
		for range 5 {
			s.step()
		}
	}
	for i, want := range []float64{0, .5, 1, 1, 1, .5} {
		if alphas[i] != want {
			t.Error("the fade over time", alphas)
			break
		}
	}
	receive(t, s, &packet.CameraInstruction{Fade: some(protocol.CameraInstructionFade{Colour: some(color.RGBA{R: 200, A: 255}), TimeData: some(protocol.CameraFadeTimeData{WaitDuration: 2})})})
	s.step()
	im := s.shot(320, 180)
	if c := im.RGBAAt(160, 60); c.R != 200 || c.G != 0 {
		t.Error("the fade covers the world", c)
	}
	for range 60 {
		s.step()
	}
	wide := s.viewFor(320, 180, defaults).focal
	receive(t, s, &packet.CameraInstruction{FieldOfView: some(protocol.CameraInstructionFieldOfView{FieldOfView: 30, EaseTime: 1})})
	for range 10 {
		s.step()
	}
	if fov, _ := s.rig.fovNow(s.tick); math.Abs(fov-(defaults.FOV+30)/2) > 1e-6 {
		t.Error("half way to 30 degrees", fov)
	}
	for range 10 {
		s.step()
	}
	if f := s.viewFor(320, 180, defaults).focal; f < 2*wide {
		t.Error("a narrow view is closer", f, wide)
	}
	receive(t, s, &packet.CameraInstruction{FieldOfView: some(protocol.CameraInstructionFieldOfView{Clear: true})})
	s.step()
	if f := s.viewFor(320, 180, defaults).focal; f != wide {
		t.Error("the view is back", f, wide)
	}
	// A target that the camera turns to at the preset's speed.
	s.receive(&packet.AddActor{EntityUniqueID: 5, EntityRuntimeID: 5, EntityType: "minecraft:pig", Position: vec{10, 4, 0}, EntityMetadata: protocol.EntityMetadata{protocol.EntityDataKeyWidth: float32(1), protocol.EntityDataKeyHeight: float32(1)}})
	useCamera(t, s, protocol.CameraInstructionSet{Preset: 6, Position: some(mgl32.Vec3{0, 4.5, 0}), Rotation: some(mgl32.Vec2{0, 0})})
	receive(t, s, &packet.CameraInstruction{Target: some(protocol.CameraInstructionTarget{EntityUniqueID: 5})})
	for range 9 {
		s.step()
	}
	if y := s.freeCamera.Yaw; y > -40 || y < -50 {
		t.Error("90 degrees a second for half a second", y)
	}
	for range 30 {
		s.step()
	}
	if y := s.freeCamera.Yaw; math.Abs(float64(y+90)) > .5 {
		t.Error("the camera looks at its target", y)
	}
	receive(t, s, &packet.CameraInstruction{RemoveTarget: some(true), Spline: some(protocol.CameraSplineInstruction{TotalTime: 2, SplineType: 1, Curve: []mgl32.Vec3{{0, 10, 0}, {10, 10, 0}, {10, 10, 10}},
		ProgressKeyFrames: []protocol.CameraProgressOption{{Value: 0, Time: 0}, {Value: 1, Time: 2}}, RotationOptions: []protocol.CameraRotationOption{{Value: mgl32.Vec3{0, 0, 0}, Time: 0}, {Value: mgl32.Vec3{40, 0, 0}, Time: 2}}})})
	for range 10 {
		s.step()
	}
	if c := s.freeCamera; !near(c.Position, vec{5, 10, 0}, .01) || math.Abs(float64(c.Pitch-10)) > .01 {
		t.Error("a quarter of the spline", c)
	}
	for range 40 {
		s.step()
	}
	if c := s.freeCamera; !near(c.Position, vec{10, 10, 10}, .01) {
		t.Error("the end of the spline", c)
	}
	receive(t, s, &packet.CameraSpline{Splines: []protocol.CameraSplineDefinition{{Name: "test:ride", TotalTime: 1, SplineType: protocol.SplineTypeLinear, ControlPoints: []mgl32.Vec3{{0, 20, 0}, {0, 20, 8}}}}},
		&packet.CameraInstruction{Spline: some(protocol.CameraSplineInstruction{SplineIdentifier: "test:ride", LoadFromJson: true})})
	for range 10 {
		s.step()
	}
	if c := s.freeCamera; !near(c.Position, vec{0, 20, 4}, .01) {
		t.Error("a spline by its name", c)
	}
	receive(t, s, &packet.CameraInstruction{Clear: some(true), AttachToEntity: some(int64(5))})
	if c := s.freeCamera; c == nil || !near(c.Position, vec{10, 4.85, 0}, .01) {
		t.Error("attached to the pig", c)
	}
	receive(t, s, &packet.CameraInstruction{DetachFromEntity: some(true), Clear: some(true)}, &packet.CameraShake{Intensity: 1, Duration: 1, Type: packet.CameraShakeTypePositional})
	moved := false
	for range 10 {
		s.step()
		moved = moved || s.viewFor(320, 180, defaults).eye.Sub(s.pos).Len() > .01
	}
	if !moved || at(t, s.topic(t, "camera"), "shakes") != 1. {
		t.Error("the camera shakes")
	}
	for range 15 {
		s.step()
	}
	if s.viewFor(320, 180, defaults).eye != s.pos {
		t.Error("the shaking is over")
	}
	receive(t, s, &packet.CameraAimAssist{Preset: "test:aim", Angle: mgl32.Vec2{30, 30}, Distance: 8, Action: packet.CameraAimAssistActionSet})
	if got := s.topic(t, "camera"); at(t, got, "aim_assist", "preset") != "test:aim" || at(t, got, "aim_assist", "active") != true {
		t.Error(got)
	}
}

func TestFogTimeWeatherAndAttributes(t *testing.T) {
	files := map[string][]byte{
		"fogs/red.json": []byte(`{"format_version":"1.16.100","minecraft:fog_settings":{"description":{"identifier":"test:red"},"distance":{
			"air":{"fog_start":2,"fog_end":20,"fog_color":"#ff2010","render_distance_type":"fixed"},"water":{"fog_start":0,"fog_end":10,"fog_color":"#10ff20","render_distance_type":"fixed"}}}}`),
		"fogs/far.json": []byte(`{"format_version":"1.16.100","minecraft:fog_settings":{"description":{"identifier":"test:far"},"distance":{"air":{"fog_start":0.5,"fog_end":1,"fog_color":"#2040ff","render_distance_type":"render"}}}}`),
		"biomes/plains.client_biome.json": []byte(`{"format_version":"1.21.70","minecraft:client_biome":{"description":{"identifier":"minecraft:plains"},"components":{
			"minecraft:sky_color":{"sky_color":"#ffb060"},"minecraft:fog_appearance":{"fog_identifier":"test:far"}}}}`)}
	s, _ := plainsSession(t, files, nil)
	for _, col := range s.columns {
		for i := range col.biome {
			col.biome[i] = 1
		}
	}
	sky := func() skyLook { eye, _, _ := s.eye(); return *s.skyNow(eye, 1) }
	if l := sky(); l.zenith != [3]float64{255, 176, 96} || l.horizon != [3]float64{32, 64, 255} || l.fog.far != viewDistance {
		t.Error("the biome's sky and fog", l)
	}
	receive(t, s, &packet.PlayerFog{Stack: []string{"test:red"}})
	if l := sky(); l.horizon != [3]float64{255, 32, 16} || l.fog != (fogRange{2, 20}) {
		t.Error("the server's fog comes first", l)
	}
	im, cam := renderAt(s, vec{.5, 6, -18}, vec{.5, 4, 10})
	picture(t, "sky-fog", s.shot(960, 540))
	if c := sample(im, vec{.5, 4, 8}, cam); c[0] < 230 || c[1] > 45 {
		t.Error("the meadow ends in the fog", c)
	}
	s.freeCamera = nil
	receive(t, s, &packet.PlayerFog{Stack: []string{"test:nowhere"}})
	if len(s.problemList) != 1 {
		t.Error("an unknown fog is a problem", s.problemList)
	}
	receive(t, s, &packet.PlayerFog{})
	// The time of day.
	light := func(time int32) (float64, float64) {
		receive(t, s, &packet.SetTime{Time: time})
		eye, _, _ := s.eye()
		return sky().day, s.lightingNow(eye).near(eye)
	}
	noon, bright := light(6000)
	night, dark := light(18000)
	if noon != 1 || night != 0 || dark > bright/2 {
		t.Error("day and night", noon, night, bright, dark)
	}
	picture(t, "sky-night", s.shot(960, 540))
	light(12600)
	s.yaw, s.pitch = 90, -10
	picture(t, "sky-sunset", s.shot(960, 540))
	light(6000)
	receive(t, s, &packet.LevelEvent{EventType: packet.LevelEventStartRaining, EventData: 65535}, &packet.LevelEvent{EventType: packet.LevelEventStartThunderstorm, EventData: 65535})
	if got := s.topic(t, "sky"); at(t, got, "rain") != 1. || at(t, got, "thunder") != 1. {
		t.Error("the weather", got)
	}
	if l := sky(); l.zenith[2] >= 96 {
		t.Error("the sky is grey", l.zenith)
	}
	picture(t, "sky-rain", s.shot(960, 540))
	receive(t, s, &packet.LevelEvent{EventType: packet.LevelEventStopRaining}, &packet.LevelEvent{EventType: packet.LevelEventStopThunderstorm})
	// Attributes of the environment, in layers.
	colored := func(c color.RGBA) protocol.AttributeData {
		return protocol.AttributeData{Type: protocol.AttributeDataTypeColour, ColourValue: c}
	}
	receive(t, s, &packet.ClientBoundAttributeLayerSync{PayloadType: protocol.AttributeLayerPayloadTypeUpdateLayers, Layers: []protocol.AttributeLayerData{
		{Name: "test:mood", Settings: protocol.AttributeLayerSettings{Priority: 1, FloatWeight: 1, Enabled: true}, EnvironmentAttributes: []protocol.EnvironmentAttributeData{
			{AttributeName: "minecraft:visual/sky_color", PayloadType: protocol.EnvironmentAttributePayloadTypeTransition, FromAttribute: colored(color.RGBA{0, 0, 0, 255}), ToAttribute: colored(color.RGBA{200, 0, 100, 255}),
				TransitionSettings: protocol.AttributeTransitionSettings{TotalTransitionTicks: 20}},
			{AttributeName: "minecraft:visual/fog_end_distance", Attribute: protocol.AttributeData{Type: protocol.AttributeDataTypeFloat, FloatValue: 33}}}}}})
	stepTicks(s, 10)
	if l := sky(); math.Abs(l.zenith[0]-100) > 1 || math.Abs(l.zenith[2]-50) > 1 || l.fog.far != 33 {
		t.Error("half way through the transition", l.zenith, l.fog)
	}
	receive(t, s, &packet.ClientBoundAttributeLayerSync{PayloadType: protocol.AttributeLayerPayloadTypeUpdateSettings, LayerName: "test:mood"})
	if l := sky(); l.zenith != [3]float64{255, 176, 96} {
		t.Error("the layer is off", l.zenith)
	}
	receive(t, s, &packet.GraphicsOverrideParameter{ParameterType: 0, Vec3Value: some(mgl32.Vec3{0, 1, 0})})
	if l := sky(); l.zenith != [3]float64{0, 255, 0} {
		t.Error("the zenith is overridden", l.zenith)
	}
	receive(t, s, &packet.GraphicsOverrideParameter{ParameterType: 0, Reset: true})
	if l := sky(); l.zenith != [3]float64{255, 176, 96} {
		t.Error("and back", l.zenith)
	}
	// What an effect of the player does to the view.
	receive(t, s, &packet.MobEffect{EntityRuntimeID: ownID, Operation: packet.MobEffectAdd, EffectType: packet.EffectBlindness, Duration: 100})
	if l := sky(); l.fog.far != 5 {
		t.Error("blind", l.fog)
	}
	s.freeCamera = lookAt(vec{0, 9, -9}, vec{0, 4, 0})
	if l := sky(); l.fog.far == 5 {
		t.Error("a camera of its own is not blind")
	}
}
