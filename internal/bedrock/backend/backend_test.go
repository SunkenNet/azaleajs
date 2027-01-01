package backend

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
)

func TestOnlyLocalOfflineServers(t *testing.T) {
	if address, err := Address("localhost"); err != nil || address.String() != DefaultServer {
		t.Fatalf("localhost: %v %v", address, err)
	}
	if address, err := Address("localhost:1234"); err != nil || address.Port() != 1234 {
		t.Fatalf("localhost:1234: %v %v", address, err)
	}
	if _, err := Address("[::1]:19132"); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"127.0.0.1:0", "example.org", "192.0.2.1:19132", "localhost.example.org"} {
		if _, err := Address(invalid); err == nil {
			t.Errorf("%s was accepted", invalid)
		}
	}
}

type recordingStats struct {
	js.Stats
	mu       sync.Mutex
	counters map[string]int64
	named    map[string]uint64
	notes    []string
}

func newRecordingStats() *recordingStats {
	return &recordingStats{counters: map[string]int64{}, named: map[string]uint64{}}
}

func (s *recordingStats) AddNamed(name string, amount uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.named[name] += amount
}

func (s *recordingStats) Count(counter string, delta int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.counters[counter] += delta
}

func (s *recordingStats) counter(name string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.counters[name]
}

func (s *recordingStats) RecordLoginTime(uint64)   {}
func (s *recordingStats) RecordJoin(uint64)        {}
func (s *recordingStats) RecordInPlay(string) bool { return true }
func (s *recordingStats) RecordFailedConnect(bot, reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notes = append(s.notes, bot+" failed: "+reason)
}
func (s *recordingStats) RecordDisconnected(bot, state, reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notes = append(s.notes, bot+" "+state+": "+reason)
}

type sink struct {
	messages chan js.BotMsg
}

func (s sink) Send(message js.BotMsg) {
	s.messages <- message
}

// fakeEndpoint stands in for the player's event loop: it walks one block toward +z per input it gets and keeps
// every request.
type fakeEndpoint struct {
	mu       sync.Mutex
	requests []string
	z        float64
	frames   int
	closed   bool
	// end is the state once the player was in the world for a moment, and digging what comes of a block.
	end     string
	digging []string
}

func (f *fakeEndpoint) call(request jsonv.Value) (jsonv.Value, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cmd := jsonv.Get(request, "cmd")
	if cmd != "state" {
		f.requests = append(f.requests, jsonv.Marshal(request))
	}
	switch cmd {
	case "state":
		f.frames++
		if f.frames < 3 {
			return jsonv.Obj("menu", jsonv.Obj("screen", "Connecting")), nil
		}
		if f.end != "" && f.frames > 5 {
			return jsonv.Parse(f.end)
		}
		return jsonv.Parse(`{"in_world":true,"screens":["Gameplay"],"chunks":{"loaded_columns":4},` +
			`"feet":[0,64,` + jsonv.FormatFloat(f.z) + `],"eye":[0,65.62,0],"health":{"current":20},"food":20,` +
			`"game_seconds":0,"frame_count":` + jsonv.Marshal(jsonv.Int(int64(f.frames))) +
			`,"messages":[{"source":"","message":"welcome","kind":"System"}]}`)
	case "input":
		if forward, _ := jsonv.AsF64(jsonv.Path(request, "move", "forward")); forward > 0 {
			f.z++
		}
		return nil, nil
	case "digging":
		result := f.digging[0]
		f.digging = f.digging[1:]
		return jsonv.Obj("result", result), nil
	case "chat":
		return nil, errors.New(`Bedrock: "unsupported command"`)
	}
	return nil, nil
}

func (f *fakeEndpoint) screenshot(jsonv.Value) (jsonv.Value, error) {
	return jsonv.Obj("png", ""), nil
}

func (f *fakeEndpoint) close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
}

func (f *fakeEndpoint) sent() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...)
}

