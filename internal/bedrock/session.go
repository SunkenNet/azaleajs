// One headless player. The event loop owns the world and all script-visible state.
package bedrock

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"log"
	"log/slog"
	"net"
	"os"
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

func serve(addr, name, path string, vanilla *vanillaPack) error {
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
	return play(addr, name, vanilla, requests, func(r request, result any, err error) error {
		reply := object{"id": r.ID, "ok": err == nil, "result": result}
		if err != nil {
			reply["error"] = err.Error()
		}
		data, err := encode(reply)
		if err != nil {
			return err
		}
		_, err = rpc.Write(append(data, '\n'))
		return err
	})
}

type joined struct {
	c     *minecraft.Conn
	order map[string]int
	tap   *tap
	// vanilla is the game's own pack, when the user has a copy.
	vanilla *vanillaPack
}

// A link is one connection, from the first packet to the last. Following a
// transfer makes a new one.
type link struct {
	ready    chan joined
	failed   chan error
	incoming chan packet.Packet
	done     chan struct{}
}

func dial(addr, name string) *link {
	l := &link{ready: make(chan joined), failed: make(chan error, 1), incoming: make(chan packet.Packet, 128), done: make(chan struct{})}
	go func() {
		world.DefaultBlockRegistry.Finalize()
		order := map[string]int{}
		t := newTap()
		d := minecraft.Dialer{IdentityData: login.IdentityData{DisplayName: name}, ClientData: plainLogin(), DisablePortFollowing: true,
			ErrorLog: slog.New(t), PacketFunc: t.packet,
			DownloadResourcePack: func(id uuid.UUID, _ string, current, _ int) bool {
				order[id.String()] = current
				return true
			}}
		c, e := d.DialTimeout("nethernet", "http://"+addr, 25*time.Second)
		if e != nil {
			l.failed <- t.explain(e)
			return
		}
		if e = c.DoSpawnTimeout(45 * time.Second); e != nil {
			c.Close()
			l.failed <- t.explain(e)
			return
		}
		select {
		case l.ready <- joined{c: c, order: order, tap: t}:
		case <-l.done:
			c.Close()
			return
		}
		for {
			p, e := c.ReadPacket()
			if e != nil {
				l.failed <- e
				return
			}
			select {
			case l.incoming <- p:
			case <-l.done:
				return
			}
		}
	}()
	return l
}

// explain adds the server's reason to an error while joining.
func (t *tap) explain(err error) error {
	if d := t.reason(); d != nil {
		return fmt.Errorf("disconnected by the server while joining: %s (%d): %s", reasonName(d.Reason), d.Reason, clip(d.Message, 1024))
	}
	return err
}

const lastStateWait = 3 * time.Second

