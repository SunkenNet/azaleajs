// Package backend runs one in-process headless Bedrock player per bot. Only the session
// goroutine talks to its player's event loop; scripts read snapshots and send actions through a channel.
package backend

import (
	"errors"
	"fmt"
	"math"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
)

const DefaultServer = "127.0.0.1:19132"

const (
	opTimeout    = 35 * time.Second
	tickInterval = 50 * time.Millisecond
	spawnTimeout = 90 * time.Second
	goalTimeout  = 15 * time.Second
	queueSize    = 8
)

func Address(server string) (netip.AddrPort, error) {
	server = strings.TrimSpace(server)
	normalized := server
	if server == "localhost" || strings.HasPrefix(server, "localhost:") {
		normalized = strings.Replace(server, "localhost", "127.0.0.1", 1)
	}
	var address netip.AddrPort
	if ip, err := netip.ParseAddr(normalized); err == nil && ip.Zone() == "" {
		address = netip.AddrPortFrom(ip, 19132)
	} else if parsed, err := netip.ParseAddrPort(normalized); err == nil && parsed.Addr().Zone() == "" {
		address = parsed
	} else {
		return netip.AddrPort{}, errors.New(
			"Bedrock needs localhost or a loopback IP and optional port: invalid socket address syntax")
	}
	if !address.Addr().IsLoopback() || address.Addr().Is4In6() || address.Port() == 0 {
		return netip.AddrPort{}, errors.New("Bedrock tests require a loopback server with a nonzero port")
	}
	return address, nil
}

// Lifecycle is what a session records about its connection beyond js.Stats: azaleajs_engine::Stats's connection
// counters (connect_attempts, connected, logins, sessions, online, disconnects, lost, errors, ticks, path_requests),
// login and join times, and connection lines. An engine's Stats that implements it gets them.
type Lifecycle interface {
	Count(counter string, delta int64)
	RecordLoginTime(millis uint64)
	RecordJoin(millis uint64)
	RecordInPlay(bot string) bool
	RecordFailedConnect(bot, reason string)
	RecordDisconnected(bot, state, reason string)
}

type unrecorded struct{}

func (unrecorded) Count(string, int64)                       {}
func (unrecorded) RecordLoginTime(uint64)                    {}
func (unrecorded) RecordJoin(uint64)                         {}
func (unrecorded) RecordInPlay(string) bool                  { return false }
func (unrecorded) RecordFailedConnect(string, string)        {}
func (unrecorded) RecordDisconnected(string, string, string) {}

func lifecycleOf(stats js.Stats) Lifecycle {
	if lifecycle, ok := stats.(Lifecycle); ok {
		return lifecycle
	}
	return unrecorded{}
}

// Bedrock starts in-process Bedrock players for the script host.
type Bedrock struct{}

var _ js.Bedrock = Bedrock{}

func (Bedrock) Available() error {
	return nil
}

func (Bedrock) Spawn(id js.BotID, spec js.BotSpec, sink js.BotSink, stats js.Stats) (js.Backend, error) {
	return Spawn(id, spec, sink, stats)
}

type outcome struct {
	value jsonv.Value
	err   error
}

type request struct {
	command jsonv.Value
	result  chan outcome
}

type Client struct {
	mu       sync.Mutex
	closed   bool
	tx       chan request
	stop     *atomic.Bool
	snapshot *sharedSnapshot
	stats    js.Stats
}

var _ js.Backend = (*Client)(nil)

type sharedSnapshot struct {
	sync.RWMutex
	snapshot
}

func Spawn(id js.BotID, spec js.BotSpec, sink js.BotSink, stats js.Stats) (*Client, error) {
	return spawn(id, spec, sink, stats, func(address, name string) (endpoint, error) {
		return launch(address, name)
	})
}

