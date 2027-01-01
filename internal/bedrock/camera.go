package bedrock

import (
	"math"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

type cameraPose struct {
	Position   vec
	Yaw, Pitch float32
	Roll       float32
}

// cameraRig is the camera as the server directs it: a preset with what an
// instruction changes of it, moving there over time.
type cameraRig struct {
	presets []protocol.CameraPreset
	splines map[string]*cameraSpline
	// preset is the one in use, and kind the built-in one it inherits from.
	preset string
	kind   string
	look   resolvedPreset
	// kept has the position and rotation that were set on each preset before.
	kept   map[string]cameraOverride
	facing *vec
	ease   *cameraMove
	target *cameraTarget
	attach *int64
	spline *splineRun
	fov    *fovChange
	fade   *cameraFade
	shakes []cameraShake
	aim    object
	assist object
	scheme string
	sets   int
}

type cameraOverride struct {
	position *vec
	rotation *[2]float32
}

type cameraMove struct {
	from     cameraPose
	started  uint64
	duration float64
	kind     int32
}

type cameraTarget struct {
	unique int64
	offset vec
	// first is where the camera looked when it began to track.
	first   cameraPose
	started bool
}

type cameraShake struct {
	intensity float64
	until     uint64
	duration  float64
	rotate    bool
	seed      uint64
}

type fovChange struct {
	from, to float64
	started  uint64
	duration float64
	kind     int32
	clearing bool
}

type cameraFade struct {
	color           [3]uint8
	start           float64
	from            float64
	full, out, done float64
}

const (
	maxPresets  = 1024
	maxSplines  = 1024
	maxPoints   = 4096
	maxShake    = 4
	maxFadePart = 10
)

var cameraKinds = map[string]bool{"minecraft:free": true, "minecraft:first_person": true, "minecraft:third_person": true,
	"minecraft:third_person_front": true, "minecraft:follow_orbit": true, "minecraft:fixed_boom": true, "minecraft:control_scheme_camera": true}

// resolvedPreset is a preset with everything it inherits.
type resolvedPreset struct {
	position             vec
	rotation             [2]float32
	viewOffset           mgl32.Vec2
	entityOffset         vec
	radius               float32
	turnSpeed            float32
	snap                 bool
	horizontal, vertical mgl32.Vec2
	keepTargeting        bool
	tracking             float32
	yawLimits            [2]float32
	listener             byte
	effects              bool
	scheme               byte
	hasScheme            bool
	startRotation        *[2]float32
}

func (r *cameraRig) find(name string) (protocol.CameraPreset, bool) {
	for _, p := range r.presets {
		if p.Name == name {
			return p, true
		}
	}
	return protocol.CameraPreset{}, false
}

func setOptional[T any](dst *T, v protocol.Optional[T]) {
	if x, ok := v.Value(); ok {
		*dst = x
	}
}

// resolve follows a preset's parents to a built-in camera, and lets each level
// replace what the one before it says.
func (r *cameraRig) resolve(name string) (resolvedPreset, string) {
	var chain []protocol.CameraPreset
	kind := "minecraft:free"
	for at := name; len(chain) < 32; {
		p, ok := r.find(at)
		if cameraKinds[at] {
			kind = at
		}
		if !ok {
			break
		}
		chain = append(chain, p)
		if p.Parent == "" || p.Parent == at {
			break
		}
		at = p.Parent
	}
	out := resolvedPreset{radius: 10, horizontal: mgl32.Vec2{0, 360}, vertical: mgl32.Vec2{0, 180}, tracking: 50, yawLimits: [2]float32{-180, 180}}
	if kind == "minecraft:third_person" || kind == "minecraft:third_person_front" {
		out.radius = 4
	}
	for i := len(chain) - 1; i >= 0; i-- {
		p := chain[i]
		for k, v := range []protocol.Optional[float32]{p.PosX, p.PosY, p.PosZ} {
			setOptional(&out.position[k], v)
		}
		setOptional(&out.rotation[0], p.RotX)
		setOptional(&out.rotation[1], p.RotY)
		setOptional(&out.viewOffset, p.ViewOffset)
		if v, ok := p.EntityOffset.Value(); ok {
			out.entityOffset = finiteVec(v)
		}
		setOptional(&out.radius, p.Radius)
		setOptional(&out.turnSpeed, p.RotationSpeed)
		setOptional(&out.snap, p.SnapToTarget)
		setOptional(&out.horizontal, p.HorizontalRotationLimit)
		setOptional(&out.vertical, p.VerticalRotationLimit)
		setOptional(&out.keepTargeting, p.ContinueTargeting)
		setOptional(&out.tracking, p.TrackingRadius)
		setOptional(&out.yawLimits[0], p.MinYawLimit)
		setOptional(&out.yawLimits[1], p.MaxYawLimit)
		setOptional(&out.listener, p.AudioListener)
		setOptional(&out.effects, p.PlayerEffects)
		if v, ok := p.ControlScheme.Value(); ok {
			out.scheme, out.hasScheme = v, true
		}
		if v, ok := p.StartingRotation.Value(); ok {
			out.startRotation = &[2]float32{v[0], v[1]}
		}
	}
	out.position = finiteVec(out.position)
	out.radius = float32(max(.1, min(100, finite(float64(out.radius)))))
	return out, kind
}

func aimAt(from, to vec) (yaw, pitch float32) {
	d := to.Sub(from)
	return float32(-math.Atan2(float64(d[0]), float64(d[2])) * 180 / math.Pi),
		float32(-math.Atan2(float64(d[1]), math.Hypot(float64(d[0]), float64(d[2]))) * 180 / math.Pi)
}

func direction(yaw, pitch float32) vec {
	sy, cy := math.Sincos(float64(yaw) * math.Pi / 180)
	sp, cp := math.Sincos(float64(pitch) * math.Pi / 180)
	return vec{float32(-sy * cp), float32(-sp), float32(cy * cp)}
}

func (s *session) cameraInstruction(p *packet.CameraInstruction) {
	r := &s.rig
	if on, ok := p.Clear.Value(); ok && on {
		r.clear()
		s.freeCamera = nil
	}
	if set, ok := p.Set.Value(); ok {
		s.setCamera(set)
	}
	if fade, ok := p.Fade.Value(); ok {
		r.startFade(fade, float64(s.tick)*tickSeconds)
	}
	if t, ok := p.Target.Value(); ok {
		r.target = &cameraTarget{unique: t.EntityUniqueID}
		if offset, ok := t.CenterOffset.Value(); ok {
			r.target.offset = finiteVec(offset)
		}
	}
	if off, ok := p.RemoveTarget.Value(); ok && off {
		r.target = nil
	}
	if f, ok := p.FieldOfView.Value(); ok {
		now, _ := r.fovNow(s.tick)
		r.fov = &fovChange{from: now, to: max(1, min(150, finite(float64(f.FieldOfView)))), started: s.tick,
			duration: max(0, min(3600, finite(float64(f.EaseTime)))), kind: f.EaseType, clearing: f.Clear}
		if f.Clear {
			r.fov.to = defaults.FOV
		}
	}
	if line, ok := p.Spline.Value(); ok {
		s.startSpline(line)
	}
	if id, ok := p.AttachToEntity.Value(); ok {
		r.attach = &id
		if r.preset == "" {
			r.preset, r.kind = "minecraft:free", "minecraft:free"
			r.look, _ = r.resolve(r.preset)
		}
	}
	if off, ok := p.DetachFromEntity.Value(); ok && off {
		r.attach = nil
	}
	s.moveCamera()
}

func (r *cameraRig) clear() {
	r.preset, r.kind, r.ease, r.target, r.attach, r.spline, r.facing = "", "", nil, nil, nil, nil, nil
}

func (s *session) setCamera(set protocol.CameraInstructionSet) {
	r := &s.rig
	name := "minecraft:free"
	if int64(set.Preset) < int64(len(r.presets)) {
		name = r.presets[set.Preset].Name
	} else if len(r.presets) > 0 {
		s.problem("camera preset %d of %d", set.Preset, len(r.presets))
	}
	eye, yaw, pitch := s.eye()
	from := cameraPose{Position: eye, Yaw: yaw, Pitch: pitch}
	r.look, r.kind = r.resolve(name)
	r.preset, r.spline, r.ease, r.facing = name, nil, nil, nil
	r.sets++
	if r.kept == nil {
		r.kept = map[string]cameraOverride{}
	}
	kept := r.kept[name]
	if back, ok := set.Default.Value(); ok && back {
		kept = cameraOverride{}
	}
	if v, ok := set.Position.Value(); ok {
		at := finiteVec(v)
		kept.position = &at
	}
	if v, ok := set.Rotation.Value(); ok {
		kept.rotation = &[2]float32{float32(max(-90, min(90, finite(float64(v[0]))))), float32(finite(float64(v[1])))}
	}
	if v, ok := set.Facing.Value(); ok {
		at := finiteVec(v)
		r.facing = &at
	}
	if len(r.kept) < maxPresets {
		r.kept[name] = kept
	}
	if v, ok := set.ViewOffset.Value(); ok {
		r.look.viewOffset = v
	}
	if v, ok := set.EntityOffset.Value(); ok {
		r.look.entityOffset = finiteVec(v)
	}
	if e, ok := set.Ease.Value(); ok && e.Duration > 0 {
		r.ease = &cameraMove{from, s.tick, min(3600, finite(float64(e.Duration))), int32(e.Type)}
	}
}

// moveCamera works out where the camera is at this tick. Without a preset the
// view is the player's own.
func (s *session) moveCamera() {
	r := &s.rig
	if r.preset == "" && r.spline == nil {
		return
	}
	pose, attached := s.presetPose()
	if r.spline != nil {
		if at, running := r.spline.pose(float64(s.tick-r.spline.started)*tickSeconds, pose); running {
			pose, attached = at, false
		}
	}
	if r.attach != nil {
		if a := s.riderOf(*r.attach); a != nil {
			feet := s.feetOf(a)
			pose.Position = feet.Add(vec{0, a.Height * .85, 0})
			pose.Yaw, pose.Pitch = a.HeadYaw, a.Pitch
			attached = false
		}
	}
	if t := r.target; t != nil && !attached {
		s.track(t, &pose)
	}
	if e := r.ease; e != nil {
		t := float64(s.tick-e.started) * tickSeconds / e.duration
		if t >= 1 {
			r.ease = nil
		} else {
			if attached {
				pose = cameraPose{Position: s.pos, Yaw: s.yaw, Pitch: s.pitch}
			}
			pose = mixPose(e.from, pose, easing(e.kind, t))
			attached = false
		}
	}
	if attached {
		s.freeCamera = nil
		return
	}
	s.freeCamera = &pose
}

func mixPose(a, b cameraPose, t float64) cameraPose {
	f := float32(t)
	return cameraPose{Position: a.Position.Add(b.Position.Sub(a.Position).Mul(f)), Yaw: a.Yaw + float32(wrapDegrees(float64(b.Yaw-a.Yaw)))*f,
		Pitch: a.Pitch + (b.Pitch-a.Pitch)*f, Roll: a.Roll + (b.Roll-a.Roll)*f}
}

// presetPose is where the preset puts the camera, and whether that is the
// player's own eyes.
func (s *session) presetPose() (cameraPose, bool) {
	r := &s.rig
	kept := r.kept[r.preset]
	eye := s.pos
	switch r.kind {
	case "minecraft:first_person":
		return cameraPose{Position: eye, Yaw: s.yaw, Pitch: s.pitch}, true
	case "minecraft:third_person", "minecraft:third_person_front", "minecraft:follow_orbit", "minecraft:fixed_boom", "minecraft:control_scheme_camera":
		yaw, pitch := s.yaw, s.pitch
		if r.kind == "minecraft:fixed_boom" {
			yaw, pitch = r.look.rotation[1], r.look.rotation[0]
		}
		if kept.rotation != nil {
			pitch, yaw = kept.rotation[0], kept.rotation[1]
		}
		if r.kind == "minecraft:third_person_front" {
			yaw, pitch = yaw+180, -pitch
		}
		pivot := eye.Add(r.look.entityOffset)
		if r.kind == "minecraft:follow_orbit" || r.kind == "minecraft:fixed_boom" {
			// These offsets count from the middle of the player.
			pivot[1] -= eyeHeight - playerHeight/2
		}
		pose := cameraPose{Position: s.boom(pivot, direction(yaw, pitch).Mul(-1), r.look.radius), Yaw: yaw, Pitch: pitch}
		// The view offset shifts what the camera looks at on the screen.
		cam := newCamera(pose.Position, yaw, pitch, 2, 2, defaults.FOV)
		pose.Position = pose.Position.Add(cam.right.Mul(r.look.viewOffset[0])).Add(cam.up.Mul(r.look.viewOffset[1]))
		return pose, false
	}
	pose := cameraPose{Position: r.look.position, Pitch: r.look.rotation[0], Yaw: r.look.rotation[1]}
	if kept.position != nil {
		pose.Position = *kept.position
	}
	if kept.rotation != nil {
		pose.Pitch, pose.Yaw = kept.rotation[0], kept.rotation[1]
	}
	if r.facing != nil {
		pose.Yaw, pose.Pitch = aimAt(pose.Position, *r.facing)
	}
	return pose, false
}

// boom moves the camera back from what it follows until something is in the way.
func (s *session) boom(pivot, back vec, length float32) vec {
	end := pivot.Add(back.Mul(length))
	if hit := s.pick(pivot, end); hit != nil {
		length = max(0, hit.point.Sub(pivot).Len()-.1)
	}
	return pivot.Add(back.Mul(length))
}

const targetReach = 1024

func (s *session) track(t *cameraTarget, pose *cameraPose) {
	a := s.riderOf(t.unique)
	if a == nil {
		return
	}
	at := s.feetOf(a).Add(vec{0, a.Height / 2, 0}).Add(t.offset)
	distance := at.Sub(pose.Position).Len()
	if distance > targetReach {
		s.rig.target = nil
		return
	}
	look := &s.rig.look
	yaw, pitch := aimAt(pose.Position, at)
	if !t.started {
		t.first, t.started = *pose, true
		if s.freeCamera != nil {
			t.first = *s.freeCamera
		}
		if look.turnSpeed <= 0 || look.snap {
			t.first.Yaw, t.first.Pitch = yaw, pitch
		}
	}
	previous := t.first
	if s.freeCamera != nil && s.rig.ease == nil {
		previous = *s.freeCamera
	}
	side := wrapDegrees(float64(yaw - pose.Yaw))
	height := 90 - float64(pitch)
	inside := distance <= look.tracking && side >= -float64(look.horizontal[0])-360*boolFloat(look.horizontal[0] == 0 && look.horizontal[1] >= 360) &&
		side <= float64(look.horizontal[1]) && height >= float64(look.vertical[0]) && height <= float64(look.vertical[1])
	if !inside && !look.keepTargeting {
		yaw, pitch = pose.Yaw, pose.Pitch
	}
	if look.turnSpeed > 0 {
		most := float64(look.turnSpeed) * tickSeconds
		if s.freeCamera == nil {
			previous = t.first
		}
		dy := max(-most, min(most, wrapDegrees(float64(yaw-previous.Yaw))))
		dp := max(-most, min(most, float64(pitch-previous.Pitch)))
		yaw, pitch = previous.Yaw+float32(dy), previous.Pitch+float32(dp)
	}
	pose.Yaw, pose.Pitch = yaw, pitch
}

func boolFloat(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// The view the renderer uses: a free camera set by the server, else the eyes.
func (s *session) eye() (vec, float32, float32) {
	if c := s.freeCamera; c != nil {
		return c.Position, c.Yaw, c.Pitch
	}
	return s.pos, s.yaw, s.pitch
}

// viewFor is the camera of a frame, with the shaking and the field of view.
func (s *session) viewFor(w, h int, params tuning) camera {
	eye, yaw, pitch := s.eye()
	roll := float32(0)
	if s.freeCamera != nil {
		roll = s.freeCamera.Roll
	}
	fov := params.fov(s.freeCamera != nil)
	if set, ok := s.rig.fovNow(s.tick); ok {
		fov = set
	}
	move, turn := s.rig.shaking(s.tick)
	cam := newCamera(eye, yaw+turn[1], pitch+turn[0]+float32(params.Pitch), w, h, fov).rolled(roll + turn[2])
	cam.eye = cam.eye.Add(cam.right.Mul(move[0])).Add(cam.up.Mul(move[1]))
	return cam
}

func (c camera) rolled(degrees float32) camera {
	if degrees == 0 {
		return c
	}
	sin, cos := math.Sincos(float64(degrees) * math.Pi / 180)
	right := c.right.Mul(float32(cos)).Add(c.up.Mul(float32(sin)))
	c.up = c.up.Mul(float32(cos)).Sub(c.right.Mul(float32(sin)))
	c.right = right
	return c
}

// shaking is the offset and the turn of every shake at this tick. The strength
// fades over its time. The game's exact motion is not documented.
func (r *cameraRig) shaking(tick uint64) (move, turn vec) {
	for _, k := range r.shakes {
		if tick >= k.until {
			continue
		}
		left := float64(k.until-tick) * tickSeconds / k.duration
		t := float64(tick) * tickSeconds * 2 * math.Pi
		phase := float64(k.seed % 628)
		wave := vec{float32(math.Sin(t*5.3+phase) * k.intensity * left), float32(math.Sin(t*6.7+phase*1.7) * k.intensity * left),
			float32(math.Sin(t*4.1+phase*.6) * k.intensity * left)}
		if k.rotate {
			turn = turn.Add(wave.Mul(5))
		} else {
			move = move.Add(wave.Mul(.25))
		}
	}
	return move, turn
}

func (r *cameraRig) fovNow(tick uint64) (float64, bool) {
	f := r.fov
	if f == nil {
		return defaults.FOV, false
	}
	t := 1.0
	if f.duration > 0 {
		t = float64(tick-f.started) * tickSeconds / f.duration
	}
	if t >= 1 {
		if f.clearing {
			r.fov = nil
			return defaults.FOV, false
		}
		return f.to, true
	}
	return max(1, min(150, f.from+(f.to-f.from)*easing(f.kind, t))), true
}

// startFade combines a new fade with one that runs, as the camera command
// describes: it gets dark as soon as either would, and light once both would.
func (r *cameraRig) startFade(p protocol.CameraInstructionFade, now float64) {
	in, hold, out := 1.0, .5, 1.0
	if t, ok := p.TimeData.Value(); ok {
		part := func(v float32) float64 { return max(0, min(maxFadePart, finite(float64(v)))) }
		in, hold, out = part(t.FadeInDuration), part(t.WaitDuration), part(t.FadeOutDuration)
	}
	hold = max(hold, .5-in-out)
	f := &cameraFade{start: now, full: now + in, out: now + in + hold, done: now + in + hold + out}
	if c, ok := p.Colour.Value(); ok {
		f.color = [3]uint8{c.R, c.G, c.B}
	}
	if old := r.fade; old != nil && now < old.done {
		f.from, f.color = old.alpha(now), old.color
		if now < old.full {
			f.full = min(f.full, old.full)
		}
		f.out, f.done = max(f.out, old.out), max(f.done, old.done)
	}
	r.fade = f
}

func (f *cameraFade) alpha(now float64) float64 {
	switch {
	case f == nil || now >= f.done:
		return 0
	case now < f.full:
		return f.from + (1-f.from)*(now-f.start)/(f.full-f.start)
	case now < f.out:
		return 1
	}
	return 1 - (now-f.out)/(f.done-f.out)
}

// A spline is a path of points, how far along it the camera is over time, and
// how it is turned over time.
type cameraSpline struct {
	total    float64
	linear   bool
	points   []vec
	progress []splineKey
	rotation []splineKey
}

type splineKey struct {
	at    float64
	value vec
	kind  int32
}

type splineRun struct {
	*cameraSpline
	name    string
	started uint64
}

func (s *session) startSpline(p protocol.CameraSplineInstruction) {
	line := &cameraSpline{total: finite(float64(p.TotalTime)), linear: p.SplineType == 1}
	name := clip(p.SplineIdentifier, 256)
	for _, at := range p.Curve[:min(len(p.Curve), maxPoints)] {
		line.points = append(line.points, finiteVec(at))
	}
	for _, k := range p.ProgressKeyFrames[:min(len(p.ProgressKeyFrames), maxPoints)] {
		line.progress = append(line.progress, splineKey{finite(float64(k.Time)), finiteVec(vec{k.Value}), k.EaseType})
	}
	for _, k := range p.RotationOptions[:min(len(p.RotationOptions), maxPoints)] {
		line.rotation = append(line.rotation, splineKey{finite(float64(k.Time)), finiteVec(k.Value), k.EaseType})
	}
	if known := s.rig.splines[name]; name != "" && (p.LoadFromJson || len(line.points) == 0) {
		if known == nil {
			s.problem("camera spline %s is not defined", name)
			return
		}
		copied := *known
		if line.total > 0 {
			copied.total = line.total
		}
		line = &copied
	}
	if len(line.points) == 0 {
		s.problem("a camera spline without points")
		return
	}
	line.total = max(0, min(3600, line.total))
	s.rig.spline = &splineRun{line, name, s.tick}
}

// keyed interpolates keys over time. A key's easing leads to it.
func keyed(keys []splineKey, t float64) (vec, bool) {
	if len(keys) == 0 {
		return vec{}, false
	}
	if t <= keys[0].at {
		return keys[0].value, true
	}
	for i := 1; i < len(keys); i++ {
		if a, b := keys[i-1], keys[i]; t < b.at {
			return a.value.Add(b.value.Sub(a.value).Mul(float32(easing(b.kind, (t-a.at)/(b.at-a.at))))), true
		}
	}
	return keys[len(keys)-1].value, true
}

// at is the point of the path at a progress from 0 to 1. Each stretch between
// two points takes the same share.
func (c *cameraSpline) at(progress float64) vec {
	n := len(c.points)
	if n == 1 {
		return c.points[0]
	}
	f := max(0, min(1, progress)) * float64(n-1)
	i := min(int(f), n-2)
	t := f - float64(i)
	p1, p2 := c.points[i], c.points[i+1]
	if c.linear {
		return p1.Add(p2.Sub(p1).Mul(float32(t)))
	}
	p0, p3 := c.points[max(0, i-1)], c.points[min(n-1, i+2)]
	var out vec
	for k := range 3 {
		out[k] = float32(catmullRom(float64(p0[k]), float64(p1[k]), float64(p2[k]), float64(p3[k]), t))
	}
	return out
}

func (c *splineRun) pose(t float64, base cameraPose) (cameraPose, bool) {
	progress := 1.0
	if c.total > 0 {
		progress = t / c.total
	}
	if p, ok := keyed(c.progress, t); ok {
		progress = float64(p[0])
	}
	base.Position = c.at(progress)
	if turn, ok := keyed(c.rotation, t); ok {
		base.Pitch, base.Yaw, base.Roll = turn[0], turn[1], turn[2]
	}
	return base, true
}

func (s *session) defineSplines(list []protocol.CameraSplineDefinition) {
	s.rig.splines = map[string]*cameraSpline{}
	for _, d := range list[:min(len(list), maxSplines)] {
		c := &cameraSpline{total: max(0, min(3600, finite(float64(d.TotalTime)))), linear: strings.EqualFold(d.SplineType, protocol.SplineTypeLinear)}
		for _, at := range d.ControlPoints[:min(len(d.ControlPoints), maxPoints)] {
			c.points = append(c.points, finiteVec(at))
		}
		for _, k := range d.ProgressKeyFrames[:min(len(d.ProgressKeyFrames), maxPoints)] {
			kind, _ := k.EaseType.Value()
			c.progress = append(c.progress, splineKey{finite(float64(k.Time)), finiteVec(vec{k.Value}), kind})
		}
		for _, k := range d.RotationKeyFrames[:min(len(d.RotationKeyFrames), maxPoints)] {
			kind, _ := k.EaseType.Value()
			c.rotation = append(c.rotation, splineKey{finite(float64(k.Time)), finiteVec(k.Value), kind})
		}
		if len(c.points) > 0 {
			s.rig.splines[clip(d.Name, 256)] = c
		}
	}
}

var controlSchemes = []string{"locked_player_relative_strafe", "camera_relative", "camera_relative_strafe", "player_relative", "player_relative_strafe"}

func schemeName(i byte) string {
	if int(i) < len(controlSchemes) {
		return controlSchemes[i]
	}
	return "scheme_" + formatNumber(float64(i))
}

func (s *session) receiveCamera(pk packet.Packet) (bool, error) {
	r := &s.rig
	switch p := pk.(type) {
	case *packet.CameraPresets:
		r.presets = p.Presets[:min(len(p.Presets), maxPresets)]
	case *packet.CameraInstruction:
		s.cameraInstruction(p)
	case *packet.CameraSpline:
		s.defineSplines(p.Splines)
	case *packet.CameraShake:
		if p.Action == packet.CameraShakeActionStop {
			r.shakes = nil
			break
		}
		intensity, seconds := max(0, min(maxShake, finite(float64(p.Intensity)))), max(0, min(3600, finite(float64(p.Duration))))
		if intensity > 0 && seconds > 0 && len(r.shakes) < 64 {
			s.sequence++
			r.shakes = append(r.shakes, cameraShake{intensity, s.tick + uint64(math.Ceil(seconds/tickSeconds)), seconds, p.Type == packet.CameraShakeTypeRotational, s.sequence * 97})
		}
	case *packet.CameraAimAssist:
		r.aim = object{"active": p.Action == packet.CameraAimAssistActionSet, "preset": clip(p.Preset, 256), "angle": p.Angle, "distance": p.Distance,
			"target_mode": [...]string{"angle", "distance"}[min(p.TargetMode, 1)], "debug": p.ShowDebugRender}
	case *packet.ClientCameraAimAssist:
		r.assist = merged(r.assist, object{"client_preset": clip(p.PresetID, 256), "client_action": p.Action, "allowed": p.AllowAimAssist})
	case *packet.CameraAimAssistPresets:
		presets, categories := []string{}, []string{}
		for _, x := range p.Presets[:min(len(p.Presets), 1024)] {
			presets = append(presets, clip(x.Identifier, 256))
		}
		for _, x := range p.Categories[:min(len(p.Categories), 1024)] {
			categories = append(categories, clip(x.Name, 256))
		}
		r.assist = merged(r.assist, object{"presets": presets, "categories": categories, "operation": p.Operation})
	case *packet.CameraAimAssistActorPriority:
		r.assist = merged(r.assist, object{"actor_priorities": len(p.PriorityData)})
	case *packet.ClientBoundControlSchemeSet:
		r.scheme = schemeName(p.ControlScheme)
	default:
		return false, nil
	}
	return true, nil
}

func merged(a, b object) object {
	if a == nil {
		a = object{}
	}
	for k, v := range b {
		a[k] = v
	}
	return a
}

func (s *session) stepCamera() {
	s.moveCamera()
	kept := s.rig.shakes[:0]
	for _, k := range s.rig.shakes {
		if s.tick < k.until {
			kept = append(kept, k)
		}
	}
	s.rig.shakes = kept
}

// fadeNow is the colour over the screen and how much of it covers the screen.
func (s *session) fadeNow() ([3]uint8, float64) {
	f := s.rig.fade
	if f == nil {
		return [3]uint8{}, 0
	}
	return f.color, f.alpha(float64(s.tick) * tickSeconds)
}

func (s *session) cameraState() object {
	r := &s.rig
	eye, yaw, pitch := s.eye()
	names := make([]string, len(r.presets))
	for i, p := range r.presets {
		names[i] = clip(p.Name, 256)
	}
	fov, set := r.fovNow(s.tick)
	color, alpha := s.fadeNow()
	out := object{"detached": s.freeCamera != nil, "preset": r.preset, "kind": r.kind, "position": eye, "yaw": yaw, "pitch": pitch, "fov": round3(fov),
		"fov_set": set, "easing": r.ease != nil, "instructions": r.sets, "presets": names, "shakes": len(r.shakes), "aim_assist": r.aim,
		"aim_assist_registry": r.assist, "control_scheme": r.scheme, "splines": len(r.splines), "player_effects": r.preset == "" || r.look.effects,
		"listener": [...]string{"camera", "player"}[min(r.look.listener, 1)],
		"fade":     object{"alpha": round3(alpha), "color": color}}
	if s.freeCamera != nil {
		out["roll"] = s.freeCamera.Roll
	}
	if e := r.ease; e != nil {
		out["ease"] = object{"type": easingName(e.kind), "progress": round3(min(1, float64(s.tick-e.started)*tickSeconds/e.duration))}
	}
	if t := r.target; t != nil {
		out["target"] = formatID(t.unique)
	}
	if r.attach != nil {
		out["attached_to"] = formatID(*r.attach)
	}
	if l := r.spline; l != nil {
		out["spline"] = object{"name": l.name, "seconds": round3(float64(s.tick-l.started) * tickSeconds), "total": l.total, "points": len(l.points)}
	}
	return out
}
