package js

import (
	"container/heap"
	"encoding/json"
	"fmt"
	"math"
	"sync/atomic"
	"time"

	"azaleajs/internal/js/jsonv"
)

type pendingOp struct {
	id   uint64
	bot  BotID
	poll func() (bool, jsonv.Value, error)
}

type wallTimer struct {
	due time.Time
	id  uint64
}

func (t wallTimer) before(other wallTimer) bool {
	if !t.due.Equal(other.due) {
		return t.due.Before(other.due)
	}
	return t.id < other.id
}

type rtState struct {
	index    int
	ctls     map[BotID]Backend
	names    map[BotID]string
	pendings []pendingOp
	// timers are on the wall clock (every timer in real time; in a sprinted run the ones that must stay on it).
	timers timerHeap[wallTimer]
	// virtualTimers are on the virtual clock (a sprinted run).
	virtualTimers VirtualTimers
	cancelled     map[uint64]bool
	// quitBeforeStart are bots their script let go of before the engine had their client: the connection is closed
	// as soon as it starts, else it would play on with nobody holding it.
	quitBeforeStart map[BotID]bool
	nextID          uint64
	replies         map[uint64]chan<- CallResult
	clock           *ScriptClock
	// caughtUp is the last game tick of the engine this runtime has handled everything for (sprint's gate).
	caughtUp   *atomic.Uint64
	scanBuffer []int32
}

func (s *rtState) next() uint64 {
	s.nextID++
	return s.nextID
}

func (s *rtState) addWallTimer(millis float64, id uint64) {
	delay := time.Duration(uint64(math.Max(millis, 0)*1000)) * time.Microsecond
	heap.Push(&s.timers, wallTimer{due: time.Now().Add(delay), id: id})
}

type noDiag struct{}

func (noDiag) Busy(time.Duration)            {}
func (noDiag) Handled(string, time.Duration) {}

const bootSource = "import 'azaleajs:runtime';"

func runtimeMain(index int, shared *Shared, control *mailbox[RtMsg], ready chan<- error) {
	resolver := ScriptResolver{Dirs: shared.Dirs, Cwd: shared.Cwd}
	machine, err := newVM(&moduleLoader{resolve: resolver.ResolveName, load: ModuleSource})
	if err != nil {
		ready <- err
		return
	}
	defer machine.close()
	engine := shared.Engines[index%len(shared.Engines)]
	sprint := engine.Sprint()
	state := &rtState{
		index:           index,
		ctls:            map[BotID]Backend{},
		names:           map[BotID]string{},
		cancelled:       map[uint64]bool{},
		quitBeforeStart: map[BotID]bool{},
		replies:         map[uint64]chan<- CallResult{},
		clock:           NewScriptClock(sprint),
		caughtUp:        sprint.RegisterScript(),
	}
	bots := newBotMailbox()
	if err := install(machine, state, shared, bots); err != nil {
		ready <- fmt.Errorf("could not install natives: %w", err)
		return
	}
	// Load the runtime module, which defines the globals the rest of this loop calls.
	bootErr := machine.evalModule(bootSource)
	jobError := func(message string) { shared.printLine(shared.Stderr, "[js] unhandled error in a job: "+message) }
	machine.runJobs(jobError)
	if bootErr != nil {
		ready <- bootErr
		return
	}
	ready <- nil
	var diag RuntimeDiag = noDiag{}
	diagnosing := false
	if shared.Diag != nil {
		diag = shared.Diag.Register(bots.Len)
		diagnosing = shared.Diag.Enabled()
	}
	runtime := &runtimeLoop{machine: machine, state: state, shared: shared, bots: bots, diag: diag,
		diagnosing: diagnosing, jobError: jobError}
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	preferControl := true
	for {
		busyFrom := time.Now()
		machine.runJobs(jobError)
		timeout := 250 * time.Millisecond
		if len(state.timers) > 0 {
			timeout = max(time.Until(state.timers[0].due), 0)
		}
		if state.clock.IsVirtual() {
			timeout = min(timeout, catchUp(state, bots.Len() == 0))
		}
		diag.Busy(time.Since(busyFrom))
		if control.Len() == 0 && bots.Len() == 0 && timeout > 0 {
			timer.Reset(timeout)
			select {
			case <-control.notify:
			case <-bots.notify:
			case <-timer.C:
			}
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		}
		stop := false
		handleControl := func() bool {
			message, ok := control.TryRecv()
			if !ok {
				return false
			}
			switch message := message.(type) {
			case CallMsg:
				runtime.handleCall(message)
			case StopMsg:
				stop = true
			}
			return true
		}
		handleBots := func() bool {
			message, ok := bots.TryRecv()
			if !ok {
				return false
			}
			busyFrom := time.Now()
			// Drain whatever else is queued for bots before running jobs, to keep up under load.
			for drained, jobsAt := runtime.handleTimed(message), jobsEvery; drained < 512; {
				next, ok := bots.TryRecv()
				if !ok {
					break
				}
				drained += runtime.handleTimed(next)
				if drained >= jobsAt {
					machine.runJobs(jobError)
					jobsAt = drained + jobsEvery
				}
			}
			diag.Busy(time.Since(busyFrom))
			return true
		}
		if preferControl {
			if !handleControl() {
				handleBots()
			}
		} else if !handleBots() {
			handleControl()
		}
		preferControl = !preferControl
		timersFrom := time.Now()
		runtime.fireTimers()
		diag.Busy(time.Since(timersFrom))
		if stop {
			break
		}
	}
	// Disconnect whatever this runtime still has.
	for _, ctl := range state.ctls {
		ctl.Disconnect()
	}
}