func spawn(id js.BotID, spec js.BotSpec, sink js.BotSink, stats js.Stats,
	open func(address, name string) (endpoint, error)) (*Client, error) {
	if _, offline := spec.Auth.(js.AuthOffline); !offline || spec.Simulated || spec.HandshakeHost != nil {
		return nil, errors.New("Bedrock needs offline auth without simulated or handshakeHost")
	}
	address, err := Address(spec.Address)
	if err != nil {
		return nil, err
	}
	name := spec.Username
	client := &Client{tx: make(chan request, queueSize), stop: &atomic.Bool{}, snapshot: &sharedSnapshot{},
		stats: stats}
	s := &session{id: id, sink: sink, stats: stats, lifecycle: lifecycleOf(stats), stop: client.stop, rx: client.tx,
		snapshot: client.snapshot, ticks: &atomic.Uint32{}}
	s.lifecycle.Count("connect_attempts", 1)
	go func() {
		control, err := open(address.String(), name)
		if err == nil {
			err = s.run(control, name)
			control.close()
		}
		quit := s.stop.Load()
		reason := "disconnected"
		if quit {
			reason = "quit"
		} else if err != nil {
			reason = err.Error()
		}
		if s.online {
			s.lifecycle.Count("online", -1)
			s.lifecycle.Count("disconnects", 1)
			if !quit {
				s.lifecycle.Count("lost", 1)
				s.lifecycle.RecordDisconnected(name, "play", reason)
			}
		} else if !quit {
			s.lifecycle.RecordFailedConnect(name, reason)
			s.lifecycle.Count("errors", 1)
		}
		client.close()
		s.abandon()
		sink.Send(js.Ended{ID: id, Reason: reason})
	}()
	return client, nil
}

func (c *Client) Disconnect() {
	c.stop.Store(true)
}

func (c *Client) Scan(js.ScanParams, *[]int32) bool {
	return false
}

func (c *Client) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
}

func (c *Client) request(command jsonv.Value) (chan outcome, error) {
	result := make(chan outcome, 1)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, errors.New("Bedrock player unavailable")
	}
	select {
	case c.tx <- request{command: command, result: result}:
		return result, nil
	default:
		return nil, errors.New("Bedrock player unavailable")
	}
}

func (c *Client) Call(op string, args jsonv.Value) (js.OpResult, error) {
	if op == "goto" {
		result, err := c.request(jsonv.Obj("cmd", "goto", "goal", jsonv.Get(args, "goal")))
		if err != nil {
			return nil, err
		}
		return js.Pending{Poll: func() (bool, jsonv.Value, error) {
			select {
			case answer, ok := <-result:
				if !ok {
					return true, nil, errors.New("Bedrock client disconnected")
				}
				return true, answer.value, answer.err
			default:
				return false, nil, nil
			}
		}}, nil
	}
	value, err := c.call(op, args)
	if err != nil {
		return nil, err
	}
	return js.Done{Value: value}, nil
}

func (c *Client) call(op string, args jsonv.Value) (jsonv.Value, error) {
	if op == "disconnect" {
		c.Disconnect()
		return nil, nil
	}
	command, query, err := c.command(op, args)
	if err != nil {
		return nil, err
	}
	if query {
		c.snapshot.RLock()
		defer c.snapshot.RUnlock()
		return c.snapshot.query(op, args)
	}
	result, err := c.request(command)
	if err != nil {
		return nil, err
	}
	timer := time.NewTimer(opTimeout)
	defer timer.Stop()
	select {
	case answer, ok := <-result:
		if !ok {
			return nil, fmt.Errorf("Bedrock op %s did not answer: channel is empty and disconnected", op)
		}
		return answer.value, answer.err
	case <-timer.C:
		return nil, fmt.Errorf("Bedrock op %s did not answer: timed out waiting on channel", op)
	}
}

