package pathfinder

import (
	"cmp"
	"slices"

	"azaleajs/internal/core"
	"azaleajs/internal/inventory"
	"azaleajs/internal/physics"
	"azaleajs/internal/world"
)

// SimulationBot is a Bot that the simulation executor can copy into a
// simulation and turn without a look event. The client implements it.
type SimulationBot interface {
	Bot
	// ViewBody runs fn with the bot's physics state, which fn must not keep
	// or change.
	ViewBody(fn func(*physics.Body))
	SetDirection(yRot, xRot float32)
}

// SetSimulationExecution switches to azalea's simulation execution engine,
// SimulationPathfinderExecutionPlugin: before following a path it simulates
// sprint-jumping straight to nodes up to 20 ahead and, if one works, does
// that instead of executing the moves one by one. That smooths the path and
// sprint-jumps without failing jumps, at the cost of more work per tick.
// Bots that are not SimulationBots keep the default engine.
func (p *Pathfinder) SetSimulationExecution(on bool) {
	p.mu.Lock()
	p.simulationExecution = on
	p.mu.Unlock()
}

// SimulatingPathOpts is the straight run to a node ahead that a simulation
// found to work.
type SimulatingPathOpts struct {
	Start, Target           core.BlockPos
	Jumping                 bool
	JumpUntilTargetDistance float64
	JumpAfterStartDistance  float64
	Sprinting               bool
	YRot                    float32
}

// simulatingPathState is azalea's SimulatingPathState component: a nil
// *simulatingPathState is the component absent, and a nil simulated is its
// Fail variant.
type simulatingPathState struct {
	simulated *SimulatingPathOpts
}

func (s *simulatingPathState) asSimulated() (*SimulatingPathOpts, bool) {
	if s == nil || s.simulated == nil {
		return nil, false
	}
	return s.simulated, true
}

func (p *Pathfinder) tickExecutePathSimulated(bot SimulationBot) {
	e := p.executing
	e.TicksSinceLastNodeReached++

	state := p.simState
	if e.TicksSinceLastNodeReached == 1 {
		// reset only at the end of the simulated run, or when its target is
		// no longer in the path, for performance
		if s, ok := state.asSimulated(); ok {
			if s.Target == e.LastReachedNode || !slices.ContainsFunc(e.Path, func(edge PathEdge) bool { return edge.Target == s.Target }) {
				state = nil
			}
		} else {
			state = nil
		}
	}

	if state == nil {
		var player *physics.Body
		bot.ViewBody(func(b *physics.Body) { player = b.Clone() })
		state = runSimulations(e, bot.World(), bot.Menu(), player)
		p.simState = state
	}

	s, ok := state.asSimulated()
	if !ok {
		executeNextMove(e, bot)
		return
	}

	bot.SetDirection(s.YRot, 0)
	var wasSprinting bool
	bot.ViewBody(func(b *physics.Body) {
		if b.Player != nil {
			wasSprinting = b.Player.Movement.WasSprinting
		}
	})
	switch {
	case s.Sprinting:
		bot.Sprint(physics.SprintForward)
	case wasSprinting:
		// letting go for a tick is needed to start walking
		bot.Walk(physics.WalkNone)
	default:
		bot.Walk(physics.WalkForward)
	}
	position := bot.Position()
	if s.Jumping &&
		s.Target.Center().HorizontalDistanceSquaredTo(position) > float64(s.JumpUntilTargetDistance*s.JumpUntilTargetDistance) &&
		s.Start.Center().HorizontalDistanceSquaredTo(position) > float64(s.JumpAfterStartDistance*s.JumpAfterStartDistance) {
		bot.Jump()
	}
}

