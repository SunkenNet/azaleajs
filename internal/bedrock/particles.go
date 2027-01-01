package bedrock

import (
	"encoding/json"
	"errors"
	"log"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// The simulation runs in whole ticks with seeds of its own, so a replay shows
// the same particles as the live session.
const (
	maxParticles    = 8192
	maxEmitters     = 1024
	maxEventsPerRun = 512
	tickSeconds     = .05
)

type effects struct {
	programs map[string]*effect
	// broken has the reason for each effect that could not be read.
	broken  map[string]string
	active  []*emitter
	next    uint64
	live    int
	dropped int
	// budget is how many events may still run, and nested tells that one runs.
	budget int
	nested int
	sounds []effectSound
}

type effectSound struct {
	name string
	at   vec
}

type emitter struct {
	id, start uint64
	name      string
	origin    vec
	program   *effect
	// vars are the emitter's variables, which its particles read too.
	vars map[string]value
	rng  *rand.Rand
	// An emitter bound to an actor follows it, or a locator of its model.
	bound   bool
	actor   uint64
	locator string
	offset  vec
	turn    mgl64.Mat4
	turned  bool
	motion  vec

	particles []*particle
	age       float64
	cycle     float64
	lifetime  float64
	pause     float64
	loops     int
	carry     float64
	burst     bool
	emitting  bool
	finished  bool
	closed    bool
	travelled float64
	last      vec
	children  map[string]*emitter
	parent    *emitter
}

type particle struct {
	// seed is for what is drawn at random while rendering, which must not
	// change the simulation.
	seed     uint64
	vars     map[string]value
	born     vec
	offset   [3]float64
	velocity [3]float64
	rotation float64
	spin     float64
	age      float64
	life     float64
	side     float64
	position vec
	heading  [3]float64
	touching bool
}

func (a *assets) loadEffects() effects {
	e := effects{programs: map[string]*effect{}, broken: map[string]string{}}
	maps.Copy(e.programs, a.effects.programs)
	maps.Copy(e.broken, a.effects.broken)
	for _, name := range slices.Sorted(maps.Keys(a.files)) {
		if strings.HasPrefix(name, "particles/") && strings.HasSuffix(name, ".json") {
			e.load(name, a.files[name], a.problem)
		}
	}
	log.Printf("loaded %d effects, %d cannot be read", len(e.programs), len(e.broken))
	return e
}

func (e *effects) load(name string, data []byte, problem func(string, ...any)) {
	id, program, err := parseEffect(data)
	switch {
	case errors.Is(err, errNotAnEffect):
	case err != nil:
		problem("%s: %v", name, err)
		if id != "" && len(e.broken) < maxEffects {
			e.broken[id] = err.Error()
			delete(e.programs, id)
		}
	case len(e.programs) < maxEffects:
		e.programs[id] = program
		delete(e.broken, id)
		if len(program.missing) > 0 {
			problem("%s: uses events that it does not define: %s", name, strings.Join(clipAll(program.missing, 8, 64), ", "))
		}
	}
}

func (e *effects) clear() { e.active, e.live = nil, 0 }

// emit starts an effect and its first particles.
func (s *session) emit(name string, origin vec) *emitter { return s.emitWith(name, origin, nil) }

func (s *session) emitWith(name string, origin vec, setup func(*emitter)) *emitter {
	id := strings.ToLower(name)
	p := s.effects.programs[id]
	if p == nil {
		p = builtinEffects()[id]
	}
	if p == nil {
		if why := s.effects.broken[id]; why != "" {
			s.problem("particle effect %s cannot be read: %s", clip(name, 128), why)
		} else {
			s.problem("particle effect %s is in no pack of the server", clip(name, 128))
		}
		return nil
	}
	if len(s.active) >= maxEmitters {
		s.dropped++
		return nil
	}
	s.next++
	e := &emitter{id: s.next, start: s.tick, name: name, origin: finiteVec(origin), program: p, vars: map[string]value{},
		rng: rand.New(rand.NewPCG(42, s.next)), turn: mgl64.Ident4()}
	if setup != nil {
		setup(e)
	}
	e.last = e.origin
	s.active = append(s.active, e)
	e.begin(s)
	return e
}

func (e *emitter) randomize() {
	for i := range 4 {
		e.vars["emitter_random_"+string(rune('1'+i))] = num(e.rng.Float64())
	}
}

func (e *emitter) scope(s *session) *scope {
	return &scope{host: s.emitterHost(e), variables: e.vars, rng: e.rng}
}

// An emitter's own expressions see its actor's queries, if it has one.
func (s *session) emitterHost(e *emitter) molangHost {
	h := &effectHost{s: s, e: e}
	if a := s.actors[e.actor]; e.bound && a != nil && a.animator != nil && a.animator.view != nil {
		h.actor = &actorHost{m: a.animator, a: a.animator.view}
	}
	return h
}

// effectHost answers what an effect asks about itself, and hands the rest to
// the actor it is bound to.
type effectHost struct {
	s     *session
	e     *emitter
	actor *actorHost
	at    *vec
}

func (h *effectHost) where() vec {
	if h.at != nil {
		return *h.at
	}
	return h.e.origin
}

func (h *effectHost) query(name string, args []value) value {
	switch name {
	case "effect_emitter_count", "effect_particle_count":
		emitters, particles := 0, 0
		for _, e := range h.s.active {
			if e.program == h.e.program {
				emitters++
				particles += len(e.particles)
			}
		}
		if name == "effect_emitter_count" {
			return num(float64(emitters))
		}
		return num(float64(particles))
	case "total_emitter_count":
		return num(float64(len(h.s.active)))
	case "total_particle_count":
		return num(float64(h.s.live))
	case "distance_from_camera":
		eye, _, _ := h.s.eye()
		return num(float64(h.where().Sub(eye).Len()))
	case "is_in_water", "is_in_lava":
		p := h.where()
		return boolean(h.s.liquidAt(floor(p[0]), floor(p[1]), floor(p[2])) == strings.TrimPrefix(name, "is_in_"))
	case "life_time":
		if h.actor == nil {
			return num(h.e.age)
		}
	case "surface_particle_color", "surface_particle_texture_coordinate", "surface_particle_texture_size":
		return value{}
	}
	if h.actor != nil {
		return h.actor.query(name, args)
	}
	if v, ok := h.s.worldQuery(name, args); ok {
		return v
	}
	return value{}
}
func (h *effectHost) resource(kind, name string) value {
	if h.actor != nil {
		return h.actor.resource(kind, name)
	}
	return value{}
}
func (h *effectHost) array(string, value) value { return value{} }

func (e *emitter) begin(s *session) {
	e.randomize()
	e.vars["emitter_age"], e.vars["emitter_lifetime"] = num(0), num(0)
	e.vars["entity_scale"] = num(1)
	if a := s.actors[e.actor]; e.bound && a != nil {
		e.vars["entity_scale"] = num(a.scale())
	}
	e.program.start.eval(e.scope(s))
	e.startLoop(s)
	if s.nested == 0 {
		s.budget = maxEventsPerRun
	}
	s.runEvents(e, nil, e.program.emitterEvents.create, e.origin)
	e.advance(s, 0)
}

func (e *emitter) startLoop(s *session) {
	p, sc := e.program, e.scope(s)
	e.cycle, e.burst, e.pause = 0, false, 0
	e.lifetime = 10
	switch p.lifetime {
	case lifetimeOnce, lifetimeLooping:
		e.lifetime = max(0, orNumber(p.active, sc, 10))
		e.pause = max(0, orNumber(p.sleep, sc, 0))
	case lifetimeExpression:
		e.lifetime = 0
	}
	e.vars["emitter_lifetime"] = num(e.lifetime)
}

// stepEffects moves every emitter and particle on by one tick.
func (s *session) stepEffects() {
	s.budget = maxEventsPerRun
	// Events may start more emitters, which begin with their own first step.
	running := len(s.active)
	for _, e := range s.active[:running] {
		e.advance(s, tickSeconds)
	}
	kept := s.active[:0]
	s.live = 0
	for _, e := range s.active {
		if !e.finished || len(e.particles) > 0 {
			kept = append(kept, e)
			s.live += len(e.particles)
		} else {
			e.closed = true
		}
	}
	clear(s.active[len(kept):])
	s.active = kept
	for _, sound := range s.effects.sounds {
		s.playAt(sound.name, sound.at, 1, 1)
	}
	s.effects.sounds = nil
}

func (e *emitter) advance(s *session, dt float64) {
	if e.actorGone(s) {
		e.stop(s)
	}
	p := e.program
	before := e.cycle
	e.age += dt
	e.cycle += dt
	if !e.finished && p.lifetime == lifetimeLooping && e.cycle >= e.lifetime+e.pause-1e-9 && dt > 0 {
		e.loops++
		e.randomize()
		rest := e.cycle - (e.lifetime + e.pause)
		e.startLoop(s)
		e.cycle, before = max(0, rest), -1
	}
	e.vars["emitter_age"] = num(e.cycle)
	sc := e.scope(s)
	for i := range p.curves {
		e.vars[p.curves[i].name] = num(p.curves[i].value(sc))
	}
	p.update.eval(sc)
	// Particles that were there move first, so new ones start at age zero.
	e.moveParticles(s, dt)
	if e.finished {
		return
	}
	e.emitting = e.cycle < e.lifetime
	switch p.lifetime {
	case lifetimeExpression:
		e.emitting = orNumber(p.while, sc, 1) != 0
		if orNumber(p.until, sc, 0) != 0 {
			// Over at once, like the dust of a sculk sensor: its one burst comes all the same.
			if e.emitting && p.rate == rateInstant {
				e.spawnDue(s, dt)
			}
			e.stop(s)
			return
		}
	case lifetimeOnce:
		// An effect whose life ends at once still gets its first burst.
		if e.cycle >= e.lifetime-1e-9 && dt > 0 {
			e.spawnDue(s, e.lifetime-before)
			e.stop(s)
			return
		}
		e.emitting = true
	}
	for _, t := range p.emitterEvents.timeline {
		if t.at <= e.cycle+1e-9 && (t.at > before+1e-9 || dt == 0 && t.at == 0) {
			s.runEvents(e, nil, t.events, e.origin)
		}
	}
	e.travel(s)
	if e.emitting {
		e.spawnDue(s, dt)
	}
}

func (e *emitter) actorGone(s *session) bool {
	if !e.bound || e.finished {
		return false
	}
	return e.actor != s.data.EntityRuntimeID && s.actors[e.actor] == nil
}

func (e *emitter) stop(s *session) {
	if e.finished {
		return
	}
	e.finished, e.emitting = true, false
	s.runEvents(e, nil, e.program.emitterEvents.expire, e.origin)
}

func (e *emitter) travel(s *session) {
	moved := float64(e.origin.Sub(e.last).Len())
	e.last = e.origin
	if moved == 0 {
		return
	}
	from := e.travelled
	e.travelled += moved
	for _, d := range e.program.travel {
		if d.every > from && d.every <= e.travelled {
			s.runEvents(e, nil, d.events, e.origin)
		}
	}
	for _, d := range e.program.travelLoop {
		times := int(math.Floor(e.travelled/d.every) - math.Floor(from/d.every))
		for range min(times, 16) {
			s.runEvents(e, nil, d.events, e.origin)
		}
	}
}

func (e *emitter) spawnDue(s *session, dt float64) {
	p := e.program
	switch p.rate {
	case rateInstant:
		if !e.burst {
			e.burst = true
			e.spawn(s, int(max(0, min(maxParticles, orNumber(p.count, e.scope(s), 10)))), nil)
		}
	case rateSteady:
		limit := int(max(0, min(maxParticles, orNumber(p.cap, e.scope(s), 50))))
		e.carry += max(0, dt) * max(0, min(1e5, orNumber(p.perSecond, e.scope(s), 1)))
		n := int(e.carry + 1e-9)
		e.carry -= float64(n)
		e.spawn(s, min(n, limit-len(e.particles)), nil)
	}
}

type placedParticle struct {
	at       vec
	velocity *[3]float64
}

func (e *emitter) spawn(s *session, n int, placed *placedParticle) {
	for i := range n {
		if s.live >= maxParticles {
			s.dropped += n - i
			return
		}
		e.addParticle(s, placed)
	}
}

func (e *emitter) addParticle(s *session, placed *placedParticle) {
	p := e.program
	x := &particle{seed: e.rng.Uint64(), vars: map[string]value{}, born: e.origin}
	for i := range 4 {
		x.vars["particle_random_"+string(rune('1'+i))] = num(e.rng.Float64())
	}
	x.vars["particle_age"] = num(0)
	sc := x.scope(s, e)
	x.life = math.Inf(1)
	if p.maxLife != nil {
		x.life = max(0, orNumber(p.maxLife, sc, 0))
		x.vars["particle_lifetime"] = num(x.life)
	}
	offset, direction := p.shape.sample(e, s, sc)
	if placed != nil {
		x.born, offset = placed.at, [3]float64{}
	}
	x.offset = offset
	switch {
	case p.velocity != nil:
		x.velocity = evalTriple(*p.velocity, sc)
	case p.speed != nil:
		speed := orNumber(p.speed, sc, 0)
		for i := range 3 {
			x.velocity[i] = direction[i] * speed
		}
	}
	if placed != nil && placed.velocity != nil {
		for i := range 3 {
			x.velocity[i] += placed.velocity[i]
		}
	}
	if p.local.Velocity {
		for i := range 3 {
			x.velocity[i] += float64(e.motion[i])
		}
	}
	// World space keeps how the emitter was turned at the start.
	if e.turned && !p.local.Rotation {
		x.offset, x.velocity = turn(e.turn, x.offset), turn(e.turn, x.velocity)
	}
	x.rotation, x.spin = orNumber(p.spin, sc, 0), orNumber(p.spinRate, sc, 0)
	x.heading = x.velocity
	for i := range p.curves {
		x.vars[p.curves[i].name] = num(p.curves[i].value(sc))
	}
	p.particleUpdate.eval(sc)
	p.particleRender.eval(sc)
	x.place(s, e, sc, 0)
	e.particles = append(e.particles, x)
	s.live++
	s.runEvents(e, x, p.particleEvents.create, x.position)
	e.particleTimeline(s, x, -1, 0)
}

func turn(m mgl64.Mat4, v [3]float64) [3]float64 {
	return [3]float64(m.Mul4x1(mgl64.Vec4{v[0], v[1], v[2], 0}).Vec3())
}

func (x *particle) scope(s *session, e *emitter) *scope {
	h := s.emitterHost(e)
	if eh, ok := h.(*effectHost); ok {
		eh.at = &x.position
	}
	return &scope{host: h, variables: x.vars, parent: e.vars, rng: e.rng}
}

// place works out where a particle is from its own motion and its emitter.
func (x *particle) place(s *session, e *emitter, sc *scope, dt float64) {
	p := e.program
	at := x.offset
	if p.parametric != nil {
		relative := evalTriple(p.parametric.position, sc)
		for i := range 3 {
			at[i] += relative[i]
		}
		if p.parametric.rotation != nil {
			x.rotation = orNumber(p.parametric.rotation, sc, 0)
		}
		if p.parametric.direction != nil {
			x.heading = evalTriple(*p.parametric.direction, sc)
		}
	}
	base := x.born
	if p.local.Position {
		base = e.origin
		if p.local.Rotation && e.turned {
			at = turn(e.turn, at)
		}
	}
	previous := x.position
	x.position = finiteVec(vec{base[0] + float32(at[0]), base[1] + float32(at[1]), base[2] + float32(at[2])})
	if p.parametric != nil && p.parametric.direction == nil && dt > 0 {
		for i := range 3 {
			x.heading[i] = float64(x.position[i]-previous[i]) / dt
		}
	} else if p.parametric == nil {
		x.heading = x.velocity
		if p.local.Rotation && e.turned {
			x.heading = turn(e.turn, x.velocity)
		}
	}
}

func (e *emitter) moveParticles(s *session, dt float64) {
	if dt <= 0 {
		return
	}
	p := e.program
	kept := e.particles[:0]
	for _, x := range e.particles {
		before := x.age
		x.age += dt
		x.vars["particle_age"] = num(x.age)
		sc := x.scope(s, e)
		for i := range p.curves {
			x.vars[p.curves[i].name] = num(p.curves[i].value(sc))
		}
		// A frame is drawn for each tick, so what runs in a frame runs here.
		p.particleUpdate.eval(sc)
		p.particleRender.eval(sc)
		alive := x.age < x.life-1e-9 && orNumber(p.expire, sc, 0) == 0
		if alive {
			alive = x.move(s, e, sc, dt)
			x.place(s, e, sc, dt)
			alive = alive && x.allowed(s, e)
		}
		e.particleTimeline(s, x, before, x.age)
		if !alive {
			s.live--
			s.runEvents(e, x, p.particleEvents.expire, x.position)
			continue
		}
		kept = append(kept, x)
	}
	clear(e.particles[len(kept):])
	e.particles = kept
}

func (e *emitter) particleTimeline(s *session, x *particle, from, to float64) {
	for _, t := range e.program.particleEvents.timeline {
		if t.at > from+1e-9 && t.at <= to+1e-9 {
			s.runEvents(e, x, t.events, x.position)
		}
	}
}

// integrate is the exact step for constant acceleration and linear drag, so
// the path does not depend on the length of a tick.
func integrate(velocity, acceleration, drag, dt float64) (moved, next float64) {
	if math.Abs(drag) < 1e-6 {
		return (velocity + .5*acceleration*dt) * dt, velocity + acceleration*dt
	}
	f := -math.Expm1(-drag*dt) / drag
	return velocity*f + acceleration*(dt-f)/drag, velocity + (acceleration-drag*velocity)*f
}

func (x *particle) move(s *session, e *emitter, sc *scope, dt float64) bool {
	p := e.program
	var acceleration [3]float64
	var drag, spinAccel, spinDrag float64
	if d := p.dynamic; d != nil {
		acceleration = evalTriple(d.acceleration, sc)
		drag, spinAccel, spinDrag = orNumber(d.drag, sc, 0), orNumber(d.spinAccel, sc, 0), orNumber(d.spinDrag, sc, 0)
	}
	turned, spin := integrate(x.spin, spinAccel, spinDrag, dt)
	x.rotation, x.spin = finite(x.rotation+turned), finite(spin)
	if p.parametric != nil {
		return true
	}
	collide := p.collision != nil && orNumber(p.collision.enabled, sc, 1) != 0
	x.touching = false
	for axis := range 3 {
		moved, next := integrate(x.velocity[axis], acceleration[axis], drag, dt)
		x.velocity[axis] = max(-1e6, min(1e6, finite(next)))
		moved = max(-1e4, min(1e4, finite(moved)))
		if collide && moved != 0 {
			if !x.collide(s, e, axis, moved, dt) {
				return false
			}
			continue
		}
		x.offset[axis] += moved
	}
	return true
}

// collide moves a particle along one axis until it meets a block. It reports
// false for a particle that ends there.
func (x *particle) collide(s *session, e *emitter, axis int, moved, dt float64) bool {
	c := e.program.collision
	base := x.born
	if e.program.local.Position {
		base = e.origin
	}
	var at [3]float64
	for i := range 3 {
		at[i] = float64(base[i]) + x.offset[i]
	}
	free, hit := s.sweep(at, axis, moved, c.radius)
	x.offset[axis] += free
	if !hit {
		return true
	}
	x.touching = true
	speed := math.Sqrt(x.velocity[0]*x.velocity[0] + x.velocity[1]*x.velocity[1] + x.velocity[2]*x.velocity[2])
	for _, ev := range c.events {
		if speed >= ev.speed {
			s.runEvents(e, x, []string{ev.event}, vec{float32(at[0]), float32(at[1]), float32(at[2])})
		}
	}
	if c.expire {
		return false
	}
	x.velocity[axis] *= -c.bounce
	slow := c.drag * dt
	for i := range 3 {
		if i != axis {
			x.velocity[i] = math.Copysign(max(0, math.Abs(x.velocity[i])-slow), x.velocity[i])
		}
	}
	return true
}

// allowed checks the kill plane and the blocks a particle may be in.
func (x *particle) allowed(s *session, e *emitter) bool {
	p := e.program
	if k := p.killPlane; k != nil {
		r := x.position.Sub(e.origin)
		side := k[0]*float64(r[0]) + k[1]*float64(r[1]) + k[2]*float64(r[2]) + k[3]
		if x.side*side < 0 {
			return false
		}
		if side != 0 {
			x.side = side
		}
	}
	if p.expireIn == nil && p.expireOut == nil {
		return true
	}
	name := shortName(s.names[s.block(floor(x.position[0]), floor(x.position[1]), floor(x.position[2]))])
	return !p.expireIn[name] && (p.expireOut == nil || p.expireOut[name])
}

func (v emitterShape) sample(e *emitter, s *session, sc *scope) (offset, direction [3]float64) {
	center := evalTriple(v.offset, sc)
	var p mgl64.Vec3
	switch v.kind {
	case "sphere":
		radius := orNumber(v.radius, sc, 1)
		if !v.surface {
			radius *= math.Cbrt(e.rng.Float64())
		}
		p = randomDirection(e.rng).Mul(radius)
	case "disc":
		radius := orNumber(v.radius, sc, 1)
		if !v.surface {
			radius *= math.Sqrt(e.rng.Float64())
		}
		normal := mgl64.Vec3{0, 1, 0}
		if v.normal[0] != nil {
			if n := mgl64.Vec3(evalTriple(v.normal, sc)); n.Len() > 1e-9 {
				normal = n.Normalize()
			}
		}
		right := normal.Cross(mgl64.Vec3{1, 0, 0})
		if math.Abs(normal[0]) > .9 {
			right = normal.Cross(mgl64.Vec3{0, 0, 1})
		}
		right = right.Normalize()
		sin, cos := math.Sincos(2 * math.Pi * e.rng.Float64())
		p = right.Mul(radius * cos).Add(normal.Cross(right).Mul(radius * sin))
	case "box", "entity_aabb":
		half := evalTriple(v.half, sc)
		if v.kind == "entity_aabb" {
			half = [3]float64{}
			if w, h, ok := e.actorSize(s); ok {
				half = [3]float64{w / 2, h / 2, w / 2}
				center[1] += h / 2
			}
		}
		for i, h := range half {
			p[i] = (2*e.rng.Float64() - 1) * h
		}
		if v.surface {
			// Choose a side by its area.
			area := [3]float64{half[1] * half[2], half[0] * half[2], half[0] * half[1]}
			pick := e.rng.Float64() * (area[0] + area[1] + area[2])
			for i, a := range area {
				if pick < a || i == 2 {
					p[i] = math.Copysign(half[i], p[i])
					break
				}
				pick -= a
			}
		}
	}
	direction = [3]float64(p)
	if l := p.Len(); l > 1e-9 {
		direction = [3]float64(p.Mul(1 / l))
	} else {
		direction = [3]float64(randomDirection(e.rng))
	}
	if v.inwards {
		for i := range direction {
			direction[i] = -direction[i]
		}
	}
	if v.direction != nil {
		direction = evalTriple(*v.direction, sc)
		if d := mgl64.Vec3(direction); d.Len() > 1e-9 {
			direction = [3]float64(d.Normalize())
		}
	}
	for i := range 3 {
		offset[i] = center[i] + p[i]
	}
	return offset, direction
}

func (e *emitter) actorSize(s *session) (float64, float64, bool) {
	if !e.bound {
		return 0, 0, false
	}
	a := s.actorOrSelf(e.actor)
	if a == nil {
		return 0, 0, false
	}
	return float64(a.Width), float64(a.Height), true
}

func randomDirection(rng *rand.Rand) mgl64.Vec3 {
	y := 2*rng.Float64() - 1
	sin, cos := math.Sincos(2 * math.Pi * rng.Float64())
	r := math.Sqrt(1 - y*y)
	return mgl64.Vec3{r * cos, y, r * sin}
}

// runEvents runs events of an effect at a place, within a budget that ends
// effects which start each other without end.
func (s *session) runEvents(e *emitter, x *particle, names []string, at vec) {
	for _, name := range names {
		if ev := e.program.events[name]; ev != nil {
			s.runEvent(e, x, ev, at)
		}
	}
}

func (s *session) runEvent(e *emitter, x *particle, ev *effectEvent, at vec) {
	if s.budget <= 0 {
		s.problem("particle effect %s: more than %d events in a tick", clip(e.name, 128), maxEventsPerRun)
		return
	}
	s.budget--
	s.nested++
	defer func() { s.nested-- }()
	for _, next := range ev.sequence {
		s.runEvent(e, x, next, at)
	}
	if len(ev.randomize) > 0 {
		total := 0.0
		for _, w := range ev.randomize {
			total += w.weight
		}
		pick := e.rng.Float64() * total
		for i, w := range ev.randomize {
			if pick < w.weight || i == len(ev.randomize)-1 {
				s.runEvent(e, x, w.event, at)
				break
			}
			pick -= w.weight
		}
	}
	if ev.script != nil {
		sc := e.scope(s)
		if x != nil {
			sc = x.scope(s, e)
		}
		ev.script.eval(sc)
	}
	if ev.sound != "" && len(s.effects.sounds) < 64 {
		s.effects.sounds = append(s.effects.sounds, effectSound{ev.sound, at})
	}
	if ev.log != "" {
		log.Printf("effect %s at %v: %s", printable(clip(e.name, 128)), at, printable(clip(ev.log, 512)))
	}
	if ev.effect != "" {
		s.childEffect(e, x, ev, at)
	}
}

func (s *session) childEffect(e *emitter, x *particle, ev *effectEvent, at vec) {
	before := func(child *emitter) {
		if ev.before != nil {
			ev.before.eval(child.scope(s))
		}
	}
	switch ev.kind {
	case "emitter":
		s.emitWith(ev.effect, at, before)
	case "emitter_bound":
		s.emitWith(ev.effect, at, func(child *emitter) {
			child.bound, child.actor, child.locator, child.offset = e.bound, e.actor, e.locator, e.offset
			child.turn, child.turned = e.turn, e.turned
			before(child)
		})
	default:
		// One emitter collects the particles that this event makes.
		child := e.children[ev.effect]
		if child == nil || child.closed {
			if child = s.emitWith(ev.effect, at, before); child == nil {
				return
			}
			if e.children == nil {
				e.children = map[string]*emitter{}
			}
			e.children[ev.effect] = child
		} else {
			before(child)
		}
		limit := int(max(0, min(maxParticles, orNumber(child.program.cap, child.scope(s), 50))))
		if len(child.particles) >= limit {
			return
		}
		placed := &placedParticle{at: at}
		if ev.kind == "particle_with_velocity" && x != nil {
			velocity := x.velocity
			placed.velocity = &velocity
		}
		child.spawn(s, 1, placed)
	}
}

const maxEffectVariables = 256

// A server sends the variables of an effect as a list of names and typed
// values, where a structure is a list again, or as a plain object.
func readVariables(raw []byte) (map[string]value, error) {
	out := map[string]value{}
	if len(raw) == 0 {
		return out, nil
	}
	if len(raw) > 1<<16 {
		return nil, errors.New("more than 64 KiB of variables")
	}
	var sent any
	if err := json.Unmarshal(raw, &sent); err != nil {
		return nil, err
	}
	var add func(name string, v any, depth int)
	add = func(name string, v any, depth int) {
		if depth > 8 || len(out) >= maxEffectVariables {
			return
		}
		switch x := v.(type) {
		case float64:
			out[name] = num(finite(x))
		case bool:
			out[name] = boolean(x)
		case string:
			out[name] = text(clip(x, 1024))
		case map[string]any:
			if kind, typed := x["type"].(string); typed {
				if inner, has := x["value"]; has {
					if list, ok := inner.([]any); ok && strings.Contains(kind, "array") {
						for _, item := range list {
							if m, ok := item.(map[string]any); ok {
								member, _ := m["name"].(string)
								add(name+"."+strings.TrimPrefix(strings.ToLower(clip(member, 128)), "."), m["value"], depth+1)
							}
						}
						return
					}
					add(name, inner, depth+1)
					return
				}
			}
			for k, item := range x {
				add(name+"."+strings.TrimPrefix(strings.ToLower(clip(k, 128)), "."), item, depth+1)
			}
		case []any:
			for i, axis := range []string{"x", "y", "z", "w"} {
				if i < len(x) {
					add(name+"."+axis, x[i], depth+1)
				}
			}
		}
	}
	plainName := func(name string) string {
		name = strings.ToLower(clip(name, 256))
		return strings.TrimPrefix(strings.TrimPrefix(name, "variable."), "v.")
	}
	switch x := sent.(type) {
	case []any:
		for _, item := range x {
			if m, ok := item.(map[string]any); ok {
				name, _ := m["name"].(string)
				add(plainName(name), m["value"], 0)
			}
		}
	case map[string]any:
		for name, v := range x {
			add(plainName(name), v, 0)
		}
	}
	return out, nil
}

func (s *session) spawnEffect(p *packet.SpawnParticleEffect) {
	if int32(p.Dimension) != s.data.Dimension {
		return
	}
	raw, _ := p.MoLangVariables.Value()
	vars, err := readVariables(raw)
	if err != nil {
		s.problem("variables of particle effect %s: %v", clip(p.ParticleName, 128), err)
	}
	origin := finiteVec(p.Position)
	var bound *actor
	if p.EntityUniqueID != -1 {
		if p.EntityUniqueID == s.data.EntityUniqueID {
			bound = s.self()
		} else {
			bound = s.byUnique(p.EntityUniqueID)
		}
		if bound == nil {
			s.problem("particle effect %s: no entity %d to attach it to", clip(p.ParticleName, 128), p.EntityUniqueID)
			return
		}
	}
	at := origin
	if bound != nil {
		at = s.feetOf(bound).Add(origin)
	}
	s.emitWith(p.ParticleName, at, func(e *emitter) {
		maps.Copy(e.vars, vars)
		if bound != nil {
			e.bound, e.actor, e.offset = true, bound.ID, origin
		}
	})
	if s.tracer != nil {
		in := emitInput{Name: p.ParticleName, Origin: at, Tick: s.tick, Variables: raw, Offset: origin}
		if bound != nil {
			in.Bound, in.Actor = true, bound.ID
		}
		s.tracer.emits = append(s.tracer.emits, in)
	}
}

// feetOf is where an entity stands as it is drawn.
func (s *session) feetOf(a *actor) vec {
	if a == s.own {
		return s.pos.Sub(vec{0, eyeHeight, 0})
	}
	if a.placed {
		return a.shown
	}
	return a.Position
}

func (s *session) receiveEffects(pk packet.Packet) (bool, error) {
	switch p := pk.(type) {
	case *packet.SpawnParticleEffect:
		s.spawnEffect(p)
	case *packet.LevelEvent:
		s.levelEvent(p.EventType, finiteVec(p.Position), p.EventData)
	case *packet.LevelEventGeneric:
		s.genericEvent(p)
	case *packet.PrimitiveShapes:
		s.setShapes(p.Shapes)
	case *packet.ClientBoundDebugRenderer:
		s.debugMarker(p)
	default:
		return false, nil
	}
	return true, nil
}

// The particles of the state: each emitter with a few of its particles.
func (s *session) particleState() object {
	list := []object{}
	live := 0
	for _, e := range s.active {
		n := min(4, len(e.particles))
		sample := make([]vec, n)
		details := make([]object, n)
		for i, x := range e.particles[:n] {
			look := e.appearance(s, x)
			sample[i] = x.position
			details[i] = object{"position": x.position, "velocity": x.velocity, "age": round3(x.age), "rotation": round3(x.rotation),
				"size": look.size, "color": look.color, "uv": look.uv, "uv_size": look.span, "touching": x.touching}
			if !math.IsInf(x.life, 0) {
				details[i]["lifetime"] = round3(x.life)
			}
		}
		row := object{"effect": e.name, "id": e.id, "position": e.origin, "age": float64(s.tick-e.start) / 20, "count": len(e.particles), "sample": sample,
			"particles": details, "emitting": e.emitting, "loops": e.loops, "material": e.program.material, "texture": e.program.texture,
			"facing": e.program.billboard.facing, "variables": plainValues(e.vars)}
		if e.bound {
			row["actor"] = e.actor
		}
		list = append(list, row)
		live += len(e.particles)
	}
	return object{"frame": s.tick, "live": live, "instances": live, "emitters": list, "dropped": s.dropped, "effects": len(s.programs), "broken": s.broken}
}

func plainValues(vars map[string]value) map[string]any {
	out := make(map[string]any, len(vars))
	for k, v := range vars {
		if v.str {
			out[k] = v.s
		} else {
			out[k] = finite(v.n)
		}
	}
	return out
}