// command is the player request an op becomes, or query when the snapshot answers it.
func (c *Client) command(op string, args jsonv.Value) (jsonv.Value, bool, error) {
	xyz := func(x, y, z string) []jsonv.Value {
		return []jsonv.Value{jsonv.Get(args, x), jsonv.Get(args, y), jsonv.Get(args, z)}
	}
	switch op {
	case "chat", "sendCommand":
		var text string
		if op == "chat" {
			text, _ = jsonv.AsString(jsonv.Get(args, "text"))
		} else {
			command, _ := jsonv.AsString(jsonv.Get(args, "command"))
			text = "/" + strings.TrimLeft(command, "/")
		}
		if strings.HasPrefix(text, "/") {
			c.stats.AddNamed("commands", 1)
		} else {
			c.stats.AddNamed("chats", 1)
		}
		return jsonv.Obj("cmd", "chat", "text", text), false, nil
	case "walk", "sprint":
		direction, ok := jsonv.AsString(jsonv.Get(args, "direction"))
		if !ok {
			direction = "none"
		}
		command, err := movement(direction, op == "sprint")
		return command, false, err
	case "setDirection":
		return jsonv.Obj("cmd", "input", "look", jsonv.Obj("yaw", jsonv.Get(args, "yRot"),
			"pitch", jsonv.Get(args, "xRot"))), false, nil
	case "lookAt":
		c.snapshot.RLock()
		defer c.snapshot.RUnlock()
		command, err := c.snapshot.lookAt(args)
		return command, false, err
	case "entityInteract":
		return jsonv.Obj("cmd", "entityInteract", "target", jsonv.Get(args, "id")), false, nil
	case "swingArm":
		return jsonv.Obj("cmd", "input", "press", []jsonv.Value{"MouseLeft"}), false, nil
	case "startUseItem":
		return jsonv.Obj("cmd", "input", "press", []jsonv.Value{"MouseRight"}), false, nil
	case "jump":
		return jsonv.Obj("cmd", "input", "press", []jsonv.Value{"key.jump"}), false, nil
	case "setJumping":
		return jsonv.Obj("cmd", "input", "jump", jsonv.Get(args, "jumping")), false, nil
	case "setCrouching":
		return jsonv.Obj("cmd", "input", "sneak", jsonv.Get(args, "crouching")), false, nil
	case "setSelectedHotbarSlot":
		slot, ok := jsonv.AsU64(jsonv.Get(args, "slot"))
		if !ok {
			return nil, false, errors.New("slot required")
		}
		return jsonv.Obj("cmd", "input", "hotbar", jsonv.Uint(slot+1)), false, nil
	case "startGoto":
		return jsonv.Obj("cmd", "startGoto", "goal", jsonv.Get(args, "goal")), false, nil
	case "stopPathfinding":
		return jsonv.Obj("cmd", "stopPathfinding"), false, nil
	case "screenshot":
		return jsonv.Obj("cmd", "screenshot", "options", args), false, nil
	case "recordStart":
		path, err := outputPath(args, "recording needs a path", "expected a .mp4 path",
			func(path string) bool { return extension(path) == "mp4" })
		if err != nil {
			return nil, false, err
		}
		fps := uint64(30)
		if value, ok := jsonv.AsU64(jsonv.Get(args, "fps")); ok {
			fps = value
		}
		audio := true
		if value, ok := jsonv.AsBool(jsonv.Get(args, "audio")); ok {
			audio = value
		}
		return jsonv.Obj("cmd", "record_start", "path", path, "fps", jsonv.Uint(fps), "audio", audio,
			"fixed_clock", false), false, nil
	case "recordStop":
		return jsonv.Obj("cmd", "record_stop"), false, nil
	case "traceStart":
		path, err := outputPath(args, "a movie trace needs a path", "expected a .gob.gz path",
			func(path string) bool { return strings.HasSuffix(path, ".gob.gz") })
		if err != nil {
			return nil, false, err
		}
		return jsonv.Obj("cmd", "trace_start", "path", path), false, nil
	case "traceStop":
		return jsonv.Obj("cmd", "trace_stop"), false, nil
	case "loadedColumns", "column":
		return jsonv.Obj("cmd", op, "x", jsonv.Get(args, "x"), "z", jsonv.Get(args, "z")), false, nil
	case "lineOfSight":
		return jsonv.Obj("cmd", op, "pairs", jsonv.Get(args, "pairs"), "targets", jsonv.Get(args, "targets"),
			"from", xyz("x", "y", "z")), false, nil
	case "blockAt", "raycast":
		return jsonv.Obj("cmd", op, "from", xyz("x", "y", "z"), "to", xyz("tx", "ty", "tz")), false, nil
	case "bedrockInput":
		input, ok := jsonv.AsObject(args)
		if !ok {
			return nil, false, errors.New("input must be an object")
		}
		command := input.Clone()
		command.Set("cmd", "input")
		return command, false, nil
	}
	return nil, true, nil
}

