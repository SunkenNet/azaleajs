// Package engine is the bot engine: azaleajs_engine over the Go client.
//
// An engine is one client.Swarm, so bots joining the same address share their worlds (chunks, entities, the tab
// list). It has its own tick loop, azalea's run_schedule_loop with the sprint gate (sprint.go), which ticks the
// swarm's bots together. Each bot's events are converted (convert.go) into js.BotMsg values for the runtime that owns
// it, and ops (ops.go) run on the bot's client from the runtime's goroutine.
package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"azaleajs/internal/auth"
	"azaleajs/internal/client"
	"azaleajs/internal/core"
	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/pathfinder"
	"azaleajs/internal/protocol/conn"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/protocol/packets/login"
)

// Engine is one swarm of bots and its tick loop.
type Engine struct {
	stats   *Stats
	sprint  *Sprint
	swarm   *client.Swarm
	measure *Measure
	nextID  atomic.Uint64
	tick    atomic.Uint64
	sent    *SentLog
	shown   shownWorlds

	mu        sync.Mutex
	bots      map[js.BotID]*engineBot
	byUUID    map[core.UUID]*engineBot
	simulated map[js.BotID]*SimulatedBot
	sinks     []js.TickSink // those of the bots' that take the ticks of several bots at once

	resolveMu sync.Mutex
	resolved  map[string]ResolvedAddr

	stop     chan struct{}
	stopOnce sync.Once
	loopDone chan struct{}

	observer atomic.Pointer[func(*client.Client, client.Event)]
}

// SetObserver makes fn see every bot's events as they happen, one at a time for each bot (the renderer meshes chunks
// from them); nil removes it.
func (e *Engine) SetObserver(fn func(*client.Client, client.Event)) {
	if fn == nil {
		e.observer.Store(nil)
		return
	}
	e.observer.Store(&fn)
}

type engineBot struct {
	id      js.BotID
	name    string
	c       *client.Client
	inGame  atomic.Bool
	lockMu  sync.Mutex
	lockOn  *Lockstep
	forward *forwarder
}

// Start starts an engine with its own stats.
func Start() *Engine { return start(NewStats(), nil) }

// StartSharing is another engine (another swarm and tick loop) that adds to the same stats.
func StartSharing(stats *Stats) *Engine { return start(stats, nil) }

// StartSimulated is an engine for simulated bots (tests): every packet a bot sends is recorded.
func StartSimulated() *Engine { return start(NewStats(), newSentLog()) }