type runtimeLoop struct {
	machine    *vm
	state      *rtState
	shared     *Shared
	bots       *botMailbox
	diag       RuntimeDiag
	diagnosing bool
	jobError   func(string)
	ticked     []int64
}

// jobsEvery is how many messages are handled between two runs of the promise jobs while more are queued.
const jobsEvery = 32

func (r *runtimeLoop) handleCall(message CallMsg) {
	var replyID uint64
	if message.Reply != nil {
		replyID = r.state.next()
		r.state.replies[replyID] = message.Reply
	}
	err := r.machine.call(message.Function, rawJSON(jsonv.Marshal(message.Argument)), float64(replyID))
	if err == nil {
		return
	}
	text := err.Error()
	if sender, ok := r.state.replies[replyID]; ok {
		delete(r.state.replies, replyID)
		sender <- CallResult{Err: fmt.Errorf("%s", text)}
		return
	}
	r.shared.Log("", "error", text)
	r.shared.printLine(r.shared.Stderr, fmt.Sprintf("[runtime %d] %s: %s", r.state.index, message.Function, text))
}

func messageKind(message BotMsg) string {
	switch message := message.(type) {
	case Started:
		return "started"
	case PositionedSound:
		return "sound"
	case BlockUpdates:
		return "blockUpdate"
	case Event:
		return message.Name
	case Tick:
		return "tick"
	case Ended:
		return "ended"
	}
	return "unknown"
}

func (r *runtimeLoop) handleTimed(message BotMsg) (handled int) {
	if !r.diagnosing {
		return r.handleBotMessage(message)
	}
	kind := messageKind(message)
	started := time.Now()
	handled = r.handleBotMessage(message)
	elapsed := time.Since(started)
	for range handled {
		r.diag.Handled(kind, elapsed/time.Duration(handled))
	}
	return handled
}

func (r *runtimeLoop) reportError(err error) {
	if err == nil {
		return
	}
	r.shared.Log("", "error", err.Error())
	r.shared.printLine(r.shared.Stderr, "[js] "+err.Error())
}

func (r *runtimeLoop) engine() Engine {
	return r.shared.Engines[r.state.index%len(r.shared.Engines)]
}

// handleBotMessage handles the message, and with a Tick those queued right behind it. It says how many it handled.
func (r *runtimeLoop) handleBotMessage(message BotMsg) (handled int) {
	handled = 1
	switch message := message.(type) {
	case Started:
		if r.state.quitBeforeStart[message.ID] {
			delete(r.state.quitBeforeStart, message.ID)
			r.engine().QuitBeforeStart(message.Ctl)
			return handled
		}
		r.state.ctls[message.ID] = message.Ctl
		r.reportError(r.machine.call("__azaleajs_started", float64(message.ID)))
	case PositionedSound:
		if r.bots.unheard(message) {
			return handled
		}
		r.reportError(r.machine.call("__azaleajs_sound", message.ID, message.Name, message.X, message.Y, message.Z,
			message.Volume, message.Pitch))
	case BlockUpdates:
		r.reportError(r.machine.call("__azaleajs_blocks", float64(message.ID), json.RawMessage(jsonv.AppendInts(nil, message.Blocks))))
	case Event:
		if message.Name == "bedrockReady" {
			r.reportError(r.machine.call("__azaleajs_started", float64(message.ID)))
			return handled
		}
		if message.Name == "spawn" && r.shared.Connection().Bedrock {
			path := r.shared.takeSetting("bedrockScreenshot")
			if _, isText := path.(string); isText {
				if ctl, ok := r.state.ctls[message.ID]; ok {
					if _, err := ctl.Call("screenshot", jsonv.Obj("path", path)); err != nil {
						r.shared.WithReport(func(report *Report) { report.Problem("screenshot", "", err.Error()) })
					}
				}
			}
		}
		if message.Name == "message" {
			text, _ := jsonv.AsString(jsonv.Get(message.Data, "text"))
			r.shared.Log(r.state.names[message.ID], "chat", text)
		}
		if r.bots.unheard(message) {
			return handled
		}
		r.reportError(r.machine.call("__azaleajs_dispatch", float64(message.ID), message.Name, jsonv.Marshal(message.Data)))
	case Tick:
		return r.handleTicks(message)
	case Ended:
		r.bots.forget(message.ID)
		delete(r.state.ctls, message.ID)
		var pendingIDs []uint64
		kept := r.state.pendings[:0]
		for _, pending := range r.state.pendings {
			if pending.bot == message.ID {
				pendingIDs = append(pendingIDs, pending.id)
			} else {
				kept = append(kept, pending)
			}
		}
		r.state.pendings = kept
		name := r.state.names[message.ID]
		delete(r.state.names, message.ID)
		r.shared.Log(name, "ended", message.Reason)
		r.shared.Load[r.state.index].Add(^uint64(0))
		for _, pendingID := range pendingIDs {
			failure := jsonv.Marshal(jsonv.Obj("message", "the bot left: "+message.Reason))
			r.reportError(r.machine.call("__azaleajs_resolve", float64(pendingID), false, failure))
		}
		r.reportError(r.machine.call("__azaleajs_ended", float64(message.ID), message.Reason))
	}
	return handled
}

