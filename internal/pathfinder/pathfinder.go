package pathfinder

import (
	"runtime"
	"sync"
	"sync/atomic"

	"azaleajs/internal/core"
	"azaleajs/internal/inventory"
	"azaleajs/internal/physics"
	"azaleajs/internal/world"
)

// Bot is what the pathfinder reads from and does to the client it drives.
// All methods are called from the goroutine that calls Update and Tick.
type Bot interface {
	Position() core.Vec3
	Physics() *physics.Physics
	// World is the world the bot is in, nil while it is in none. A
	// different pointer counts as a world change.
	World() *world.World
	// Menu is the player's inventory menu. It is read, and cloned when a
	// path calculation starts.
	Menu() *inventory.Menu
	// Mining is the block being mined, if any.
	Mining() (core.BlockPos, bool)

	// The writes are azalea's events: LookAtEvent, StartWalkEvent,
	// StartSprintEvent, JumpEvent, the trying_to_crouch input,
	// SetSelectedHotbarSlotEvent and a forced StartMiningBlockEvent. The
	// client applies them in its next physics tick, as azalea does.
	LookAt(position core.Vec3)
	Walk(direction physics.WalkDirection)
	Sprint(direction physics.SprintDirection)
	Jump()
	SetCrouching(crouching bool)
	SetSelectedHotbarSlot(slot uint8)
	StartMining(pos core.BlockPos)
}

// ChatSender is implemented by bots that can send chat commands; debug
// particles need it.
type ChatSender interface {
	SendChat(message string)
}

// ExecutingPath is the path a bot is following.
type ExecutingPath struct {
	Path []PathEdge
	// Queued replaces Path once the next node is reached; an empty queued
	// path stops there.
	Queued    []PathEdge
	HasQueued bool
	// LastReachedNode is where the current move started.
	LastReachedNode core.BlockPos
	// TicksSinceLastNodeReached counts ticks rather than time so that a
	// lagging bot does not time out.
	TicksSinceLastNodeReached int
	IsPathPartial             bool
}

func (e *ExecutingPath) isEmptyQueuedPath() bool { return !e.HasQueued || len(e.Queued) == 0 }

func (e *ExecutingPath) takeQueued() ([]PathEdge, bool) {
	q, ok := e.Queued, e.HasQueued
	e.Queued, e.HasQueued = nil, false
	return q, ok
}

func (e *ExecutingPath) setQueued(p []PathEdge) {
	e.Queued, e.HasQueued = p, true
}

type stopEvent struct{ force bool }

type computeTask struct {
	result    chan *PathFoundEvent
	cancelled atomic.Bool
}

// searchSlots caps the searches running at once as the Rust build's async-compute pool does (bevy's default: a
// quarter of the cores, rounded, 1 to 4): a queued search starts its clock when it gets a slot, so a crowd's searches
// take turns rather than all running to their time limits at once and starving the bots and the server.
var searchSlots = make(chan struct{}, min(max((runtime.NumCPU()+2)/4, 1), 4))

// Pathfinder finds and follows paths for one bot. Goto and Stop may be
// called from any goroutine; they take effect on the next Update, as
// azalea's events do on its next frame.
//
// The client calls Update once per frame and Tick once per game tick, with
// an Update between ticks.
type Pathfinder struct {
	inbox        sync.Mutex
	pendingGotos []gotoEvent
	pendingStops []stopEvent

	mu            sync.Mutex
	goal          *goalRef
	opts          *Opts
	isCalculating bool
	// noPathStreak counts searches in a row for this goal that found no
	// way to get any closer, and retryIn the ticks to wait before the
	// next: a search every tick of a goal a bot cannot get closer to was
	// most of a crowd's path finding, and the bot stands still either way.
	noPathStreak int
	retryIn      int
	gotoID       atomic.Uint64
	executing    *ExecutingPath
	compute      *computeTask
	lastWorld    *world.World

	debugParticles bool
	debugTicks     int

	simulationExecution bool
	simState            *simulatingPathState

	// OnPathFound, if set, is called with every path found, before it is
	// used.
	OnPathFound func(*PathFoundEvent)
	// OnRequests, if set, is called by each Update that has stop or goto
	// events, before it handles them: how many of each, and whether a
	// search was running then.
	OnRequests func(stops, gotos int, searching bool)
}

func New() *Pathfinder { return &Pathfinder{} }

// SetDebugParticles makes the bot draw its path with /particle commands.
func (p *Pathfinder) SetDebugParticles(on bool) {
	p.mu.Lock()
	p.debugParticles = on
	p.mu.Unlock()
}

// Goto starts pathfinding to goal with the default options.
func (p *Pathfinder) Goto(goal Goal) { p.GotoWithOpts(goal, NewOpts()) }