// absolute is std::path::absolute: the working directory joined on a relative path, without resolving links (and
// on POSIX keeping `..`).
func absolute(path string) (string, error) {
	if path == "" {
		return "", errors.New("cannot make an empty path absolute")
	}
	if runtime.GOOS == "windows" {
		return filepath.Abs(path)
	}
	if !filepath.IsAbs(path) {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		path = cwd + "/" + path
	}
	var parts []string
	for _, part := range strings.Split(path, "/") {
		if part != "" && part != "." {
			parts = append(parts, part)
		}
	}
	out := "/" + strings.Join(parts, "/")
	if strings.HasPrefix(path, "//") && !strings.HasPrefix(path, "///") {
		out = "/" + out
	}
	if strings.HasSuffix(path, "/") && len(parts) > 0 {
		out += "/"
	}
	return out, nil
}

// outputPath is the absolute form of the path argument, once accept takes it and its folder exists.
func outputPath(args jsonv.Value, missing, expected string, accept func(string) bool) (string, error) {
	text, ok := jsonv.AsString(jsonv.Get(args, "path"))
	if !ok {
		return "", errors.New(missing)
	}
	path, err := absolute(text)
	if err != nil {
		return "", err
	}
	if !accept(path) {
		return "", errors.New(expected)
	}
	return path, os.MkdirAll(filepath.Dir(path), 0o755)
}

// Forward and strafe for each walk direction.
var directions = map[string][2]int64{"none": {0, 0}, "forward": {1, 0}, "backward": {-1, 0}, "left": {0, -1},
	"right": {0, 1}, "forwardLeft": {1, -1}, "forwardRight": {1, 1}, "backwardLeft": {-1, -1}, "backwardRight": {-1, 1}}

func movement(direction string, sprint bool) (*jsonv.Object, error) {
	move, ok := directions[direction]
	if !ok {
		return nil, fmt.Errorf("unknown walk direction %s", direction)
	}
	return jsonv.Obj("cmd", "input", "move", jsonv.Obj("forward", jsonv.Int(move[0]), "strafe", jsonv.Int(move[1])),
		"sprint", sprint), nil
}

type session struct {
	id        js.BotID
	sink      js.BotSink
	stats     js.Stats
	lifecycle Lifecycle
	stop      *atomic.Bool
	rx        chan request
	snapshot  *sharedSnapshot
	ticks     *atomic.Uint32
	online    bool
	goal      *goal
}

type goal struct {
	point    jsonv.Value
	reply    chan outcome
	deadline time.Time
}

func (s *session) event(name string, data jsonv.Value) {
	s.sink.Send(js.Event{ID: s.id, Name: name, Data: data})
}

// receive waits for a request until deadline, taking one already queued first even when the deadline has passed.
func (s *session) receive(deadline time.Time) (request, bool) {
	select {
	case r := <-s.rx:
		return r, true
	default:
	}
	wait := time.Until(deadline)
	if wait <= 0 {
		return request{}, false
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case r := <-s.rx:
		return r, true
	case <-timer.C:
		return request{}, false
	}
}