// play runs the session's event loop until requests closes, a quit is answered or the connection fails.
func play(addr, name string, vanilla *vanillaPack, requests <-chan request, answer func(r request, result any, err error) error) error {
	l := dial(addr, name)
	defer func() { close(l.done) }()
	var s *session
	var conn *minecraft.Conn
	tick := time.NewTicker(time.Second / 20)
	defer tick.Stop()
	var capture <-chan time.Time
	defer func() {
		if s != nil && s.movie != nil {
			s.movie.stop()
		}
		if conn != nil {
			conn.Close()
		}
	}()
	// Once the session is over, one more state tells the script why.
	over := func(err error) error {
		if s == nil {
			return err
		}
		err = s.end(err)
		log.Print(err)
		wait := time.NewTimer(lastStateWait)
		defer wait.Stop()
		for {
			select {
			case r, ok := <-requests:
				if !ok {
					return err
				}
				if r.Cmd != "state" {
					if e := answer(r, nil, err); e != nil || r.Cmd == "quit" {
						return err
					}
					continue
				}
				_ = answer(r, s.state(), nil)
				return err
			case <-wait.C:
				return err
			}
		}
	}
	transfers := 0
	follow := func(err error) error {
		if !errors.Is(err, errTransfer) {
			return over(err)
		}
		if transfers++; transfers > 16 {
			return over(fmt.Errorf("more than 16 transfers"))
		}
		to := s.life.transfer.address()
		log.Printf("following a transfer to %s", to)
		close(l.done)
		conn.Close()
		l = dial(to, name)
		s.leaving = true
		return nil
	}
	for {
		select {
		case err := <-l.failed:
			return over(err)
		case j := <-l.ready:
			conn = j.c
			before := s
			j.vanilla = vanilla
			s = newSession(j)
			if before != nil {
				s.takeOver(before)
			}
			if err := conn.WritePacket(&packet.ServerBoundLoadingScreen{Type: packet.LoadingScreenTypeEnd}); err != nil {
				return over(err)
			}
		case p := <-l.incoming:
			if err := s.guard(packetName(p), func() error { return s.receive(p) }); err != nil {
				if err = follow(err); err != nil {
					return err
				}
			}
		case <-tick.C:
			if s != nil && !s.leaving {
				if err := s.guard("a tick", s.step); err != nil {
					return over(err)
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
			if err = answer(r, result, err); err != nil || r.Cmd == "quit" {
				return err
			}
		}
	}
}

type session struct {
	views int
	c     *minecraft.Conn
	tap   *tap
	data  minecraft.GameData
	terrain
	effects
	registry   registry
	life       life
	rig        cameraRig
	sky        skyState
	screen     screenState
	ui         interfaceState
	icons      map[iconKey]*image.NRGBA
	sounds     soundState
	shapes     map[uint64]*shape
	markers    []marker
	openBlocks map[protocol.BlockPos]int32
	leaving    bool

	pos, velocity                                 vec
	yaw, pitch, forward, strafe                   float32
	ground, jump, tapped, sprint, sneak, teleport bool
	wasSprinting, wasSneaking                     bool
	tick, sequence                                uint64
	health, food                                  float32
	held                                          int
	teleports, corrections                        int
	serverPos                                     *vec
	structure                                     string
	publisher                                     object

	inventory    map[uint32][]protocol.ItemInstance
	dynamic      map[uint32][]protocol.ItemInstance
	window       *window
	requests     map[int32]*stackRequest
	requestID    int32
	stackAnswers []object
	cooldowns    map[string]cooldown
	lodestones   map[int32]object
	abilities    object
	adventure    object
	hideNames    bool
	using        bool
	useSince     uint64
	digs         *digging
	lastDig      object

	items        map[int32]string
	actors       map[uint64]*actor
	own          *actor
	pointed      *actor
	pointedAt    uint64
	links        map[int64]protocol.EntityLink
	players      map[uuid.UUID]*listedPlayer
	skinBytes    int
	propertyDefs map[string][]propertyDef

	messages    []object
	worldEvents []object
	notes       object
	packets     map[string]int
	problems    map[string]bool
	problemList []string
	asserts     []assertion

	movie      *recording
	audio      mixer
	assets     *assets
	freeCamera *cameraPose
	hand       *posedModel
	skin       *image.NRGBA
	hideBody   bool
	dayTime    int32
	tracer     *movieTrace
	// cells are the blocks with quads in each section, as of a version of the world.
	cells      map[[3]int32][]modelCell
	cellsAt    uint64
	cellStates int
	tintedFor  string
	// sent takes what a session without a connection would send.
	sent func(packet.Packet)
}

func newSession(j joined) *session {
	c := j.c
	d := c.GameData()
	log.Printf("spawn %v dimension=%d hashed=%t packs=%d", d.PlayerPosition, d.Dimension, d.UseBlockNetworkIDHashes, len(c.ResourcePacks()))
	s := startSession(d, loadAssetsOver(j.vanilla, networkLayers(c.ResourcePacks(), j.order, j.tap.chosenSubPacks())), loginSkin(c.ClientData()))
	s.c, s.tap = c, j.tap
	return s
}

// startSession is a session from what the server sent while the player joined.
func startSession(d minecraft.GameData, a *assets, skin *image.NRGBA) *session {
	s := &session{skin: skin, terrain: newTerrain(d.UseBlockNetworkIDHashes), actors: map[uint64]*actor{}, items: map[int32]string{},
		propertyDefs: map[string][]propertyDef{}}
	hand := handModel(skin)
	s.hand = &hand
	s.usePacks(a)
	s.start(d)
	return s
}

// takeOver goes on with a recording that began before a transfer. A trace ends
// there, as it is of one world.
func (s *session) takeOver(before *session) {
	s.movie, before.movie = before.movie, nil
	s.audio.record, s.audio.capture, s.audio.played = before.audio.record, before.audio.capture, before.audio.played
	if before.tracer != nil {
		if _, err := before.tracer.stop(before); err != nil {
			log.Printf("movie trace: %v", err)
		}
	}
	s.life.deaths = before.life.deaths
	s.life.transfer = before.life.transfer
}

// usePacks loads what the server's packs say.
func (s *session) usePacks(a *assets) {
	s.assets = a
	s.effects = a.loadEffects()
	log.Printf("loaded %d client entities, %d geometries, %d animations, %d controllers, %d attachables, %d fogs", len(a.entities), len(a.geometries), len(a.animations), len(a.controllers), len(a.attachables), len(a.fogs))
	for _, p := range a.problems {
		log.Print(p)
	}
}

// start takes over what the server says of the game when the player joins.
func (s *session) start(d minecraft.GameData) {
	s.data = d
	s.pos, s.yaw, s.pitch, s.health, s.food = finiteVec(d.PlayerPosition), d.Yaw, d.Pitch, 20, 20
	s.hashed = d.UseBlockNetworkIDHashes
	s.inventory = map[uint32][]protocol.ItemInstance{
		protocol.WindowIDInventory: make([]protocol.ItemInstance, 36),
		protocol.WindowIDOffHand:   make([]protocol.ItemInstance, 1),
		protocol.WindowIDArmour:    make([]protocol.ItemInstance, 5),
	}
	s.registered = newBlockPalette(d.CustomBlocks, s.problem)
	s.setItems(d.Items)
	s.registry.setDimensions(d.Dimensions)
	s.registry.setVoxels(d.VoxelShapes)
	s.registry.setRules(d.GameRules)
	if d.Time != 0 {
		s.setTime(int32(d.Time % (1 << 31)))
	}
	if kind, defs := parsePropertyDefs(d.PropertyData); kind != "" || len(defs) > 0 {
		s.propertyDefs["minecraft:player"] = defs
	}
}

func (s *session) state() object {
	slots := func(id uint32) []object { return s.itemList(id) }
	actors := make([]actorSummary, 0, len(s.actors))
	for _, id := range sortedActorIDs(s.actors) {
		actors = append(actors, s.summary(s.actors[id]))
	}
	offhand := object(nil)
	if list := slots(protocol.WindowIDOffHand); len(list) > 0 {
		offhand = list[0]
	}
	armor := slots(protocol.WindowIDArmour)
	out := object{"in_world": s.life.ended == nil, "screens": s.screensOpen(), "form": s.screen.form, "hud": s.hudState(),
		"feet": s.pos.Sub(vec{0, eyeHeight, 0}), "eye": s.pos, "player_id": s.data.EntityRuntimeID, "dimension": s.data.Dimension,
		"rotation": object{"yaw": s.yaw, "pitch": s.pitch}, "player_motion": object{"velocity": s.velocity, "on_ground": s.ground},
		"food": s.food, "health": object{"current": s.health}, "game_mode": gameModeName(s.data.PlayerGameMode), "held_slot": s.held,
		"inventory": object{"inventory": slots(protocol.WindowIDInventory), "armor": armor[:min(len(armor), 4)], "offhand": offhand, "window": s.windowState(),
			"cursor": s.itemView(s.itemAt(slotPlace{window: protocol.WindowIDUI, index: cursorSlot}).Stack)},
		"actors": actors, "messages": s.messages, "time": object{"time": s.sky.time, "rain": s.sky.rain, "thunder": s.sky.thunder},
		"chunks":    object{"loaded_columns": len(s.columns), "render_distance_blocks": s.data.ChunkRadius * 16},
		"particles": s.particleState(), "audio": s.audio.state(), "game_seconds": float64(s.tick) / 20, "frame_count": s.tick,
		"packets": s.packetState(), "session": s.lifeState(), "asserts": s.assertList()}
	if s.life.ended != nil {
		out["disconnect"] = s.life.ended
	}
	if s.leaving {
		out["screens"] = []string{"Loading", "Transfer"}
	}
	return out
}