func TestSessionEventsGotoAndShutdown(t *testing.T) {
	stats := newRecordingStats()
	messages := make(chan js.BotMsg, 256)
	fake := &fakeEndpoint{}
	spec := js.BotSpec{Username: "bot_0", Address: "localhost", Auth: js.AuthOffline{}}
	client, err := spawn(9, spec, sink{messages}, stats, func(address, name string) (endpoint, error) {
		if address != DefaultServer || name != "bot_0" {
			t.Errorf("opened %s as %s", address, name)
		}
		return fake, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for len(names) < 5 {
		select {
		case message := <-messages:
			if event, ok := message.(js.Event); ok {
				names = append(names, event.Name)
				if event.Name == "chat" && jsonv.Marshal(event.Data) != `{"sender":null,"message":"welcome",`+
					`"content":"welcome","json":{"text":"welcome"},"kind":"system","overlay":false,"whisper":false}` {
					t.Fatalf("chat %s", jsonv.Marshal(event.Data))
				}
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("events so far %v", names)
		}
	}
	if strings.Join(names, " ") != "bedrockReady login spawn setHealth chat" {
		t.Fatalf("events %v", names)
	}
	if _, err := client.Call("chat", jsonv.Obj("text", "hi")); err == nil || err.Error() != `Bedrock: "unsupported command"` {
		t.Fatalf("chat error %v", err)
	}
	if stats.named["chats"] != 1 {
		t.Fatalf("chats %v", stats.named)
	}
	result, err := client.Call("goto", jsonv.Obj("goal", jsonv.Obj("type", "near", "x", jsonv.Int(0),
		"y", jsonv.Int(64), "z", jsonv.Int(3), "range", jsonv.Float(0.5))))
	if err != nil {
		t.Fatal(err)
	}
	if value, err := poll(t, result.(js.Pending)); err != nil ||
		jsonv.Marshal(value) != `{"reached":true,"position":{"x":0,"y":64,"z":3.0}}` {
		t.Fatalf("goto %s %v", jsonv.Marshal(value), err)
	}
	if done, err := client.Call("pathState", nil); err != nil ||
		jsonv.Marshal(done.(js.Done).Value) != `{"calculating":false,"hasGoal":false,"partial":false,"path":[]}` {
		t.Fatalf("pathState %v %v", done, err)
	}
	if _, err := settle(t, client, jsonv.Obj("goal", jsonv.Obj("type", "follow"))); err == nil ||
		err.Error() != `unsupported Bedrock goal "follow"` {
		t.Fatalf("follow goal %v", err)
	}
	sent := fake.sent()
	if sent[1] != `{"cmd":"input","move":{"forward":1,"strafe":0},"sprint":false,"look":{"yaw":-0.0,"pitch":0}}` {
		t.Fatalf("steering %v", sent)
	}
	if last := sent[len(sent)-1]; last != `{"cmd":"input","move":{"forward":0,"strafe":0},"sprint":false}` {
		t.Fatalf("stop %v", sent)
	}
	if _, err := client.Call("disconnect", nil); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case message := <-messages:
			if ended, ok := message.(js.Ended); ok {
				if ended.Reason != "quit" || ended.ID != 9 {
					t.Fatalf("ended %+v", ended)
				}
				if !fake.closed || stats.counter("online") != 0 || stats.counter("connect_attempts") != 1 ||
					stats.counter("path_requests") != 1 || len(stats.notes) != 0 {
					t.Fatalf("closed %v counters %v notes %v", fake.closed, stats.counters, stats.notes)
				}
				if _, err := client.Call("chat", jsonv.Obj("text", "late")); err == nil ||
					err.Error() != "Bedrock player unavailable" {
					t.Fatalf("after the end %v", err)
				}
				return
			}
		case <-time.After(5 * time.Second):
			t.Fatal("never ended")
		}
	}
}

func poll(t *testing.T, pending js.Pending) (jsonv.Value, error) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if settled, value, err := pending.Poll(); settled {
			return value, err
		}
		if time.Now().After(deadline) {
			t.Fatal("never settled")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func settle(t *testing.T, client *Client, args jsonv.Value) (jsonv.Value, error) {
	t.Helper()
	result, err := client.Call("goto", args)
	if err != nil {
		return nil, err
	}
	return poll(t, result.(js.Pending))
}

func TestSpawnNeedsOfflineLoopback(t *testing.T) {
	never := func(string, string) (endpoint, error) { return nil, errors.New("opened") }
	microsoft := js.BotSpec{Username: "a", Address: "localhost", Auth: js.AuthMicrosoft{Email: "x"}}
	if _, err := spawn(1, microsoft, sink{}, newRecordingStats(), never); err == nil ||
		err.Error() != "Bedrock needs offline auth without simulated or handshakeHost" {
		t.Fatal(err)
	}
	remote := js.BotSpec{Username: "a", Address: "example.org", Auth: js.AuthOffline{}}
	if _, err := spawn(1, remote, sink{}, newRecordingStats(), never); err == nil {
		t.Fatal("remote server accepted")
	}
}

func TestOpsBecomeTheRustBridgeRequests(t *testing.T) {
	client := &Client{snapshot: &sharedSnapshot{}, stats: newRecordingStats()}
	client.snapshot.state = jsonv.Obj("position", jsonv.Obj("x", jsonv.Int(0), "y", jsonv.Int(64), "z", jsonv.Int(0)))
	for _, c := range []struct{ op, args, want string }{
		{"sendCommand", `{"command":"//time set day"}`, `{"cmd":"chat","text":"/time set day"}`},
		{"walk", `{"direction":"backwardLeft"}`, `{"cmd":"input","move":{"forward":-1,"strafe":-1},"sprint":false}`},
		{"sprint", `{}`, `{"cmd":"input","move":{"forward":0,"strafe":0},"sprint":true}`},
		{"setDirection", `{"yRot":10,"xRot":-5.5}`, `{"cmd":"input","look":{"yaw":10,"pitch":-5.5}}`},
		{"lookAt", `{"x":0,"z":5}`, `{"cmd":"input","look":{"yaw":-0.0,"pitch":17.952324309360286}}`},
		{"entityInteract", `{"id":12}`, `{"cmd":"entityInteract","target":12}`},
		{"swingArm", `{}`, `{"cmd":"swing"}`},
		{"setJumping", `{"jumping":true}`, `{"cmd":"input","jump":true}`},
		{"setSelectedHotbarSlot", `{"slot":2}`, `{"cmd":"input","hotbar":3}`},
		{"loadedColumns", `{}`, `{"cmd":"loadedColumns","x":null,"z":null}`},
		{"lineOfSight", `{"x":1,"y":2,"z":3,"targets":[]}`,
			`{"cmd":"lineOfSight","pairs":null,"targets":[],"from":[1,2,3]}`},
		{"raycast", `{"x":1,"y":2,"z":3,"tx":4,"ty":5,"tz":6}`, `{"cmd":"raycast","from":[1,2,3],"to":[4,5,6]}`},
		{"bedrockInput", `{"press":["key.jump"],"cmd":"x"}`, `{"press":["key.jump"],"cmd":"input"}`},
		{"screenshot", `{"width":64}`, `{"cmd":"screenshot","options":{"width":64}}`},
		{"attack", `{"id":12}`, `{"cmd":"attack","target":12}`},
		{"mine", `{"x":1.5,"y":-3,"z":-0.5}`, `{"cmd":"dig","x":1,"y":-3,"z":-1,"seconds":null}`},
		{"blockInteract", `{"x":1,"y":2,"z":3,"face":"north"}`, `{"cmd":"useBlock","x":1,"y":2,"z":3,"face":"north"}`},
		{"answerDialog", `{"button":"Yes","values":{"a":1}}`, `{"cmd":"answer","button":"Yes","values":{"a":1}}`},
		{"closeDialog", `{"busy":true}`, `{"cmd":"closeDialog","busy":true}`},
		{"screenLayout", `{"name":"label"}`, `{"cmd":"screenLayout","name":"label"}`},
		{"pointAt", `{"x":10.5,"y":20}`, `{"cmd":"pointAt","at":[10.5,20],"by":0.0,"kind":"","shift":false,"typed":null}`},
		{"scrollAt", `{"x":1,"y":2,"by":-15}`, `{"cmd":"scrollAt","at":[1,2],"by":-15.0,"kind":"","shift":false,"typed":null}`},
		{"clickAt", `{"x":1,"y":2,"button":"right","shift":true,"text":"Ann"}`, `{"cmd":"clickAt","at":[1,2],"by":0.0,"kind":"right","shift":true,"typed":"Ann"}`},
		{"moveItem", `{"from":{"container":"cursor","slot":0},"to":{"container":"armor","slot":1}}`,
			`{"cmd":"moveItem","source":{"container":"cursor","slot":0},"dest":{"container":"armor","slot":1},"count":0}`},
		{"signUpdate", `{"lines":["a","b"],"front":false}`, `{"cmd":"signUpdate","back":"a\nb"}`},
		{"bedrockState", `{"topics":["sky"]}`, `{"cmd":"bedrockState","topics":["sky"]}`},
		{"findBlocks", `{"names":["stone"],"maxDistance":8,"count":2}`, `{"cmd":"findBlocks","names":["stone"],"radius":8.0,"limit":2,"from":[0,64,0]}`},
	} {
		command, query, err := client.command(c.op, parse(t, c.args))
		if err != nil || query || jsonv.Marshal(command) != c.want {
			t.Errorf("%s: %s %v %v, want %s", c.op, jsonv.Marshal(command), query, err, c.want)
		}
	}
	for op, message := range map[string]string{"walk": "unknown walk direction up",
		"setSelectedHotbarSlot": "slot required", "recordStart": "recording needs a path"} {
		if _, _, err := client.command(op, parse(t, `{"direction":"up"}`)); err == nil || err.Error() != message {
			t.Errorf("%s: %v", op, err)
		}
	}
	if _, _, err := client.command("bedrockInput", jsonv.Int(1)); err == nil || err.Error() != "input must be an object" {
		t.Errorf("bedrockInput: %v", err)
	}
	if _, query, _ := client.command("inventory", nil); !query {
		t.Error("inventory is the snapshot's")
	}
	dir := t.TempDir()
	command, _, err := client.command("recordStart", jsonv.Obj("path", dir+"/clips/./a.mp4", "fps", jsonv.Int(24)))
	if err != nil || jsonv.Marshal(command) != `{"cmd":"record_start","path":`+jsonv.Marshal(filepath.Join(dir, "clips", "a.mp4"))+
		`,"fps":24,"audio":true,"fixed_clock":false}` {
		t.Fatalf("recordStart %s %v", jsonv.Marshal(command), err)
	}
	if _, _, err := client.command("traceStart", jsonv.Obj("path", dir+"/a.gob")); err == nil ||
		err.Error() != "expected a .gob.gz path" {
		t.Fatalf("traceStart %v", err)
	}
}

// The server ends the session: scripts are told why, and the last state says so too.
func TestTheReasonOfADisconnectReachesScripts(t *testing.T) {
	messages := make(chan js.BotMsg, 256)
	fake := &fakeEndpoint{end: `{"in_world":false,"disconnect":{"reason":"kicked","code":55,"message":"go away"}}`}
	client, err := spawn(9, js.BotSpec{Username: "bot_0", Address: "localhost", Auth: js.AuthOffline{}}, sink{messages}, newRecordingStats(),
		func(string, string) (endpoint, error) { return fake, nil })
	if err != nil {
		t.Fatal(err)
	}
	told := ""
	for {
		select {
		case message := <-messages:
			if event, ok := message.(js.Event); ok && event.Name == "disconnect" {
				told = jsonv.Marshal(event.Data)
			}
			if ended, ok := message.(js.Ended); ok {
				if ended.Reason != "disconnected (kicked): go away" || told != `{"reason":"go away","json":{"text":"go away"},"kicked":true,"name":"kicked","code":55}` {
					t.Fatal(ended.Reason, told)
				}
				state, err := client.Call("bedrockState", nil)
				if err != nil || jsonv.Marshal(jsonv.Path(state.(js.Done).Value, "disconnect", "message")) != `"go away"` {
					t.Fatal(state, err)
				}
				return
			}
		case <-time.After(5 * time.Second):
			t.Fatal("never ended")
		}
	}
}

func TestMiningResolvesWhenTheBlockBreaks(t *testing.T) {
	for result, want := range map[string]string{"broken": "", "stopped": "mining ended: stopped"} {
		messages := make(chan js.BotMsg, 256)
		fake := &fakeEndpoint{digging: []string{"breaking", "breaking", result}}
		client, err := spawn(9, js.BotSpec{Username: "bot_0", Address: "localhost", Auth: js.AuthOffline{}}, sink{messages}, newRecordingStats(),
			func(string, string) (endpoint, error) { return fake, nil })
		if err != nil {
			t.Fatal(err)
		}
		pending, err := client.Call("mine", parse(t, `{"x":1,"y":2,"z":3}`))
		if err != nil {
			t.Fatal(err)
		}
		_, err = poll(t, pending.(js.Pending))
		if got := fmt.Sprint(err); want == "" && err != nil || want != "" && got != want {
			t.Error(result, err)
		}
		if sent := fake.sent(); sent[0] != `{"cmd":"dig","x":1,"y":2,"z":3,"seconds":null}` || len(sent) != 4 {
			t.Error(sent)
		}
		client.Disconnect()
	}
}

func TestPathExtensions(t *testing.T) {
	for path, want := range map[string]string{"a.png": "png", "dir/.png": "", "x.tar.gz": "gz", "noext": "",
		"a.": ""} {
		if got := extension(path); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
}

func TestResizeAsTheImageCrateDoes(t *testing.T) {
	source := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	source.SetNRGBA(0, 0, color.NRGBA{0, 10, 200, 255})
	source.SetNRGBA(1, 0, color.NRGBA{255, 11, 100, 255})
	out := resizeTriangle(source, 1, 1)
	if got := out.NRGBAAt(0, 0); got != (color.NRGBA{128, 11, 150, 255}) {
		t.Fatalf("downscale %v", got)
	}
	same := resizeTriangle(source, 2, 1)
	if same.NRGBAAt(0, 0) != source.NRGBAAt(0, 0) || same.NRGBAAt(1, 0) != source.NRGBAAt(1, 0) {
		t.Fatal("identity resize changed pixels")
	}
	up := resizeTriangle(source, 4, 1)
	if got := []uint8{up.NRGBAAt(0, 0).R, up.NRGBAAt(1, 0).R, up.NRGBAAt(2, 0).R, up.NRGBAAt(3, 0).R}; got[0] != 0 ||
		got[1] != 64 || got[2] != 191 || got[3] != 255 {
		t.Fatalf("upscale %v", got)
	}
}