func runSimulations(e *ExecutingPath, w *world.World, menu *inventory.Menu, player *physics.Body) *simulatingPathState {
	swimming := player.Physics.IsInWater()
	sim := newMoveSimulation(w, menu, player)

	// skipping more than 50 nodes would break the executing path limit in
	// gotoListener
	for _, nodesAhead := range []int{20, 15, 10, 5, 4, 3, 2, 1, 0} {
		if nodesAhead+1 >= len(e.Path) {
			// the last node has stricter checks, so it is never simulated to
			continue
		}

		type result struct {
			opts  SimulatingPathOpts
			ticks int
		}
		var results []result

		simulatingTo := e.Path[nodesAhead]
		yRot := DirectionLookingAt(player.Position, simulatingTo.Target.Center()).YRot

		for _, jumpUntilTargetDistance := range []float64{0, 1, 3} {
			for _, jumpAfterStartDistance := range []float64{0, 0.5} {
				for _, jumping := range []bool{true, false} {
					if !jumping && (jumpUntilTargetDistance != 0 || jumpAfterStartDistance != 0) {
						continue
					}
					if swimming {
						if jumpUntilTargetDistance > 0 || jumpAfterStartDistance > 0 {
							continue
						}
					} else if jumpUntilTargetDistance == 0 {
						continue
					}

					// walking is left out, as it rarely helps
					opts := SimulatingPathOpts{
						Start:                   player.Position.BlockPos(),
						Target:                  simulatingTo.Target,
						Jumping:                 jumping,
						JumpUntilTargetDistance: jumpUntilTargetDistance,
						JumpAfterStartDistance:  jumpAfterStartDistance,
						Sprinting:               true,
						YRot:                    yRot,
					}
					timeoutTicks := nodesAhead*4 + 20
					if swimming {
						timeoutTicks = nodesAhead*12 + 20
					}
					success, ticks := runOneSimulation(sim, player, opts, e, nodesAhead, timeoutTicks)
					if success {
						results = append(results, result{opts, ticks})
					}
				}
			}
		}

		if len(results) > 0 {
			fastest := slices.MinFunc(results, func(a, b result) int { return cmp.Compare(a.ticks, b.ticks) })
			return &simulatingPathState{simulated: &fastest.opts}
		}
	}

	return &simulatingPathState{}
}

func runOneSimulation(sim *moveSimulation, player *physics.Body, opts SimulatingPathOpts, e *ExecutingPath, nodesAhead, timeoutTicks int) (bool, int) {
	simulatingTo := e.Path[nodesAhead]
	start := player.Position.BlockPos()
	sim.reset(player)
	sim.runUpdateSchedule()

	target := simulatingTo.Target
	success := false
	totalTicks := 0

	for ticks := 1; ticks <= timeoutTicks; ticks++ {
		position := sim.Position()
		ph := sim.Physics()

		if ph.HorizontalCollision || ph.IsInLava() || (ph.Velocity.Y < -0.7 && !ph.IsInWater()) {
			break
		}

		if simulatingTo.Move.IsReached(IsReachedCtx{Target: target, Start: start, Position: position, Physics: ph}) {
			success = true
			totalTicks = ticks
			break
		}

		sim.body.Look = sim.body.Look.Update(core.NewLookDirection(opts.YRot, 0))
		switch {
		case opts.Sprinting:
			sim.Sprint(physics.SprintForward)
		case sim.body.Player.Movement.WasSprinting:
			// letting go for a tick is needed to start walking
			sim.Walk(physics.WalkNone)
		default:
			sim.Walk(physics.WalkForward)
		}
		if opts.Jumping &&
			target.Center().HorizontalDistanceSquaredTo(position) > float64(opts.JumpUntilTargetDistance*opts.JumpUntilTargetDistance) &&
			start.Center().HorizontalDistanceSquaredTo(position) > float64(opts.JumpAfterStartDistance*opts.JumpAfterStartDistance) {
			sim.Jump()
		}

		sim.tick()
	}

	if !success {
		return false, totalTicks
	}

	// check that the run is safe by going on to the next node
	next := e.Path[nodesAhead+1]
	for range 30 {
		// counted so that sorting by ticks stays fair
		totalTicks++

		ph := sim.Physics()
		if ph.HorizontalCollision {
			// the run made us hit a wall
			break
		}
		if ph.Velocity.Y < -0.7 && !ph.IsInWater() {
			break
		}

		_, mining := sim.Mining()
		next.Move.Execute(&ExecuteCtx{
			Target:            next.Target,
			Start:             target,
			Position:          sim.Position(),
			Physics:           ph,
			IsCurrentlyMining: mining,
			// a simulation must not change the world
			CanMine: false,
			World:   sim.world,
			Menu:    sim.menu,
			Bot:     sim,
		})

		sim.tick()

		if next.Move.IsReached(IsReachedCtx{Target: next.Target, Start: target, Position: sim.Position(), Physics: sim.Physics()}) {
			return true, totalTicks
		}
	}
	return false, totalTicks
}