func (p *Pathfinder) GotoWithOpts(goal Goal, opts Opts) {
	p.inbox.Lock()
	p.pendingGotos = append(p.pendingGotos, gotoEvent{goal: &goalRef{goal}, opts: opts})
	p.inbox.Unlock()
}

// Stop stops calculating and, once the current move is done, moving.
// Forcing it stops moving at once, which can make a bot fall mid-jump.
func (p *Pathfinder) Stop(force bool) {
	p.inbox.Lock()
	p.pendingStops = append(p.pendingStops, stopEvent{force: force})
	p.inbox.Unlock()
}

// IsGotoTargetReached reports no goal and no calculation.
func (p *Pathfinder) IsGotoTargetReached() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.goal == nil && !p.isCalculating
}

func (p *Pathfinder) IsExecutingPath() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.executing != nil
}

func (p *Pathfinder) IsCalculatingPath() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.isCalculating
}

// Goal is the current goal.
func (p *Pathfinder) Goal() (Goal, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.goal == nil {
		return nil, false
	}
	return p.goal.goal, true
}

// ViewExecuting runs fn with the path being followed, which it must not keep
// or change; false when there is none.
func (p *Pathfinder) ViewExecuting(fn func(*ExecutingPath)) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.executing == nil {
		return false
	}
	fn(p.executing)
	return true
}

// Executing is a copy of the path being followed.
func (p *Pathfinder) Executing() (ExecutingPath, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.executing == nil {
		return ExecutingPath{}, false
	}
	e := *p.executing
	e.Path = append([]PathEdge(nil), e.Path...)
	e.Queued = append([]PathEdge(nil), e.Queued...)
	return e, true
}

// Update runs azalea's frame systems in their order: stops, gotos,
// finished calculations, world changes, found paths.
func (p *Pathfinder) Update(bot Bot) {
	p.inbox.Lock()
	stops := p.pendingStops
	p.pendingStops = nil
	p.inbox.Unlock()

	p.mu.Lock()
	defer p.mu.Unlock()
	searching := p.compute != nil

	var walkNone bool
	for _, stop := range stops {
		if p.handleStop(stop) {
			walkNone = true
		}
	}
	if walkNone {
		bot.Walk(physics.WalkNone)
	}

	p.inbox.Lock()
	gotos := p.pendingGotos
	p.pendingGotos = nil
	p.inbox.Unlock()
	if p.OnRequests != nil && len(stops)+len(gotos) > 0 {
		p.OnRequests(len(stops), len(gotos), searching)
	}

	var found []*PathFoundEvent
	for _, event := range gotos {
		if e := p.gotoListener(bot, event); e != nil {
			found = append(found, e)
		}
	}
	if e := p.handleTasks(); e != nil {
		found = append(found, e)
	}
	p.stopOnWorldChange(bot)
	for _, event := range found {
		p.pathFoundListener(bot, event)
	}
}

func (p *Pathfinder) handleStop(stop stopEvent) (walkNone bool) {
	p.cancelCompute()
	p.goal = nil
	// the calculation was dropped above, so no found path will clear this
	p.isCalculating = false
	// a search that found nothing leaves no executing path; the goal must
	// still go, or it would be recalculated every tick
	e := p.executing
	if e == nil {
		return false
	}
	if stop.force {
		e.Path = nil
		e.Queued, e.HasQueued = nil, false
	} else {
		e.setQueued(nil)
		e.IsPathPartial = false
	}
	if len(e.Path) == 0 {
		p.executing = nil
		return true
	}
	return false
}

func (p *Pathfinder) cancelCompute() {
	if p.compute != nil {
		p.compute.cancelled.Store(true)
		p.compute = nil
	}
}

