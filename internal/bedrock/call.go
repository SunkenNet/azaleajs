package bedrock

import (
	"cmp"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// A request from the script that plays this player. Each command reads the
// fields it needs.
type request struct {
	Trace                  bool
	ID, Target             uint64
	From, To               vec
	X, Y, Z                int32
	Pairs                  [][6]float32
	Targets                []struct{ X, Y, Z float32 }
	Token, Cmd, Text, Path string
	Look                   *struct{ Yaw, Pitch float32 }
	Move                   *struct{ Forward, Strafe float32 }
	Jump, Sprint, Sneak    *bool
	Audio                  *bool
	Overlay                *bool
	Press                  []string
	Hotbar, FPS            int

	// Topics of the state, a registry's kind and the name of an entry.
	Topics     []string
	Kind, Name string
	Names      []string
	Radius     float32
	Limit      int
	// An answer to a dialog.
	Button json.RawMessage
	Values map[string]any
	Busy   bool
	// The mouse on a screen: a place, how far to scroll, and what to type.
	At    [2]float64
	By    float64
	Typed *string
	// Slots and items.
	Source, Dest slotName
	Slot, Count  int
	Shift, All   bool
	// Blocks.
	Face    string
	Seconds *float64
	Data    bool
	// Texts of a sign or book.
	Front, Back *string
	Pages       []string
	Title       string
	Map         string
	reply       chan<- Reply
}

func (r request) block() protocol.BlockPos { return protocol.BlockPos{r.X, r.Y, r.Z} }

// topicStates are the parts of the state that are only made when asked for.
var topicStates = map[string]func(*session) any{
	"packets":        func(s *session) any { return s.packetState() },
	"session":        func(s *session) any { return s.lifeState() },
	"registry":       func(s *session) any { return s.registryState() },
	"world":          func(s *session) any { return s.worldState() },
	"particles":      func(s *session) any { return s.particleState() },
	"camera":         func(s *session) any { return s.cameraState() },
	"sky":            func(s *session) any { return s.skyState() },
	"shapes":         func(s *session) any { return s.shapesState() },
	"sounds":         func(s *session) any { return s.soundsState() },
	"audio":          func(s *session) any { return s.audio.state() },
	"hud":            func(s *session) any { return s.hudState() },
	"form":           func(s *session) any { return s.screen.form },
	"settings_form":  func(s *session) any { return s.screen.settings },
	"npc":            func(s *session) any { return s.screen.dialogue },
	"data_screens":   func(s *session) any { return s.screensState() },
	"data_store":     func(s *session) any { return s.screen.storeState() },
	"dialog":         func(s *session) any { return s.dialogView() },
	"dialog_answers": func(s *session) any { return append([]object{}, s.screen.answers...) },
	"sign":           func(s *session) any { return s.screen.signState() },
	"maps":           func(s *session) any { return s.mapsState() },
	"players":        func(s *session) any { return s.playersState() },
	"inventory":      func(s *session) any { return s.inventoryState() },
	"player":         func(s *session) any { return s.playerState() },
	"actors": func(s *session) any {
		out := []*actor{}
		for _, id := range sortedActorIDs(s.actors) {
			out = append(out, s.viewActor(s.actors[id]))
		}
		return out
	},
	"level_events": func(s *session) any { return append([]object{}, s.worldEvents...) },
	"asserts":      func(s *session) any { return s.assertList() },
	"latest":       func(s *session) any { return s.notes },
	"problems":     func(s *session) any { return s.allProblems() },
	"screens":      func(s *session) any { return s.screensOpen() },
	"messages":     func(s *session) any { return s.messages },
	"chunks": func(s *session) any {
		return object{"loaded_columns": len(s.columns), "render_distance_blocks": s.data.ChunkRadius * 16}
	},
	"frame": func(s *session) any { return s.tick },
}

// allProblems are those of the packs and of what the server sent.
func (s *session) allProblems() []string {
	out := []string{}
	if s.assets != nil {
		out = append(out, s.assets.problems...)
	}
	return append(out, s.problemList...)
}

func (s *session) bedrockState(topics []string) (object, error) {
	out := object{}
	if len(topics) == 0 {
		for name, read := range topicStates {
			out[name] = read(s)
		}
		return out, nil
	}
	for _, name := range topics {
		read := topicStates[name]
		if read == nil {
			return nil, unknownName("topic", name, sortedKeys(topicStates)...)
		}
		out[name] = read(s)
	}
	return out, nil
}

var commands map[string]func(*session, request) (any, error)

func init() {
	commands = map[string]func(*session, request) (any, error){
		"state":        func(s *session, _ request) (any, error) { return s.state(), nil },
		"bedrockState": func(s *session, r request) (any, error) { return s.bedrockState(r.Topics) },
		"registry":     func(s *session, r request) (any, error) { return s.registryList(r.Kind, r.Name) },
		"loadedColumns": func(s *session, _ request) (any, error) {
			cols := make([]object, 0, len(s.columns))
			for pos := range s.columns {
				cols = append(cols, object{"x": pos[0], "z": pos[1]})
			}
			return cols, nil
		},
		"column":      func(s *session, r request) (any, error) { return s.exportColumn(r.X, r.Z) },
		"lineOfSight": (*session).linesOfSight,
		"blockAt":     func(s *session, r request) (any, error) { return s.blockAt(r.From), nil },
		"raycast":     func(s *session, r request) (any, error) { return s.raycast(r.From, r.To), nil },
		"blockEntity": func(s *session, r request) (any, error) {
			if data := s.blockEntity(r.block()); data != nil {
				return s.blockEntityView(r.block(), data), nil
			}
			return nil, nil
		},
		"blockEntities": func(s *session, r request) (any, error) {
			reach := r.Radius
			if reach <= 0 {
				reach = viewDistance
			}
			out := []object{}
			for _, row := range s.nearBlockEntities(r.Kind, reach, max(1, min(1024, r.Limit|64*boolInt(r.Limit == 0)))) {
				out = append(out, s.blockEntityView(row.pos, row.data))
			}
			return out, nil
		},
		// The own player without a target.
		"entity": func(s *session, r request) (any, error) {
			if r.Target == 0 || r.Target == s.data.EntityRuntimeID {
				return s.viewSelf(), nil
			}
			if a := s.actors[r.Target]; a != nil {
				return s.viewActor(a), nil
			}
			return nil, nil
		},
		"block":          func(s *session, r request) (any, error) { return s.describeBlock(r.block()), nil },
		"findBlocks":     (*session).findBlocks,
		"biomesAt":       (*session).biomesAt,
		"chat":           (*session).say,
		"input":          (*session).input,
		"entityInteract": func(s *session, r request) (any, error) { return s.interact(r.Target) },
		"swing":          func(s *session, _ request) (any, error) { return nil, s.swingArm(packet.AnimateSwingSourceNone) },
		"attack":         func(s *session, r request) (any, error) { return s.attack(r.Target) },
		"pickEntity":     func(s *session, r request) (any, error) { return s.pickActor(r.Target, r.Data) },
		"pickBlock":      func(s *session, r request) (any, error) { return nil, s.pickBlock(r.block(), r.Data) },
		"useBlock":       func(s *session, r request) (any, error) { return s.useBlock(r.block(), r.Face) },
		"dig":            func(s *session, r request) (any, error) { return s.dig(r.block(), r.Seconds) },
		"stopDigging":    func(s *session, _ request) (any, error) { s.stopDigging(); return nil, nil },
		"digging": func(s *session, _ request) (any, error) {
			if d := s.digs; d != nil {
				return object{"position": d.at, "result": "breaking", "ticks": d.ticks}, nil
			}
			return s.lastDig, nil
		},
		"useItem":     func(s *session, _ request) (any, error) { return nil, s.useItem() },
		"releaseItem": func(s *session, _ request) (any, error) { return nil, s.releaseItem() },
		"selectSlot":  func(s *session, r request) (any, error) { return nil, s.selectSlot(r.Slot) },
		"moveItem":    func(s *session, r request) (any, error) { return s.moveItem(r.Source, r.Dest, r.Count) },
		"equip":       func(s *session, r request) (any, error) { return s.equipItem(r.Name) },
		"dropItem":    func(s *session, r request) (any, error) { return s.dropItem(r.Source, r.Count) },
		"clickSlot":   func(s *session, r request) (any, error) { return s.clickSlot(r.Source, r.Kind == "right", r.Shift) },
		"openInventory": func(s *session, _ request) (any, error) {
			return nil, s.send(&packet.Interact{ActionType: packet.InteractActionOpenInventory, TargetEntityRuntimeID: s.data.EntityRuntimeID})
		},
		"closeWindow":  func(s *session, _ request) (any, error) { return s.closeWindow() },
		"answer":       (*session).answer,
		"closeDialog":  func(s *session, r request) (any, error) { return s.closeDialog(r.Busy) },
		"screenLayout": func(s *session, r request) (any, error) { return s.screenLayout(r.Name) },
		"pointAt":      func(s *session, r request) (any, error) { return s.pointAt(r.At[0], r.At[1]) },
		"scrollAt":     func(s *session, r request) (any, error) { return s.scrollAt(r.At[0], r.At[1], r.By) },
		"clickAt": func(s *session, r request) (any, error) {
			return s.clickAt(r.At[0], r.At[1], r.Kind == "right", r.Shift, r.Typed)
		},
		"openSettings": func(s *session, _ request) (any, error) {
			return nil, s.send(&packet.ServerSettingsRequest{})
		},
		"setData": func(s *session, r request) (any, error) {
			for _, name := range sortedKeys(r.Values) {
				if err := s.setStored(name, r.Values[name]); err != nil {
					return nil, err
				}
			}
			return nil, nil
		},
		"respawn":  func(s *session, _ request) (any, error) { return nil, s.respawn() },
		"dismount": func(s *session, _ request) (any, error) { return nil, s.dismount() },
		"signUpdate": func(s *session, r request) (any, error) {
			return nil, s.writeSign(r.Front, r.Back)
		},
		"editBook": func(s *session, r request) (any, error) { return nil, s.editBook(r.Slot, r.Pages, r.Title) },
		"map":      (*session).readMap,
		"screenshot": func(s *session, r request) (any, error) {
			if dir := os.Getenv("AZALEAJS_BEDROCK_TRACE"); r.Trace && dir != "" {
				if err := s.saveView(dir); err != nil {
					return nil, err
				}
			}
			return s.screenshot(r.Path, r.Overlay == nil || *r.Overlay)
		},
		"record_start": (*session).recordStart,
		"record_stop":  (*session).recordStop,
		"trace_start": func(s *session, r request) (any, error) {
			if s.tracer != nil {
				return nil, fmt.Errorf("already tracing")
			}
			m, err := startMovie(r.Path, s)
			if err != nil {
				return nil, err
			}
			s.tracer = m
			return object{"path": r.Path}, nil
		},
		"trace_stop": func(s *session, _ request) (any, error) {
			if s.tracer == nil {
				return nil, fmt.Errorf("no active trace")
			}
			m := s.tracer
			s.tracer = nil
			return m.stop(s)
		},
	}
}

func (s *session) call(r request) (any, error) {
	command := commands[r.Cmd]
	if command == nil {
		return nil, fmt.Errorf("unsupported command %q", r.Cmd)
	}
	var out any
	before := len(s.problemList)
	err := s.guard("command "+r.Cmd, func() error {
		var err error
		out, err = command(s, r)
		return err
	})
	if err == nil && out == nil && len(s.problemList) > before && strings.HasPrefix(s.problemList[len(s.problemList)-1], "command ") {
		err = fmt.Errorf("%s", s.problemList[len(s.problemList)-1])
	}
	return out, err
}

func (s *session) linesOfSight(r request) (any, error) {
	visible := make([]bool, 0, len(r.Pairs)+len(r.Targets))
	for _, pair := range r.Pairs {
		visible = append(visible, s.visible(vec(pair[:3]), vec(pair[3:])))
	}
	for _, target := range r.Targets {
		visible = append(visible, s.visible(r.From, vec{target.X, target.Y, target.Z}))
	}
	return visible, nil
}

func (s *session) say(r request) (any, error) {
	if strings.HasPrefix(r.Text, "/") {
		return nil, s.send(&packet.CommandRequest{CommandLine: r.Text, CommandOrigin: protocol.CommandOrigin{Origin: protocol.CommandOriginPlayer, UUID: uuid.New()}, Version: "latest"})
	}
	return nil, s.send(&packet.Text{TextType: packet.TextTypeChat, Message: r.Text, SourceName: s.ownName()})
}

func (s *session) input(r request) (any, error) {
	for _, key := range r.Press {
		switch key {
		case "key.jump", "MouseRight", "MouseLeft", "MouseMiddle":
		default:
			return nil, fmt.Errorf("unsupported Bedrock key %q", key)
		}
	}
	if r.Look != nil && !s.locked(packet.ClientInputLockCamera) {
		s.yaw, s.pitch = float32(finite(float64(r.Look.Yaw))), max(-90, min(90, float32(finite(float64(r.Look.Pitch)))))
	}
	if r.Move != nil {
		s.forward, s.strafe = r.Move.Forward, r.Move.Strafe
	}
	for dst, v := range map[*bool]*bool{&s.jump: r.Jump, &s.sneak: r.Sneak, &s.sprint: r.Sprint} {
		if v != nil {
			*dst = *v
		}
	}
	for _, key := range r.Press {
		var err error
		switch key {
		case "key.jump":
			s.tapped = true
		case "MouseRight":
			err = s.click()
		case "MouseLeft":
			// A left click hits what is under the crosshair, and else the air.
			if a := s.pointedActor(); a != nil {
				_, err = s.attack(a.ID)
			} else {
				err = s.swingArm(packet.AnimateSwingSourceNone)
			}
		case "MouseMiddle":
			if a := s.pointedActor(); a != nil {
				_, err = s.pickActor(a.ID, false)
			} else if hit := s.pick(s.pos, s.pos.Add(direction(s.yaw, s.pitch).Mul(reachEntity))); hit != nil {
				err = s.pickBlock(hit.block, false)
			}
		}
		if err != nil {
			return nil, err
		}
	}
	if r.Hotbar != 0 {
		if r.Hotbar < 1 || r.Hotbar > 9 {
			return nil, fmt.Errorf("hotbar must be 1..9")
		}
		return nil, s.selectSlot(r.Hotbar - 1)
	}
	return nil, nil
}

func (s *session) answer(r request) (any, error) {
	var button any
	if len(r.Button) > 0 {
		if err := json.Unmarshal(r.Button, &button); err != nil {
			return nil, err
		}
	}
	return s.answerDialog(button, r.Values)
}

// clickSlot does what a click on a slot does in the game: it takes the stack or
// puts down what the cursor holds. With shift the stack goes to the other side.
func (s *session) clickSlot(at slotName, right, shift bool) (object, error) {
	p, err := s.place(at)
	if err != nil {
		return nil, err
	}
	here, cursor := s.itemAt(p), s.itemAt(slotPlace{window: protocol.WindowIDUI, index: cursorSlot})
	hand := slotName{Container: "cursor"}
	if shift {
		if here.Stack.Count == 0 {
			return object{"moved": 0}, nil
		}
		to, ok := s.otherSide(at, here)
		if !ok {
			return nil, fmt.Errorf("no free slot for the stack")
		}
		return s.moveItem(at, to, 0)
	}
	if cursor.Stack.Count == 0 {
		if here.Stack.Count == 0 {
			return object{"moved": 0}, nil
		}
		count := int(here.Stack.Count)
		if right {
			count = (count + 1) / 2
		}
		return s.moveItem(at, hand, count)
	}
	return s.moveItem(hand, at, boolInt(right))
}

// otherSide finds where a shift click puts a stack.
func (s *session) otherSide(at slotName, item protocol.ItemInstance) (slotName, bool) {
	var order []slotName
	span := func(container string, from, to int) {
		for i := from; i < to; i++ {
			order = append(order, slotName{container, i})
		}
	}
	switch {
	case at.Container == "window" || at.Container == "container":
		span("inventory", 0, 36)
	case s.window != nil && len(s.slots(s.window.id)) > 0:
		span("window", 0, len(s.slots(s.window.id)))
	case at.Container != "inventory" && at.Container != "hotbar" && at.Container != "":
		span("inventory", 0, 36)
	case at.Slot < 9:
		span("inventory", 9, 36)
	default:
		span("inventory", 0, 9)
	}
	empty := -1
	for i, n := range order {
		p, err := s.place(n)
		if err != nil {
			continue
		}
		there := s.itemAt(p)
		if there.Stack.Count > 0 && sameItem(there.Stack, item.Stack) && int(there.Stack.Count)+int(item.Stack.Count) <= 64 {
			return n, true
		}
		if there.Stack.Count == 0 && empty < 0 {
			empty = i
		}
	}
	if empty < 0 {
		return slotName{}, false
	}
	return order[empty], true
}

const (
	findReach = 64
	findLimit = 1024
)

// findBlocks lists the blocks of these names around a point, nearest first.
func (s *session) findBlocks(r request) (any, error) {
	wanted := make([]bool, len(s.names))
	for id, name := range s.names {
		for _, n := range r.Names {
			wanted[id] = wanted[id] || shortName(n) == name
		}
	}
	reach := float32(max(1, min(findReach, r.Radius)))
	type hit struct {
		at       protocol.BlockPos
		distance float32
	}
	var hits []hit
	for x := floor(r.From[0] - reach); x <= floor(r.From[0]+reach); x++ {
		for z := floor(r.From[2] - reach); z <= floor(r.From[2]+reach); z++ {
			if s.columns[protocol.ChunkPos{int32(x >> 4), int32(z >> 4)}] == nil {
				continue
			}
			for y := floor(r.From[1] - reach); y <= floor(r.From[1]+reach); y++ {
				id := s.block(x, y, z)
				if id == 0 || int(id) >= len(wanted) || !wanted[id] {
					continue
				}
				at := protocol.BlockPos{int32(x), int32(y), int32(z)}
				if d := blockCenter(at).Sub(r.From).Len(); d <= reach {
					hits = append(hits, hit{at, d})
				}
			}
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return cmp.Compare(a.distance, b.distance) })
	out := []object{}
	for _, h := range hits[:min(len(hits), max(1, min(findLimit, r.Limit)))] {
		out = append(out, object{"x": h.at[0], "y": h.at[1], "z": h.at[2]})
	}
	return out, nil
}

func (s *session) biomesAt(r request) (any, error) {
	out := make([]any, len(r.Targets))
	for i, p := range r.Targets {
		if id := s.biomeAt(floor(p.X), floor(p.Y), floor(p.Z)); id >= 0 {
			out[i] = shortName(biomeName(id, s.registry.biomes))
		}
	}
	return out, nil
}

// describeBlock is everything known of a block: its state, and for a custom one
// its components after the permutations.
func (s *session) describeBlock(at protocol.BlockPos) any {
	out := s.blockAt(vec{float32(at[0]), float32(at[1]), float32(at[2])})
	if out == nil {
		return nil
	}
	id := s.block(int(at[0]), int(at[1]), int(at[2]))
	state, m := s.stateOf(id), s.model(id)
	out["state"] = stateName(fullName(state.name), state.props)
	out["network_id"] = s.networkID(id)
	out["collision_boxes"], out["selection_boxes"] = m.collision, m.selection
	out["light_emission"], out["light_dampening"] = m.emission, m.filter
	out["drawn"] = object{"boxes": len(m.boxes), "quads": len(m.quads), "solid": m.solid}
	if liquid := s.liquidAt(int(at[0]), int(at[1]), int(at[2])); liquid != "" {
		out["liquid"] = liquid
	}
	sky, block := s.lightAround(s.pos).at(int(at[0]), int(at[1])+1, int(at[2]))
	out["light_above"] = object{"sky": sky, "block": block}
	if state.custom != nil {
		out["custom_block"] = state.custom.describe(state.index)
	}
	if data := s.blockEntity(at); data != nil {
		out["block_entity"] = s.blockEntityView(at, data)
	}
	return out
}

// readMap writes a map's picture to a file, or asks the server for it.
func (s *session) readMap(r request) (any, error) {
	id, err := strconv.ParseInt(r.Map, 10, 64)
	if r.Map == "" {
		held := s.heldStack().Stack
		ok := false
		if id, ok = mapOf(held); !ok {
			return nil, fmt.Errorf("give a map's id, or hold a map")
		}
	} else if err != nil {
		return nil, fmt.Errorf("a map's id is a whole number, not %q", r.Map)
	}
	m := s.screen.maps[id]
	if m == nil {
		delete(s.screen.mapAsked, id)
		return object{"id": formatID(id), "known": false, "asked": true}, s.askMap(id)
	}
	out := m.state(id)
	out["known"] = true
	if r.Path != "" {
		f, err := os.Create(r.Path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		if err := png.Encode(f, m.im); err != nil {
			return nil, err
		}
		out["path"] = r.Path
	}
	return out, nil
}