func (s *session) run(control endpoint, name string) error {
	start := time.Now()
	next := start
	for !s.stop.Load() {
		// Serve queued actions even if rendering the last frame took >50 ms.
		if r, ok := s.receive(next); ok {
			s.action(control, r)
			if time.Now().Before(next) {
				continue
			}
		}
		next = time.Now().Add(tickInterval)
		state, err := control.call(jsonv.Obj("cmd", "state"))
		if err != nil {
			return err
		}
		if !s.online && !ready(state) {
			if time.Since(start) >= spawnTimeout {
				return fmt.Errorf("BDS spawn timed out (%s)", jsonv.Display(jsonv.Path(state, "menu", "screen")))
			}
			continue
		}
		if jsonv.Get(state, "in_world") != true {
			return fmt.Errorf("left BDS (%s)", jsonv.Display(jsonv.Path(state, "menu", "screen")))
		}
		s.snapshot.Lock()
		events := s.snapshot.update(state, s.id)
		s.snapshot.Unlock()
		if !s.online {
			s.online = true
			elapsed := uint64(time.Since(start).Milliseconds())
			s.lifecycle.Count("connected", 1)
			s.lifecycle.Count("logins", 1)
			s.lifecycle.RecordLoginTime(elapsed)
			s.lifecycle.RecordJoin(elapsed)
			s.lifecycle.RecordInPlay(name)
			s.lifecycle.Count("sessions", 1)
			s.lifecycle.Count("online", 1)
			s.event("bedrockReady", nil)
			s.event("login", nil)
			s.event("spawn", nil)
		}
		for _, e := range events {
			s.event(e.name, e.data)
		}
		if err := s.stepGoal(control); err != nil {
			return err
		}
		s.lifecycle.Count("ticks", 1)
		if s.ticks.Add(1) == 1 {
			s.sink.Send(js.Tick{ID: s.id, Ticks: s.ticks})
		}
	}
	return nil
}

func (s *session) action(control endpoint, r request) {
	var value jsonv.Value
	var err error
	cmd, _ := jsonv.AsString(jsonv.Get(r.command, "cmd"))
	switch cmd {
	case "screenshot":
		value, err = control.screenshot(jsonv.Get(r.command, "options"))
	case "startGoto", "goto":
		point := jsonv.Get(r.command, "goal")
		switch jsonv.Get(point, "type") {
		case "near", "nearXZ", "block", "xz":
		default:
			r.result <- outcome{err: fmt.Errorf("unsupported Bedrock goal %s", jsonv.Display(jsonv.Get(point, "type")))}
			return
		}
		s.endGoal(false)
		wait := cmd == "goto"
		next := &goal{point: point, deadline: time.Now().Add(goalTimeout)}
		if wait {
			next.reply = r.result
		}
		s.goal = next
		s.snapshot.Lock()
		s.snapshot.walking = true
		s.snapshot.Unlock()
		s.lifecycle.Count("path_requests", 1)
		if wait {
			return
		}
	case "stopPathfinding":
		s.endGoal(false)
		stop, _ := movement("none", false)
		value, err = control.call(stop)
	default:
		value, err = control.call(r.command)
	}
	r.result <- outcome{value: value, err: err}
}

func (s *session) endGoal(reached bool) {
	if s.goal == nil {
		return
	}
	current := s.goal
	s.goal = nil
	s.snapshot.Lock()
	s.snapshot.walking = false
	position := jsonv.Clone(jsonv.Get(s.snapshot.state, "position"))
	s.snapshot.Unlock()
	if current.reply != nil {
		current.reply <- outcome{value: jsonv.Obj("reached", reached, "position", position)}
	}
}

// stepGoal steers straight at the goal for follow scripts. The client applies collision and gravity.
func (s *session) stepGoal(control endpoint) error {
	if s.goal == nil {
		return nil
	}
	s.snapshot.RLock()
	dx, dy, dz, err := s.snapshot.delta(s.goal.point)
	s.snapshot.RUnlock()
	if err != nil {
		return err
	}
	if kind := jsonv.Get(s.goal.point, "type"); kind == "nearXZ" || kind == "xz" {
		dy = 0
	}
	reached := math.Hypot(math.Hypot(dx, dz), dy) <= f64Or(jsonv.Get(s.goal.point, "range"), 0.65)
	if reached || !time.Now().Before(s.goal.deadline) {
		s.endGoal(reached)
		stop, _ := movement("none", false)
		_, err := control.call(stop)
		return err
	}
	command, _ := movement("forward", false)
	command.Set("look", jsonv.Obj("yaw", jsonv.Float(-degrees(math.Atan2(dx, dz))), "pitch", jsonv.Int(0)))
	_, err = control.call(command)
	return err
}

// abandon drops what the session still owed when it ended: a waiting goto and the queued requests see their
// channel closed.
func (s *session) abandon() {
	if s.goal != nil && s.goal.reply != nil {
		close(s.goal.reply)
	}
	s.goal = nil
	for {
		select {
		case r := <-s.rx:
			close(r.result)
		default:
			return
		}
	}
}