func (p *Pathfinder) gotoListener(bot Bot, event gotoEvent) *PathFoundEvent {
	w := bot.World()
	if w == nil {
		return nil
	}
	// a recalculation written on a tick can be handled after a stop or a new
	// goal; handled then, it would bring the stopped goal back
	if event.recalculation && p.goal != event.goal {
		return nil
	}

	curPos := PlayerPosToBlockPos(bot.Position())

	if event.goal.goal.Success(curPos) {
		p.goal = nil
		p.opts = nil
		p.isCalculating = false
		return nil
	}

	if !event.recalculation {
		p.noPathStreak, p.retryIn = 0, 0
	}
	p.goal = event.goal
	opts := event.opts
	p.opts = &opts
	p.isCalculating = true

	menu := cloneMenu(miningMenu(bot, opts.AllowMining))
	start := curPos

	if e := p.executing; e != nil {
		instantStart := curPos
		if s, ok := p.simState.asSimulated(); ok {
			instantStart = s.Target
		} else if len(e.Path) > 0 {
			instantStart = e.Path[0].Target
		}
		instantOpts := opts
		instantOpts.MinTimeout = TimeoutNodes(2_000)
		instantOpts.MaxTimeout = TimeoutNodes(2_000)
		instant := CalculatePath(CalculatePathCtx{
			Start:  instantStart,
			Goal:   event.goal.goal,
			World:  w,
			GotoID: &p.gotoID,
			Mining: NewMiningCache(menu),
			Opts:   instantOpts,
		})
		if instant != nil && !instant.IsPartial {
			// the instant path starts where the executing path is cut, for
			// the paths to combine
			for i, edge := range e.Path {
				if edge.Target == instantStart {
					e.Path = e.Path[:i+1]
					return instant
				}
			}
		}

		if len(e.Path) > 0 {
			// start a little ahead, and cut the executing path there so the
			// two paths combine
			const executingPathLimit = 50
			if len(e.Path) > executingPathLimit {
				e.Path = e.Path[:executingPathLimit]
			}
			start = e.Path[len(e.Path)-1].Target
		}
	}

	p.cancelCompute()
	task := &computeTask{result: make(chan *PathFoundEvent, 1)}
	p.compute = task
	ctx := CalculatePathCtx{
		Start:     start,
		Goal:      event.goal.goal,
		World:     w,
		GotoID:    &p.gotoID,
		Mining:    NewMiningCache(menu),
		Opts:      opts,
		cancelled: &task.cancelled,
	}
	go func() {
		searchSlots <- struct{}{}
		defer func() { <-searchSlots }()
		// a search cancelled while it waited is dropped unstarted, as a cancelled task is
		if task.cancelled.Load() {
			return
		}
		task.result <- CalculatePath(ctx)
	}()
	return nil
}

func (p *Pathfinder) handleTasks() *PathFoundEvent {
	if p.compute == nil {
		return nil
	}
	select {
	case event := <-p.compute.result:
		p.compute = nil
		return event
	default:
		return nil
	}
}

func (p *Pathfinder) stopOnWorldChange(bot Bot) {
	w := bot.World()
	changed := w != p.lastWorld
	p.lastWorld = w
	if !changed || p.executing == nil || len(p.executing.Path) == 0 {
		return
	}
	p.executing.Path = nil
	p.inbox.Lock()
	p.pendingStops = append(p.pendingStops, stopEvent{force: true})
	p.inbox.Unlock()
}

func (p *Pathfinder) pathFoundListener(bot Bot, event *PathFoundEvent) {
	if p.OnPathFound != nil {
		p.OnPathFound(event)
	}
	w := bot.World()
	if w == nil {
		return
	}
	found := event.Path
	if e := p.executing; e != nil {
		var combined []PathEdge
		if len(e.Path) > 0 {
			last := e.Path[len(e.Path)-1]
			if len(found) > 0 {
				origin := event.Start
				menu := cloneMenu(miningMenu(bot, event.AllowMining))
				cached := NewCachedWorld(w, origin)
				lastTarget := RelBlockPosFromOrigin(origin, last.Target)
				firstTarget := RelBlockPosFromOrigin(origin, found[0].Target)
				for _, edge := range CallSuccessorsFn(cached, NewMiningCache(menu), event.SuccessorsFn, lastTarget) {
					if edge.Target == firstTarget {
						combined = append(combined, e.Path...)
						break
					}
				}
				cached.Release()
			} else {
				combined = append(combined, e.Path...)
			}
		}
		combined = append(combined, found...)
		e.setQueued(combined)
		e.IsPathPartial = event.IsPartial
	} else if len(found) == 0 {
		if p.opts == nil || !p.opts.RetryOnNoPath {
			p.goal = nil
		} else {
			// again after 2, 4, 8, 16 and then every 20 ticks
			p.noPathStreak++
			p.retryIn = min(1<<min(p.noPathStreak, 5), 20)
		}
	} else {
		p.noPathStreak = 0
		p.executing = &ExecutingPath{
			Path:            append([]PathEdge(nil), found...),
			LastReachedNode: event.Start,
			IsPathPartial:   event.IsPartial,
		}
	}
	p.isCalculating = false
}

// Computing reports a path search running, azalea's ComputePath.
func (p *Pathfinder) Computing() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.compute != nil
}

// SetHooks sets OnPathFound and OnRequests under the lock Update and Tick
// hold, for a bot that is already running.
func (p *Pathfinder) SetHooks(onPathFound func(*PathFoundEvent), onRequests func(stops, gotos int, searching bool)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.OnPathFound = onPathFound
	p.OnRequests = onRequests
}