func engineLogger() *slog.Logger {
	if os.Getenv("AZALEAJS_LOG") != "" {
		return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func start(stats *Stats, sent *SentLog) *Engine {
	e := &Engine{
		stats:     stats,
		sprint:    &Sprint{},
		measure:   NewMeasure(stats),
		sent:      sent,
		bots:      map[js.BotID]*engineBot{},
		byUUID:    map[core.UUID]*engineBot{},
		simulated: map[js.BotID]*SimulatedBot{},
		resolved:  map[string]ResolvedAddr{},
		stop:      make(chan struct{}),
		loopDone:  make(chan struct{}),
	}
	e.nextID.Store(1)
	// No reconnecting: the run decides when a bot comes back. Left on, a quit bot would rejoin under the same
	// account, racing the run's own rejoin.
	e.swarm = client.NewSwarm(client.SwarmOptions{ManualTicks: true, ReconnectDelay: -1, Logger: engineLogger()})
	go e.runLoop()
	return e
}

// Close stops the tick loop and every bot.
func (e *Engine) Close() {
	e.stopOnce.Do(func() { close(e.stop) })
	<-e.loopDone
	e.swarm.Close()
}

func (e *Engine) NextBotID() js.BotID { return e.nextID.Add(1) - 1 }

func (e *Engine) Stats() js.Stats { return e.stats }

// EngineStats is the engine's stats as their own type.
func (e *Engine) EngineStats() *Stats { return e.stats }

func (e *Engine) Sprint() js.Sprint { return e.sprint }

// EngineSprint is the engine's sprint as its own type.
func (e *Engine) EngineSprint() *Sprint { return e.sprint }

func (e *Engine) SnapshotTick() uint64 { return e.tick.Load() }

func (e *Engine) QuitBeforeStart(ctl js.Backend) {
	if ctl != nil {
		ctl.Disconnect()
	}
}

// SimulatedBot is the handle of a simulated bot, once it exists.
func (e *Engine) SimulatedBot(id js.BotID, timeout time.Duration) (*SimulatedBot, bool) {
	until := time.Now().Add(timeout)
	for {
		e.mu.Lock()
		bot, ok := e.simulated[id]
		e.mu.Unlock()
		if ok {
			return bot, true
		}
		if time.Now().After(until) {
			return nil, false
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Bots are the clients of the engine's bots now.
func (e *Engine) Bots() map[js.BotID]*client.Client {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make(map[js.BotID]*client.Client, len(e.bots))
	for id, bot := range e.bots {
		if bot.c != nil {
			out[id] = bot.c
		}
	}
	return out
}

// Spawn starts a bot. Its messages go to sink, starting with js.Started (or js.Ended if it could not be started).
func (e *Engine) Spawn(id js.BotID, spec js.BotSpec, sink js.BotSink) {
	select {
	case <-e.stop:
		sink.Send(js.Ended{ID: id, Reason: "the engine has stopped"})
		return
	default:
	}
	if sink, ok := sink.(js.TickSink); ok {
		e.mu.Lock()
		if !slices.Contains(e.sinks, sink) {
			e.sinks = append(e.sinks, sink)
		}
		e.mu.Unlock()
	}
	// Every spawn is a bot to connect: the attempt counts before anything can fail.
	e.stats.ConnectAttempts.Add(1)
	if spec.Simulated {
		go e.spawnSimulated(id, spec, sink)
		return
	}
	go func() {
		if err := e.runBot(id, spec, sink); err != nil {
			e.stats.RecordFailedConnect(spec.Username, err.Error())
			e.stats.Errors.Add(1)
			sink.Send(js.Ended{ID: id, Reason: "could not start: " + err.Error()})
		}
	}()
}

// ClientInformation is what every bot sends: the view distance as given, and allows_listing on (azalea's default is
// off), so the bots show in the server list as players do.
func ClientInformation(viewDistance uint8) common.ClientInformation {
	information := common.DefaultClientInformation()
	information.ViewDistance = viewDistance
	information.AllowsListing = true
	return information
}

func (e *Engine) spawnSimulated(id js.BotID, spec js.BotSpec, sink js.BotSink) {
	sent := e.sent
	if sent == nil {
		sent = newSentLog()
	}
	bot := &engineBot{id: id, name: spec.Username}
	bot.forward = newForwarder(e, bot, sink, time.Now())
	information := common.DefaultClientInformation()
	c := e.swarm.AddSimulated(client.Options{
		Account:           client.OfflineAccount(spec.Username),
		ClientInformation: &information,
		Handler:           bot.forward.handle,
		PacketEvents:      true,
		OnSend: func(state packetid.State, p common.Packet) {
			sent.record(id, state, p)
			e.countSent(state, p)
		},
	})
	if c == nil {
		sink.Send(js.Ended{ID: id, Reason: "the engine has stopped"})
		return
	}
	time.Sleep(60 * time.Millisecond)
	c.SetProfile(auth.GameProfile{UUID: core.OfflineUUID(spec.Username), Name: spec.Username})
	time.Sleep(60 * time.Millisecond)
	bot.c = c
	e.mu.Lock()
	e.bots[id] = bot
	e.simulated[id] = &SimulatedBot{ID: id, Client: c, sent: sent}
	e.mu.Unlock()
	e.stats.Connected.Add(1)
	// The Rust build starts a simulated bot's login clock once its entity is made, after the two waits above.
	bot.forward.connectStarted = time.Now()
	e.attach(bot)
}

func (e *Engine) countSent(state packetid.State, p common.Packet) {
	if state != packetid.Play {
		return
	}
	if packet, ok := p.(game.ServerboundPacket); ok {
		e.stats.CountSentPacket(packet)
	}
}

// attach hooks the bot's pathfinder to the stats and starts forwarding its events.
func (e *Engine) attach(bot *engineBot) {
	stats := e.stats
	bot.c.Pathfinder().SetHooks(
		func(found *pathfinder.PathFoundEvent) {
			stats.CountPathFound(found.IsPartial, len(found.Path) == 0, uint64(found.NumNodes), found.SearchTime)
		},
		stats.CountPathRequests,
	)
	bot.forward.start(bot.c, NewBotCtl(bot.id, bot.c, stats, e.SnapshotTick, &e.shown))
}

func debugJoinf(format string, args ...any) {
	if _, set := os.LookupEnv("AZALEAJS_DEBUG_JOIN"); set {
		fmt.Fprintf(os.Stderr, format+"\n", args...)
	}
}

func (e *Engine) runBot(id js.BotID, spec js.BotSpec, sink js.BotSink) error {
	connectStarted := time.Now()
	address, err := e.resolve(spec.Address)
	if err != nil {
		return err
	}
	if spec.HandshakeHost != nil {
		address.Server.Host = *spec.HandshakeHost
	}
	account, err := makeAccount(spec)
	if err != nil {
		return err
	}
	debugJoinf("[join] bot %d (%s) connecting", id, spec.Username)
	e.closeEarlierConnection(account.UUID())
	e.stats.Connected.Add(1)
	bot := &engineBot{id: id, name: spec.Username}
	bot.forward = newForwarder(e, bot, sink, connectStarted)
	information := ClientInformation(spec.ViewDistance)
	opts := e.swarm.Options(account, func(o *client.Options) {
		o.Address = address.Socket
		o.ServerHost = address.Server.Host
		o.ServerPort = address.Server.Port
		o.ClientInformation = &information
		o.Handler = bot.forward.handle
		o.PacketEvents = true
		o.OnSend = e.countSent
	})
	c := e.swarm.AddWithOptions(opts)
	if c == nil {
		sink.Send(js.Ended{ID: id, Reason: "the engine has stopped"})
		return nil
	}
	bot.c = c
	e.mu.Lock()
	e.bots[id] = bot
	e.byUUID[account.UUID()] = bot
	e.mu.Unlock()
	debugJoinf("[join] bot %d started", id)
	e.attach(bot)
	return nil
}

func makeAccount(spec js.BotSpec) (*client.Account, error) {
	switch auth := spec.Auth.(type) {
	case js.AuthMicrosoft:
		account, err := client.MicrosoftAccount(context.Background(), nil, auth.Email, authOptions())
		if err != nil {
			return nil, fmt.Errorf("Microsoft login for %s failed: %w", auth.Email, err)
		}
		return account, nil
	}
	return client.OfflineAccount(spec.Username), nil
}

func authOptions() auth.AuthOptions { return auth.AuthOptions{} }

// closeEarlierConnection closes a bot's earlier connection under the same account before it rejoins (sessions,
// hoppers), waiting up to 5 s: the server would otherwise kick one of the two for logging in from another location.
func (e *Engine) closeEarlierConnection(uuid core.UUID) {
	e.mu.Lock()
	earlier, ok := e.byUUID[uuid]
	if ok {
		delete(e.byUUID, uuid)
	}
	e.mu.Unlock()
	if !ok || earlier.c == nil {
		return
	}
	select {
	case <-earlier.c.Done():
		return
	default:
	}
	// The bot left on purpose; its old connection closing is not a lost bot.
	e.stats.Quitting.Insert(uint64(earlier.id))
	earlier.c.Disconnect()
	select {
	case <-earlier.c.Done():
	case <-time.After(5 * time.Second):
	}
}

func (e *Engine) forget(bot *engineBot) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.bots, bot.id)
	for uuid, other := range e.byUUID {
		if other == bot {
			delete(e.byUUID, uuid)
		}
	}
}

// ServerAddr is a host and port as a player types them.
type ServerAddr struct {
	Host string
	Port uint16
}

// ResolvedAddr is the server's address as typed (the handshake names it) and the socket to connect to.
type ResolvedAddr struct {
	Server ServerAddr
	Socket string
}

// ParseServerAddr is azalea's ServerAddr::from_str: `host` or `host:port`, the port 25565 by default.
func ParseServerAddr(text string) (ServerAddr, bool) {
	if text == "" {
		return ServerAddr{}, false
	}
	parts := strings.Split(text, ":")
	port := "25565"
	if len(parts) > 1 {
		port = parts[1]
	}
	value, err := strconv.ParseUint(port, 10, 16)
	if err != nil || port == "" || port[0] == '+' {
		return ServerAddr{}, false
	}
	return ServerAddr{Host: parts[0], Port: uint16(value)}, true
}

// ResolveServerAddr is azalea's resolver: the `_minecraft._tcp` SRV record of a name on the default port, then the
// name's address (an IP is taken as it is).
func ResolveServerAddr(server ServerAddr) (ResolvedAddr, error) {
	target := server
	if server.Port == 25565 {
		if _, records, err := net.LookupSRV("minecraft", "tcp", server.Host); err == nil && len(records) > 0 {
			target = ServerAddr{Host: records[0].Target, Port: records[0].Port}
		}
	}
	host := strings.TrimSuffix(target.Host, ".")
	if ip := net.ParseIP(host); ip != nil {
		return ResolvedAddr{Server: server, Socket: net.JoinHostPort(ip.String(), strconv.Itoa(int(target.Port)))}, nil
	}
	ips, err := net.LookupIP(host)
	if err != nil {
		return ResolvedAddr{}, err
	}
	if len(ips) == 0 {
		return ResolvedAddr{}, errors.New("No A/AAAA record found")
	}
	return ResolvedAddr{Server: server, Socket: net.JoinHostPort(ips[0].String(), strconv.Itoa(int(target.Port)))}, nil
}

// resolve resolves an address the way the vanilla client does, once per distinct address.
func (e *Engine) resolve(address string) (ResolvedAddr, error) {
	e.resolveMu.Lock()
	defer e.resolveMu.Unlock()
	if found, ok := e.resolved[address]; ok {
		return found, nil
	}
	server, ok := ParseServerAddr(address)
	if !ok {
		return ResolvedAddr{}, fmt.Errorf("not a server address: %s", address)
	}
	resolved, err := ResolveServerAddr(server)
	if err != nil {
		return ResolvedAddr{}, fmt.Errorf("could not resolve %s: %w", address, err)
	}
	e.resolved[address] = resolved
	return resolved, nil
}

// IsResolved reports an address in the resolve cache (tests).
func (e *Engine) IsResolved(address string) bool {
	e.resolveMu.Lock()
	defer e.resolveMu.Unlock()
	_, ok := e.resolved[address]
	return ok
}

// Resolve is the engine's cached resolver (tests).
func (e *Engine) Resolve(address string) (ResolvedAddr, error) { return e.resolve(address) }

func (e *Engine) snapshotBots() []*engineBot {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]*engineBot, 0, len(e.bots))
	for _, bot := range e.bots {
		if bot.c != nil {
			out = append(out, bot)
		}
	}
	return out
}

// runLoop is azalea's run_schedule_loop (a game tick every 50 ms, given up past ten behind) while sprint is off or no
// bot is in lockstep, and the sprint gate while one is. The Go clients run their Update whenever packets or ops
// arrive, so the loop's own Update is the sprint systems, and without sprint there is nothing to do between ticks.
func (e *Engine) runLoop() {
	defer close(e.loopDone)
	var lastUpdate, lastTick time.Time
	var gate Gate
	lockstepping := false
	sleep := time.NewTimer(0)
	defer sleep.Stop()
	for {
		now := time.Now()
		if lockstepping {
			if gate.Waiting(now) < spin {
				runtime.Gosched()
			} else {
				time.Sleep(time.Millisecond)
			}
		} else if !lastUpdate.IsZero() {
			next := lastUpdate.Add(updateDurationTarget)
			if !e.sprint.IsOn() && !lastTick.IsZero() {
				next = lastTick.Add(gameTickDurationTarget)
			}
			if wait := next.Sub(now); wait > 0 {
				sleep.Reset(wait)
				select {
				case <-sleep.C:
				case <-e.stop:
				}
			}
		}
		select {
		case <-e.stop:
			return
		default:
		}
		lastUpdate = now

		sprinting := e.sprint.IsOn()
		decision := DecisionClock
		var bots []*engineBot
		if sprinting {
			bots = e.snapshotBots()
			e.sayHello(bots)
			seen := markersOf(bots)
			e.sprint.lockstepped.Store(uint64(seen.Lockstepped))
			scripts := seen.Lockstepped == 0 || e.sprint.scriptsCaughtUp(e.sprint.Ticks())
			searching := seen.Lockstepped > 0 && anySearching(bots)
			decision = gate.Decide(time.Now(), seen, scripts, searching)
		}
		lockstepping = decision != DecisionClock

		tick := false
		switch decision {
		case DecisionClock:
			if lastTick.IsZero() || time.Since(lastTick) > gameTickDurationTarget {
				tick = true
				if lastTick.IsZero() {
					lastTick = now
				} else {
					lastTick = lastTick.Add(gameTickDurationTarget)
					// More than 10 ticks behind: skip ticks rather than burst.
					if now.Sub(lastTick) > gameTickDurationTarget*10 {
						lastTick = now
					}
				}
			}
		case DecisionWait:
		default:
			switch decision {
			case DecisionTickMarkerTimeout:
				e.sprint.markerTimeouts.Add(1)
			case DecisionTickScriptTimeout:
				e.sprint.scriptTimeouts.Add(1)
			default:
				e.sprint.lockstepTicks.Add(1)
			}
			useMarkers(bots)
			lastTick = now
			tick = true
		}
		if tick {
			e.gameTick()
			if sprinting {
				e.sprint.ticks.Add(1)
				if lockstepping {
					waited := gate.Ticked(time.Now())
					e.sprint.markerWaitNs.Add(uint64(waited.Markers))
					e.sprint.scriptWaitNs.Add(uint64(waited.Scripts))
					e.sprint.pathWaitNs.Add(uint64(waited.Paths))
				}
			}
		}
	}
}

// gameTick ticks every bot of the swarm, then measures: the bots in the game, their pings and the ticks given up.
func (e *Engine) gameTick() {
	e.swarm.TickGroups(e.holdTicks())
	e.tick.Add(1)
	bots := e.snapshotBots()
	inGame := bots[:0:0]
	for _, bot := range bots {
		if bot.inGame.Load() {
			inGame = append(inGame, bot)
		}
	}
	tick := e.measure.Tick(len(inGame))
	for _, bot := range inGame {
		if PingsOn(tick, uint32(bot.id)) {
			bot.c.WritePacket(&game.ServerboundPingRequest{Time: PingTime(e.stats)})
		}
	}
}

// holdTicks has the runtimes take the ticks of a group of bots at once; what it returns hands over those of a group. Not
// in a sprint, whose gate may take a runtime for idle until it was woken.
func (e *Engine) holdTicks() func(last bool) {
	if e.sprint.IsOn() {
		return func(bool) {}
	}
	e.mu.Lock()
	sinks := e.sinks
	e.mu.Unlock()
	for _, sink := range sinks {
		sink.HoldTicks()
	}
	return func(last bool) {
		for _, sink := range sinks {
			sink.HandOverTicks(last)
		}
	}
}

// sayHello opts every bot in the game into the lockstep (sprint.go); a bot out of the game loses its lockstep.
func (e *Engine) sayHello(bots []*engineBot) {
	now := time.Now()
	for _, bot := range bots {
		bot.lockMu.Lock()
		send := false
		if !bot.inGame.Load() {
			bot.lockOn = nil
		} else {
			send = e.sprint.sayHello(&bot.lockOn, bot.c.ServerUsername(), now)
		}
		bot.lockMu.Unlock()
		if send {
			bot.c.WritePacket(HelloPacket())
		}
	}
}

func markersOf(bots []*engineBot) Markers {
	seen := Markers{Ready: true}
	for _, bot := range bots {
		bot.lockMu.Lock()
		if bot.lockOn != nil && bot.inGame.Load() && bot.lockOn.Active() {
			seen.Lockstepped++
			seen.Ready = seen.Ready && bot.lockOn.Pending > 0
		}
		bot.lockMu.Unlock()
	}
	return seen
}

func useMarkers(bots []*engineBot) {
	for _, bot := range bots {
		bot.lockMu.Lock()
		if bot.lockOn != nil && bot.inGame.Load() && bot.lockOn.Active() && bot.lockOn.Pending > 0 {
			bot.lockOn.Pending--
		}
		bot.lockMu.Unlock()
	}
}

func anySearching(bots []*engineBot) bool {
	for _, bot := range bots {
		if bot.c.Pathfinder().Computing() {
			return true
		}
	}
	return false
}

// observe is what the engine reads of a bot's events itself, as they happen: whether it is in the game, its lockstep
// markers, and the measurements of measure.go.
func (e *Engine) observe(bot *engineBot, c *client.Client, event client.Event) {
	if fn := e.observer.Load(); fn != nil {
		(*fn)(c, event)
	}
	switch ev := event.(type) {
	case client.LoginEvent:
		bot.inGame.Store(true)
	case client.StateEvent:
		if ev.State != packetid.Play {
			bot.inGame.Store(false)
		}
	case client.DisconnectEvent, client.ConnectionFailedEvent:
		bot.inGame.Store(false)
	case client.LoginPacketEvent:
		if _, ok := ev.Packet.(*login.ClientboundLoginFinished); ok {
			e.stats.Configuring.Insert(uint64(bot.id))
		}
	case client.ReceiveHelloEvent:
		if ev.Packet.ShouldAuthenticate && (ev.Account == nil || ev.Account.AccessToken() == "") {
			name := bot.name
			if ev.Account != nil {
				name = ev.Account.Username()
			}
			e.stats.RecordEncryptionRequest(name)
		}
	case client.PacketReadErrorEvent:
		name := c.ServerUsername()
		if name == "" {
			name = "?"
		}
		e.stats.CountReadError(name, ev.Stream, ev.State)
	case client.PacketEvent:
		if ev.Packet == nil {
			return
		}
		if _, flags, ok := ReadMarker(ev.Packet); ok {
			bot.lockMu.Lock()
			if bot.lockOn != nil {
				e.sprint.countMarker(bot.lockOn, flags)
			}
			bot.lockMu.Unlock()
		}
	}
}

// forwarder converts a bot's events and sends them on, as they happen, until it is gone. Those from before its Started
// wait for that.
type forwarder struct {
	engine         *Engine
	bot            *engineBot
	sink           js.BotSink
	connectStarted time.Time
	diag           bool

	mu        sync.Mutex
	early     []client.Event
	converter *Converter // nil before Started
	ended     bool
}

func newForwarder(e *Engine, bot *engineBot, sink js.BotSink, connectStarted time.Time) *forwarder {
	return &forwarder{engine: e, bot: bot, sink: sink, connectStarted: connectStarted, diag: DiagEnabled()}
}

func (f *forwarder) handle(c *client.Client, event client.Event) {
	f.engine.observe(f.bot, c, event)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.converter == nil {
		f.early = append(f.early, event)
		return
	}
	f.forward(event)
}

func (f *forwarder) start(c *client.Client, ctl *BotCtl) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sink.Send(js.Started{ID: f.bot.id, Ctl: ctl})
	f.converter = NewConverter(f.bot.id, f.bot.name, c, f.engine.stats, f.connectStarted)
	for _, event := range f.early {
		f.forward(event)
	}
	f.early = nil
	go func() {
		// The client's last frame handed over its last events before it was done.
		<-c.Done()
		f.mu.Lock()
		defer f.mu.Unlock()
		f.end("disconnected")
	}()
}

