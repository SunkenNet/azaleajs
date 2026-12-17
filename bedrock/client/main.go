// One headless player. The event loop owns the world and all script-visible state.
package main

import (
	"crypto/rand"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"log"
	"net"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/login"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

type object = map[string]any
type vec = mgl32.Vec3
type request struct {
	Trace                  bool
	ID, Target             uint64
	From, To               vec
	X, Z                   int32
	Pairs                  [][6]float32
	Targets                []struct{ X, Y, Z float32 }
	Token, Cmd, Text, Path string
	Look                   *struct{ Yaw, Pitch float32 }
	Move                   *struct{ Forward, Strafe float32 }
	Jump, Sprint, Sneak    *bool
	Press                  []string
	Hotbar, FPS            int
}

func main() {
	addr := flag.String("address", "", "loopback BDS address")
	name := flag.String("name", "", "offline username")
	path := flag.String("endpoint", "", "private endpoint filename")
	trace := flag.String("replay", "", "render camera traces from this folder")
	movie := flag.String("movie", "", "render every tick of a movie trace")
	packs := flag.String("packs", "", "comma-separated resource pack folders, top of the stack first")
	size := flag.String("size", "320x180", "movie frame size")
	flag.Parse()
	if config := os.Getenv("AZALEAJS_BEDROCK_FIT"); config != "" {
		if err := loadTuning(config); err != nil {
			log.Fatal(err)
		}
	}
	if *movie != "" {
		var w, h int
		if _, err := fmt.Sscanf(*size, "%dx%d", &w, &h); err != nil {
			log.Fatal(err)
		}
		if err := replayMovie(*movie, strings.Split(*packs, ","), w, h); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *trace != "" {
		if err := replay(*trace); err != nil {
			log.Fatal(err)
		}
		return
	}
	a, err := netip.ParseAddrPort(*addr)
	if err != nil || !a.Addr().IsLoopback() || a.Port() == 0 || *path == "" {
		log.Fatal("expected a loopback address and private endpoint")
	}
	if err := serve(*addr, *name, *path); err != nil {
		log.Fatal(err)
	}
}

func serve(addr, name, path string) error {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer l.Close()
	token := rand.Text()
	data, _ := json.Marshal(object{"pid": os.Getpid(), "port": l.Addr().(*net.TCPAddr).Port, "token": token})
	if err = os.WriteFile(path+".tmp", data, 0600); err != nil {
		return err
	}
	if err = os.Rename(path+".tmp", path); err != nil {
		return err
	}
	rpc, err := l.Accept()
	if err != nil {
		return err
	}
	defer rpc.Close()
	requests := make(chan request)
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer close(requests)
		dec := json.NewDecoder(rpc)
		for {
			var r request
			if dec.Decode(&r) != nil || r.Token != token {
				return
			}
			select {
			case requests <- r:
			case <-done:
				return
			}
		}
	}()
	enc := json.NewEncoder(rpc)
	type joined struct {
		c     *minecraft.Conn
		order map[string]int
	}
	ready := make(chan joined)
	failed := make(chan error, 1)
	incoming := make(chan packet.Packet, 128)
	go func() {
		world.DefaultBlockRegistry.Finalize()
		order := map[string]int{}
		d := minecraft.Dialer{IdentityData: login.IdentityData{DisplayName: name}, DisablePortFollowing: true,
			DownloadResourcePack: func(id uuid.UUID, _ string, current, _ int) bool {
				order[id.String()] = current
				return true
			}}
		c, e := d.DialTimeout("nethernet", "http://"+addr, 25*time.Second)
		if e != nil {
			failed <- e
			return
		}
		if e = c.DoSpawnTimeout(45 * time.Second); e != nil {
			c.Close()
			failed <- e
			return
		}
		select {
		case ready <- joined{c, order}:
		case <-done:
			c.Close()
			return
		}
		for {
			p, e := c.ReadPacket()
			if e != nil {
				failed <- e
				return
			}
			select {
			case incoming <- p:
			case <-done:
				return
			}
		}
	}()
	var s *session
	tick := time.NewTicker(time.Second / 20)
	defer tick.Stop()
	var capture <-chan time.Time
	defer func() {
		if s != nil && s.movie != nil {
			s.movie.stop()
		}
	}()
	for {
		select {
		case err := <-failed:
			return err
		case j := <-ready:
			c := j.c
			defer c.Close()
			s = newSession(c, j.order)
			if err := c.WritePacket(&packet.ServerBoundLoadingScreen{Type: packet.LoadingScreenTypeEnd}); err != nil {
				return err
			}
		case p := <-incoming:
			if err := s.receive(p); err != nil {
				return err
			}
		case <-tick.C:
			if s != nil {
				if err := s.step(); err != nil {
					return err
				}
			}
		case <-capture:
			s.movie.frame(s)
		case r, ok := <-requests:
			if !ok {
				return nil
			}
			var result any
			var err error
			if r.Cmd != "quit" {
				if s == nil {
					if r.Cmd == "state" {
						result = object{"menu": object{"screen": "Connecting"}}
					} else {
						err = fmt.Errorf("still connecting")
					}
				} else {
					result, err = s.call(r)
					capture = nil
					if s.movie != nil {
						capture = s.movie.timer.C
					}
				}
			}
			reply := object{"id": r.ID, "ok": err == nil, "result": result}
			if err != nil {
				reply["error"] = err.Error()
			}
			if err = enc.Encode(reply); err != nil || r.Cmd == "quit" {
				return err
			}
		}
	}
}

type session struct {
	views int
	c     *minecraft.Conn
	data  minecraft.GameData
	terrain
	effects
	pos, velocity                              vec
	yaw, pitch, forward, strafe                float32
	ground, jump, tap, sprint, sneak, teleport bool
	tick, sequence                             uint64
	health, food                               float32
	held                                       int
	inventory                                  map[uint32][]protocol.ItemInstance
	items                                      map[int32]string
	actors                                     map[uint64]*actor
	messages                                   []object
	form                                       any
	movie                                      *recording
	audio                                      mixer
	assets                                     *assets
	freeCamera                                 *cameraPose
	hand                                       *posedModel
	skin                                       *image.NRGBA
	hideBody                                   bool
	dayTime                                    int32
	propertyDefs                               map[string][]propertyDef
	tracer                                     *movieTrace
}
type actor struct {
	ID          uint64         `json:"runtime_id"`
	Kind        string         `json:"type"`
	Name        string         `json:"name"`
	Position    vec            `json:"position"`
	Velocity    vec            `json:"velocity"`
	Yaw         float32        `json:"yaw"`
	Pitch       float32        `json:"pitch"`
	Width       float32        `json:"width"`
	Height      float32        `json:"height"`
	CustomName  string         `json:"custom_name,omitempty"`
	Health      *float32       `json:"health,omitempty"`
	Variant     int32          `json:"variant"`
	MarkVariant int32          `json:"mark_variant"`
	Skin        int32          `json:"skin_id"`
	Properties  map[string]any `json:"properties,omitempty"`
	Model       *modelInfo     `json:"model,omitempty"`
	unique      int64
	flags       int64
	hurtUntil   uint64
	animator    *animator
	posed       *posedModel
	// Scale from the server's minecraft:scale component; zero means unset.
	Scale     float32 `json:"scale,omitempty"`
	shown     vec
	shownYaw  float32
	targetYaw float32
	target    vec
	lerp      int
	placed    bool
}

// Metadata updates are partial. Missing keys retain their previous values.
func (a *actor) metadata(m protocol.EntityMetadata) {
	if v, ok := m[protocol.EntityDataKeyName].(string); ok {
		a.CustomName = v
	}
	if v, ok := m[protocol.EntityDataKeyWidth].(float32); ok {
		a.Width = v
	}
	if v, ok := m[protocol.EntityDataKeyHeight].(float32); ok {
		a.Height = v
	}
	if v, ok := m[protocol.EntityDataKeyScale].(float32); ok && v > 0 && v <= 64 {
		a.Scale = v
	}
	if v, ok := m[protocol.EntityDataKeyVariant].(int32); ok {
		a.Variant = v
	}
	if v, ok := m[protocol.EntityDataKeyMarkVariant].(int32); ok {
		a.MarkVariant = v
	}
	if v, ok := m[protocol.EntityDataKeySkinID].(int32); ok {
		a.Skin = v
	}
	if v, ok := m[protocol.EntityDataKeyFlags].(int64); ok {
		a.flags = v
	}
}

func newSession(c *minecraft.Conn, order map[string]int) *session {
	d := c.GameData()
	log.Printf("spawn %v dimension=%d hashed=%t packs=%d", d.PlayerPosition, d.Dimension, d.UseBlockNetworkIDHashes, len(c.ResourcePacks()))
	s := &session{
		c: c, data: d, pos: d.PlayerPosition, yaw: d.Yaw, pitch: d.Pitch, health: 20, food: 20,
		actors: map[uint64]*actor{}, items: map[int32]string{}, propertyDefs: map[string][]propertyDef{},
		inventory: map[uint32][]protocol.ItemInstance{
			protocol.WindowIDInventory: make([]protocol.ItemInstance, 36),
			protocol.WindowIDOffHand:   make([]protocol.ItemInstance, 1),
			protocol.WindowIDArmour:    make([]protocol.ItemInstance, 4),
		},
	}
	for _, it := range d.Items {
		s.items[int32(it.RuntimeID)] = it.Name
	}
	s.terrain = newTerrain(d.UseBlockNetworkIDHashes)
	s.skin = loginSkin(c.ClientData())
	hand := handModel(s.skin)
	s.hand = &hand
	s.assets = loadAssets(networkLayers(c.ResourcePacks(), order))
	s.effects = loadEffects(s.assets.files)
	log.Printf("loaded %d client entities, %d geometries, %d animations, %d controllers", len(s.assets.entities), len(s.assets.geometries), len(s.assets.animations), len(s.assets.controllers))
	for _, p := range s.assets.problems {
		log.Print(p)
	}
	return s
}
func (s *session) call(r request) (any, error) {
	switch r.Cmd {
	case "loadedColumns":
		cols := make([]object, 0, len(s.columns))
		for pos := range s.columns {
			cols = append(cols, object{"x": pos[0], "z": pos[1]})
		}
		return cols, nil
	case "column":
		return s.exportColumn(r.X, r.Z)
	case "lineOfSight":
		visible := make([]bool, 0, len(r.Pairs)+len(r.Targets))
		for _, pair := range r.Pairs {
			visible = append(visible, s.visible(vec(pair[:3]), vec(pair[3:])))
		}
		for _, target := range r.Targets {
			visible = append(visible, s.visible(r.From, vec{target.X, target.Y, target.Z}))
		}
		return visible, nil
	case "blockAt":
		return s.blockAt(r.From), nil
	case "raycast":
		return s.raycast(r.From, r.To), nil
	case "state":
		return s.state(), nil
	case "entityInteract":
		return s.interact(r.Target)
	case "chat":
		if strings.HasPrefix(r.Text, "/") {
			return nil, s.c.WritePacket(&packet.CommandRequest{CommandLine: r.Text, CommandOrigin: protocol.CommandOrigin{Origin: protocol.CommandOriginPlayer, UUID: uuid.New()}, Version: "latest"})
		}
		return nil, s.c.WritePacket(&packet.Text{TextType: packet.TextTypeChat, Message: r.Text, SourceName: s.c.IdentityData().DisplayName})
	case "input":
		for _, key := range r.Press {
			if key != "key.jump" && key != "MouseRight" && key != "MouseLeft" {
				return nil, fmt.Errorf("unsupported Bedrock key %q", key)
			}
		}
		if r.Look != nil {
			s.yaw, s.pitch = r.Look.Yaw, max(-90, min(90, r.Look.Pitch))
		}
		if r.Move != nil {
			s.forward, s.strafe = r.Move.Forward, r.Move.Strafe
		}
		if r.Jump != nil {
			s.jump = *r.Jump
		}
		if r.Sneak != nil {
			s.sneak = *r.Sneak
		}
		if r.Sprint != nil {
			s.sprint = *r.Sprint
		}
		for _, key := range r.Press {
			switch key {
			case "key.jump":
				s.tap = true
			case "MouseRight":
				if err := s.click(); err != nil {
					return nil, err
				}
			case "MouseLeft":
				swing := &packet.Animate{ActionType: packet.AnimateActionSwingArm, EntityRuntimeID: s.data.EntityRuntimeID, SwingSource: packet.AnimateSwingSourceNone}
				if err := s.c.WritePacket(swing); err != nil {
					return nil, err
				}
			}
		}
		if r.Hotbar != 0 {
			if r.Hotbar < 1 || r.Hotbar > 9 {
				return nil, fmt.Errorf("hotbar must be 1..9")
			}
			s.held = r.Hotbar - 1
			return nil, s.c.WritePacket(&packet.MobEquipment{EntityRuntimeID: s.data.EntityRuntimeID, NewItem: s.inventory[0][s.held], InventorySlot: byte(s.held), HotBarSlot: byte(s.held)})
		}
		return nil, nil
	case "screenshot":
		if dir := os.Getenv("AZALEAJS_BEDROCK_TRACE"); r.Trace && dir != "" {
			if err := s.saveView(dir); err != nil {
				return nil, err
			}
		}
		return s.screenshot(r.Path)
	case "record_start":
		if s.movie != nil {
			return nil, fmt.Errorf("already recording")
		}
		m, err := startRecording(r.Path, r.FPS)
		if err != nil {
			return nil, err
		}
		s.movie = m
		s.audio.record, s.audio.capture = true, nil
		m.frame(s)
		return object{"path": r.Path, "fps": r.FPS}, nil
	case "trace_start":
		if s.tracer != nil {
			return nil, fmt.Errorf("already tracing")
		}
		m, err := startMovie(r.Path, s)
		if err != nil {
			return nil, err
		}
		s.tracer = m
		return object{"path": r.Path}, nil
	case "trace_stop":
		if s.tracer == nil {
			return nil, fmt.Errorf("no active trace")
		}
		m := s.tracer
		s.tracer = nil
		return m.stop(s)
	case "record_stop":
		if s.movie == nil {
			return nil, fmt.Errorf("no active recording")
		}
		m := s.movie
		s.movie = nil
		samples := s.audio.capture
		s.audio.record, s.audio.capture = false, nil
		out, err := m.stop()
		if err == nil && s.audio.played > 0 {
			if err := muxAudio(m.path, samples); err != nil {
				return nil, fmt.Errorf("adding the sound track: %w", err)
			}
			out["audio_seconds"] = round3(float64(len(samples)) / mixRate)
		}
		return out, err
	}
	return nil, fmt.Errorf("unsupported command %q", r.Cmd)
}

func (s *session) message(source, msg, kind string) {
	s.sequence++
	s.messages = append(s.messages, object{"sequence": s.sequence, "message": msg, "source": source, "kind": kind})
	if len(s.messages) > 64 {
		s.messages = s.messages[1:]
	}
}
func (s *session) receive(pk packet.Packet) error {
	switch p := pk.(type) {
	case *packet.LevelChunk:
		return s.column(p)
	case *packet.SubChunk:
		return s.sections(p)
	case *packet.UpdateSubChunkBlocks:
		for _, b := range p.Blocks {
			s.update(b.BlockPos, b.BlockRuntimeID)
		}
	case *packet.UpdateBlock:
		if p.Layer == 0 {
			s.update(p.Position, p.NewBlockRuntimeID)
		}
	case *packet.MovePlayer:
		if p.EntityRuntimeID == s.data.EntityRuntimeID {
			s.pos, s.yaw, s.pitch, s.ground = p.Position, p.Yaw, p.Pitch, p.OnGround
			s.velocity = vec{}
			if p.Mode == packet.MoveModeTeleport {
				s.teleport = true
			}
		} else if a := s.actors[p.EntityRuntimeID]; a != nil {
			a.Position, a.Yaw, a.Pitch = p.Position.Sub(vec{0, eyeHeight, 0}), p.Yaw, p.Pitch
		}
	case *packet.CorrectPlayerMovePrediction:
		s.pos, s.velocity, s.ground = p.Position, p.Delta, p.OnGround
	case *packet.AddActor:
		a := &actor{ID: p.EntityRuntimeID, unique: p.EntityUniqueID, Kind: p.EntityType,
			Position: p.Position, Velocity: p.Velocity, Pitch: p.Pitch, Yaw: p.Yaw, Width: .6, Height: 1.8}
		a.metadata(p.EntityMetadata)
		a.properties(p.EntityProperties, s.propertyDefs[a.Kind])
		for _, attr := range p.Attributes {
			if attr.Name == "minecraft:health" {
				a.Health = &attr.Value
			}
		}
		s.actors[a.ID] = a
	case *packet.AddPlayer:
		a := &actor{ID: p.EntityRuntimeID, unique: p.AbilityData.EntityUniqueID, Kind: "minecraft:player", Name: p.Username,
			Position: p.Position.Sub(vec{0, eyeHeight, 0}), Velocity: p.Velocity, Pitch: p.Pitch, Yaw: p.Yaw, Width: .6, Height: 1.8}
		a.metadata(p.EntityMetadata)
		s.actors[a.ID] = a
	case *packet.SetActorData:
		if a := s.actors[p.EntityRuntimeID]; a != nil {
			a.metadata(p.EntityMetadata)
			a.properties(p.EntityProperties, s.propertyDefs[a.Kind])
		}
	case *packet.SyncActorProperty:
		if kind, defs := parsePropertyDefs(p.PropertyData); kind != "" {
			s.propertyDefs[kind] = defs
		}
	case *packet.CameraInstruction:
		s.cameraInstruction(p)
	case *packet.SetTime:
		s.dayTime = p.Time
	case *packet.SetActorMotion:
		if a := s.actors[p.EntityRuntimeID]; a != nil {
			a.Velocity = p.Velocity
		}
	case *packet.RemoveActor:
		for id, a := range s.actors {
			if a.unique == p.EntityUniqueID {
				delete(s.actors, id)
			}
		}
	case *packet.MoveActorAbsolute:
		if a := s.actors[p.EntityRuntimeID]; a != nil {
			a.Position, a.Pitch, a.Yaw = p.Position, p.Rotation[0], p.Rotation[1]
		}
	case *packet.MoveActorDelta:
		if a := s.actors[p.EntityRuntimeID]; a != nil {
			if v, ok := p.RotationX.Value(); ok {
				a.Pitch = v
			}
			if v, ok := p.RotationY.Value(); ok {
				a.Yaw = v
			}
			for i, v := range []protocol.Optional[float32]{p.PositionX, p.PositionY, p.PositionZ} {
				if n, ok := v.Value(); ok {
					a.Position[i] = n
				}
			}
		}
	case *packet.UpdateAttributes:
		if p.EntityRuntimeID == s.data.EntityRuntimeID {
			for _, a := range p.Attributes {
				switch a.Name {
				case "minecraft:health":
					s.health = a.Value
				case "minecraft:player.hunger":
					s.food = a.Value
				}
			}
		} else if a := s.actors[p.EntityRuntimeID]; a != nil {
			for _, attr := range p.Attributes {
				if attr.Name == "minecraft:health" {
					a.Health = &attr.Value
				}
			}
		}
	case *packet.InventoryContent:
		if slots := s.inventory[p.WindowID]; slots != nil {
			clear(slots)
			copy(slots, p.Content)
		}
	case *packet.InventorySlot:
		if slots := s.inventory[p.WindowID]; int(p.Slot) < len(slots) {
			slots[p.Slot] = p.NewItem
		}
	case *packet.SetPlayerGameType:
		s.data.PlayerGameMode = p.GameType
	case *packet.ModalFormRequest:
		s.form = object{"id": p.FormID, "data": string(p.FormData)}
	case *packet.Text:
		kind := "Chat"
		if p.TextType == packet.TextTypeWhisper {
			kind = "Whisper"
		}
		s.message(p.SourceName, p.Message, kind)
	case *packet.CommandOutput:
		for _, m := range p.OutputMessages {
			s.message("", m.Message+" "+strings.Join(m.Parameters, " "), "System")
		}
	case *packet.ActorEvent:
		if a := s.actors[p.EntityRuntimeID]; a != nil && p.EventType == packet.ActorEventHurt {
			a.hurtUntil = s.tick + hurtTicks
		}
	case *packet.SpawnParticleEffect:
		if int32(p.Dimension) == s.data.Dimension {
			s.emit(p.ParticleName, p.Position, s.tick)
			if s.tracer != nil {
				s.tracer.emits = append(s.tracer.emits, emitInput{p.ParticleName, p.Position, s.tick})
			}
		}
	}
	return nil
}
func (s *session) state() object {
	slots := func(id uint32) []object {
		result := make([]object, len(s.inventory[id]))
		for i, it := range s.inventory[id] {
			if it.Stack.Count > 0 {
				result[i] = object{"identifier": s.items[it.Stack.NetworkID], "count": it.Stack.Count}
			}
		}
		return result
	}
	actors := make([]*actor, 0, len(s.actors))
	for _, a := range s.actors {
		actors = append(actors, a)
	}
	screens := []string{"Loading"}
	if s.loaded() {
		screens = []string{"Gameplay"}
	}
	return object{"in_world": true, "screens": screens, "form": s.form, "hud": object{"health": s.health, "food": s.food, "held_slot": s.held},
		"feet": s.pos.Sub(vec{0, eyeHeight, 0}), "eye": s.pos, "player_id": s.data.EntityRuntimeID, "dimension": s.data.Dimension,
		"rotation": object{"yaw": s.yaw, "pitch": s.pitch}, "player_motion": object{"velocity": s.velocity, "on_ground": s.ground},
		"food": s.food, "health": object{"current": s.health}, "game_mode": map[int32]string{0: "survival", 1: "creative", 2: "adventure", 6: "spectator"}[s.data.PlayerGameMode], "held_slot": s.held,
		"inventory": object{"inventory": slots(0), "armor": slots(120), "offhand": slots(119)[0]}, "actors": actors, "messages": s.messages,
		"chunks":    object{"loaded_columns": len(s.columns), "render_distance_blocks": s.data.ChunkRadius * 16},
		"particles": s.particles(s.tick), "audio": s.audio.state(), "game_seconds": float64(s.tick) / 20, "frame_count": s.tick}
}