// handleTicks has the scripts run a tick and those of other bots queued right behind it in one call.
func (r *runtimeLoop) handleTicks(tick Tick) (handled int) {
	r.ticked = r.ticked[:0]
	for more := true; more; {
		count := max(tick.Ticks.Swap(0), 1)
		r.settlePendings(tick.ID)
		r.ticked = append(r.ticked, int64(tick.ID), int64(count))
		if handled++; handled == jobsEvery {
			break
		}
		tick, more = r.bots.nextTick()
	}
	r.reportError(r.machine.call("__azaleajs_ticks", json.RawMessage(jsonv.AppendInts(nil, r.ticked))))
	return handled
}

type settledOp struct {
	id    uint64
	value jsonv.Value
	err   error
}

func (r *runtimeLoop) settlePendings(bot BotID) {
	var settled []settledOp
	for index := 0; index < len(r.state.pendings); {
		pending := r.state.pendings[index]
		if pending.bot != bot {
			index++
			continue
		}
		done, value, err := pending.poll()
		if !done {
			index++
			continue
		}
		r.state.pendings = append(r.state.pendings[:index], r.state.pendings[index+1:]...)
		settled = append(settled, settledOp{id: pending.id, value: value, err: err})
	}
	for _, result := range settled {
		ok := result.err == nil
		var text string
		if ok {
			text = jsonv.Marshal(result.value)
		} else {
			text = jsonv.Marshal(jsonv.Obj("message", result.err.Error()))
		}
		if err := r.machine.call("__azaleajs_resolve", float64(result.id), ok, text); err != nil {
			r.shared.printLine(r.shared.Stderr, "[js] "+err.Error())
		}
	}
}

// catchUp is a sprinting runtime between two turns of its loop: it tells its engine which tick it has handled
// everything for, and how long it may sleep. With its bots' messages all handled (idle), everything up to the tick its
// next virtual timer falls due in (or any tick, with none); else only up to the tick before the engine's last.
func catchUp(state *rtState, idle bool) time.Duration {
	now := state.clock.EngineTicks()
	next, hasNext := state.virtualTimers.NextDue()
	// A timer already due has not run yet: this tick is not handled until it has.
	dueNow := hasNext && next <= state.clock.Millis()
	var through uint64
	switch {
	case !idle || dueNow:
		through = saturatingSub(now, 1)
	case !hasNext:
		through = ScriptIdle
	default:
		through = max(saturatingSub(state.clock.TickReaching(next), 1), now)
	}
	state.caughtUp.Store(through)
	switch {
	case hasNext && dueNow:
		return 0
	case hasNext:
		return time.Millisecond
	default:
		return 250 * time.Millisecond
	}
}

func (r *runtimeLoop) fireTimers() {
	now := time.Now()
	var due []uint64
	for _, id := range r.state.virtualTimers.TakeDue(r.state.clock.Millis()) {
		if r.state.cancelled[id] {
			delete(r.state.cancelled, id)
		} else {
			due = append(due, id)
		}
	}
	for len(r.state.timers) > 0 && !r.state.timers[0].due.After(now) {
		entry := heap.Pop(&r.state.timers).(wallTimer)
		if r.state.cancelled[entry.id] {
			delete(r.state.cancelled, entry.id)
		} else {
			due = append(due, entry.id)
		}
	}
	for _, id := range due {
		if err := r.machine.call("__azaleajs_timer", float64(id)); err != nil {
			r.shared.printLine(r.shared.Stderr, "[js] timer: "+err.Error())
		}
	}
}