func (f *forwarder) forward(event client.Event) {
	if f.ended {
		return
	}
	if f.diag {
		DiagEventBacklog(0, 0)
	}
	var end *js.Ended
	for _, message := range f.converter.Convert(event) {
		if ended, ok := message.(js.Ended); ok {
			end = &ended
			continue
		}
		f.sink.Send(message)
	}
	if end != nil {
		f.end(end.Reason)
	}
}

func (f *forwarder) end(reason string) {
	if f.ended {
		return
	}
	f.ended = true
	f.converter.Finish()
	f.engine.forget(f.bot)
	f.sink.Send(js.Ended{ID: f.bot.id, Reason: reason})
	// Close the client so a long run with rejoins does not keep ended bots.
	f.bot.c.Close()
}

// HostGameData is the engine's game data for a js host: the registries, the tool tables, block states, the class table
// and the vanilla data queries.
type HostGameData struct{}

func (HostGameData) RegistryJSON() string { return RegistryJSON() }

func (HostGameData) MiningJSON(block string) jsonv.Value { return MiningJSON(block) }

func (HostGameData) StateInfo(id uint32) jsonv.Value {
	result, err := Call(&BotCtl{}, "stateInfo", jsonv.Obj("id", jsonv.Uint(uint64(id))))
	if err != nil {
		return nil
	}
	return result.(js.Done).Value
}

func (HostGameData) SetClassTable(blocks, items, entities []uint16) (uint64, error) {
	return SetClassTable(blocks, items, entities)
}

func (HostGameData) ClassTable() (js.ClassTable, bool) {
	table, ok := GetClassTable()
	if !ok {
		return js.ClassTable{}, false
	}
	return js.ClassTable{Generation: table.Generation, Blocks: table.Blocks, Items: table.Items, Entities: table.Entities}, true
}

func (HostGameData) Query(what string, args jsonv.Value) (jsonv.Value, error) {
	return GameDataQuery(what, args)
}

// SetReceiveBuffer is `--rcvbuf`: SO_RCVBUF in bytes for every connection this process opens from now on (0: the
// system's).
func SetReceiveBuffer(bytes uint32) { conn.ReceiveBuffer.Store(bytes) }