// moveSimulation is azalea's pathfinder Simulation as the simulation
// executor uses it: one player in the bot's world, moved by the client's
// movement systems. It changes nothing in the world, so of the client's
// systems only those that move the player are run: the move events, the
// physics, and jumping once.
type moveSimulation struct {
	world *world.World
	env   physics.Env
	menu  *inventory.Menu

	body        *physics.Body
	jumpingOnce bool
	events      []func()
}

func newMoveSimulation(w *world.World, menu *inventory.Menu, player *physics.Body) *moveSimulation {
	s := &moveSimulation{world: w, env: physics.Env{World: w}, menu: menu}
	s.reset(player)
	return s
}

// reset puts a new player in the simulation, as azalea's
// SimulatedPlayerBundle spawns it: the bot's position, physics, movement
// state, look direction and attributes on a freshly spawned player.
func (s *moveSimulation) reset(player *physics.Body) {
	from := player.Clone()
	b := physics.NewPlayer(from.Position)
	b.Physics = from.Physics
	b.Look = from.Look
	b.Attributes = from.Attributes
	if from.Player != nil {
		b.Player.Movement = from.Player.Movement
		b.Player.CanGlide = from.Player.CanGlide
	}
	s.body = b
	s.jumpingOnce = false
	s.events = nil
}

// runUpdateSchedule handles the events written since the last frame, then
// runs the physics part of the Update schedule.
func (s *moveSimulation) runUpdateSchedule() {
	events := s.events
	s.events = nil
	for _, apply := range events {
		apply()
	}
	physics.Update(s.env, s.body)
}

// tick is a frame and a game tick, in the client's order.
func (s *moveSimulation) tick() {
	s.runUpdateSchedule()
	b := s.body
	physics.LoadedStage(s.env, b)
	physics.MovementStage(s.env, b)
	if s.jumpingOnce && b.Jumping {
		s.jumpingOnce = false
		b.Jumping = false
	}
	physics.PoseStage(s.env, b)
}

func (s *moveSimulation) Position() core.Vec3 { return s.body.Position }

func (s *moveSimulation) Physics() *physics.Physics {
	ph := s.body.Physics
	return &ph
}

func (s *moveSimulation) World() *world.World { return s.world }

func (s *moveSimulation) Menu() *inventory.Menu { return s.menu }

func (s *moveSimulation) Mining() (core.BlockPos, bool) { return core.BlockPos{}, false }

func (s *moveSimulation) LookAt(position core.Vec3) {
	s.events = append(s.events, func() {
		b := s.body
		eye := b.Position.Up(float64(b.Dimensions.EyeHeight))
		b.Look = b.Look.Update(DirectionLookingAt(eye, position))
	})
}

func (s *moveSimulation) Walk(direction physics.WalkDirection) {
	s.events = append(s.events, func() { s.body.Walk(direction) })
}

func (s *moveSimulation) Sprint(direction physics.SprintDirection) {
	s.events = append(s.events, func() { s.body.Sprint(direction) })
}

func (s *moveSimulation) Jump() {
	s.events = append(s.events, func() {
		s.body.Jumping = true
		s.jumpingOnce = true
	})
}

func (s *moveSimulation) SetCrouching(crouching bool) { s.body.SetCrouching(crouching) }

// SetSelectedHotbarSlot and StartMining are only called to mine, which a
// simulation never does.
func (s *moveSimulation) SetSelectedHotbarSlot(uint8) {}

func (s *moveSimulation) StartMining(core.BlockPos) {}
