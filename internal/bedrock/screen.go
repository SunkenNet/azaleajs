package bedrock

import (
	"cmp"
	"image"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Everything the server puts on the screen itself.
type screenState struct {
	title     titleState
	popup     timedText
	tip       timedText
	jukebox   timedText
	itemText  timedText
	itemMore  string
	toasts    []toast
	bosses    map[int64]*bossBar
	board     scoreboards
	hidden    map[int32]bool
	locks     uint32
	waypoints map[uuid.UUID]*waypoint
	locations map[int64]vec
	form      *form
	// opened counts every form, dialogue, screen and sign the server showed.
	opened int
	// under are the forms that the one in front covers.
	under    []*form
	settings *form
	dialogue *dialogue
	screens  []dataScreen
	store    map[string]storedValue
	// storeBytes is the size of all names and texts in it.
	storeBytes int
	sign       *openSign
	maps       map[int64]*mapPicture
	mapAsked   map[int64]bool
	totemAt    uint64
	totemOn    bool
	cracks     map[protocol.BlockPos]*crack
	answers    []object
	animation  object
}

type timedText struct {
	text  string
	since uint64
	shown bool
}

func (t *timedText) set(text string, tick uint64) { *t = timedText{clip(text, 8192), tick, true} }

func (t *timedText) alive(tick, ticks uint64) bool { return t.shown && tick-t.since < ticks }

type titleState struct {
	title, subtitle, actionBar string
	in, stay, out              int32
	since, barSince            uint64
	shown, barShown            bool
}

// How long the client shows texts that come without a time, in ticks.
const (
	popupTicks  = 60
	tipTicks    = 60
	actionTicks = 60
	toastTicks  = 100
	totemTicks  = 40
	maxToasts   = 16
	maxBosses   = 64
	maxForms    = 64
)

type toast struct {
	title, message string
	since          uint64
}

type bossBar struct {
	title   string
	health  float32
	color   uint8
	overlay uint8
	since   uint64
}

var (
	bossColors   = [...]string{"pink", "blue", "red", "green", "yellow", "purple", "rebecca_purple", "white"}
	bossPaints   = [...]uint32{0xec48b0, 0x3aa5e6, 0xe53b2f, 0x35c944, 0xe6d23a, 0x8b38d6, 0x663399, 0xf2f2f2}
	bossOverlays = [...]string{"progress", "notched_6", "notched_10", "notched_12", "notched_20"}
	bossNotches  = [...]int{0, 6, 10, 12, 20}
)

func named(list []string, i int) string {
	if i >= 0 && i < len(list) {
		return list[i]
	}
	return strconv.Itoa(i)
}

var hudElements = []string{"paper_doll", "armor", "tooltips", "touch_controls", "crosshair", "hotbar", "health", "progress_bar", "hunger", "air_bubbles",
	"horse_health", "status_effects", "item_text"}

var lockNames = []struct {
	bit  uint32
	name string
}{{packet.ClientInputLockCamera, "camera"}, {packet.ClientInputLockMovement, "movement"}, {packet.ClientInputLockLateralMovement, "lateral_movement"},
	{packet.ClientInputLockSneak, "sneak"}, {packet.ClientInputLockJump, "jump"}, {packet.ClientInputLockMount, "mount"},
	{packet.ClientInputLockDismount, "dismount"}, {packet.ClientInputLockMoveForward, "move_forward"}, {packet.ClientInputLockMoveBackward, "move_backward"},
	{packet.ClientInputLockMoveLeft, "move_left"}, {packet.ClientInputLockMoveRight, "move_right"}}

func (x *screenState) hides(element int32) bool { return x.hidden[element] }

func (x *screenState) setTitle(p *packet.SetTitle, tick uint64, read func(string) string) {
	t := &x.title
	if t.in == 0 && t.stay == 0 && t.out == 0 {
		t.in, t.stay, t.out = 10, 70, 20
	}
	times := func() {
		clampTicks := func(v int32) int32 { return max(0, min(72000, v)) }
		t.in, t.stay, t.out = clampTicks(p.FadeInDuration), clampTicks(p.RemainDuration), clampTicks(p.FadeOutDuration)
	}
	switch p.ActionType {
	case packet.TitleActionClear:
		t.title, t.subtitle, t.shown = "", "", false
	case packet.TitleActionReset:
		*t = titleState{in: 10, stay: 70, out: 20, actionBar: t.actionBar, barSince: t.barSince, barShown: t.barShown}
	case packet.TitleActionSetTitle, packet.TitleActionTitleTextObject:
		t.title, t.since, t.shown = read(p.Text), tick, true
		if p.FadeInDuration|p.RemainDuration|p.FadeOutDuration != 0 && p.FadeInDuration >= 0 {
			times()
		}
	case packet.TitleActionSetSubtitle, packet.TitleActionSubtitleTextObject:
		t.subtitle = read(p.Text)
	case packet.TitleActionSetActionBar, packet.TitleActionActionbarTextObject:
		t.actionBar, t.barSince, t.barShown = read(p.Text), tick, true
	case packet.TitleActionSetDurations:
		times()
	}
}

// alpha is how much of the title shows at a tick.
func (t *titleState) alpha(tick uint64) float64 {
	if !t.shown {
		return 0
	}
	at := int64(tick - t.since)
	in, stay, out := int64(t.in), int64(t.stay), int64(t.out)
	switch {
	case at < in:
		return float64(at+1) / float64(in+1)
	case at < in+stay:
		return 1
	case at < in+stay+out:
		return 1 - float64(at-in-stay)/float64(out)
	}
	return 0
}

func (s *session) bossEvent(p *packet.BossEvent) {
	x := &s.screen
	if p.EventType == packet.BossEventHide {
		delete(x.bosses, p.BossEntityUniqueID)
		return
	}
	b := x.bosses[p.BossEntityUniqueID]
	if b == nil {
		if p.EventType != packet.BossEventShow || len(x.bosses) >= maxBosses {
			return
		}
		if x.bosses == nil {
			x.bosses = map[int64]*bossBar{}
		}
		b = &bossBar{since: s.tick, health: 1}
		x.bosses[p.BossEntityUniqueID] = b
	}
	title := func() { b.title = s.readText(p.BossBarTitle) }
	health := func() { b.health = float32(max(0, min(1, finite(float64(p.HealthPercentage))))) }
	switch p.EventType {
	case packet.BossEventShow:
		title()
		health()
		b.color, b.overlay = p.Colour, p.Overlay
	case packet.BossEventHealthPercentage:
		health()
	case packet.BossEventTitle:
		title()
	case packet.BossEventAppearanceProperties, packet.BossEventTexture:
		b.color, b.overlay = p.Colour, p.Overlay
	}
}

func (x *screenState) sortedBosses() []int64 {
	return slices.SortedFunc(maps.Keys(x.bosses), func(a, b int64) int {
		return cmp.Or(cmp.Compare(x.bosses[a].since, x.bosses[b].since), cmp.Compare(a, b))
	})
}

// A waypoint of the locator bar. Updates change only what they carry.
type waypoint struct {
	Visible  bool   `json:"visible"`
	Position *vec   `json:"position,omitempty"`
	Dim      int32  `json:"dimension"`
	Texture  string `json:"texture,omitempty"`
	Size     []int  `json:"icon_size,omitempty"`
	Color    string `json:"color"`
	Entity   string `json:"entity,omitempty"`
	color    uint32
	entity   *int64
}

const maxWaypoints = 4096

func (x *screenState) locator(list []protocol.LocatorBarWaypoint) {
	if x.waypoints == nil {
		x.waypoints = map[uuid.UUID]*waypoint{}
	}
	for _, w := range list {
		if w.Action == protocol.WaypointActionRemove {
			delete(x.waypoints, w.GroupHandle)
			continue
		}
		at := x.waypoints[w.GroupHandle]
		if at == nil {
			if len(x.waypoints) >= maxWaypoints {
				continue
			}
			at = &waypoint{Visible: true, color: 0xffffff}
			x.waypoints[w.GroupHandle] = at
		}
		d := w.Waypoint
		setOptional(&at.Visible, d.Visible)
		if v, ok := d.WorldPosition.Value(); ok {
			p := finiteVec(v.Position)
			at.Position, at.Dim = &p, v.DimensionID
		}
		if v, ok := d.TexturePath.Value(); ok {
			at.Texture = clip(v, 512)
		}
		if v, ok := d.IconSize.Value(); ok {
			at.Size = []int{int(max(0, min(256, finite(float64(v[0]))))), int(max(0, min(256, finite(float64(v[1])))))}
		}
		if v, ok := d.Colour.Value(); ok {
			at.color = uint32(v) & 0xffffff
		}
		if v, ok := d.ActorUniqueID.Value(); ok {
			at.entity, at.Entity = &v, formatID(v)
		}
		at.Color = hexColor(at.color)
	}
}

func (x *screenState) playerLocation(p *packet.PlayerLocation) {
	if p.Type == packet.PlayerLocationTypeHide {
		delete(x.locations, p.EntityUniqueID)
		return
	}
	if x.locations == nil {
		x.locations = map[int64]vec{}
	}
	if _, known := x.locations[p.EntityUniqueID]; known || len(x.locations) < maxWaypoints {
		x.locations[p.EntityUniqueID] = finiteVec(p.Position)
	}
}

func (x *screenState) totem(tick uint64) { x.totemAt, x.totemOn = tick, true }

type openSign struct {
	position protocol.BlockPos
	front    bool
}

// mapPicture is what the server has sent of a map's 128 by 128 pixels.
type mapPicture struct {
	im          *image.NRGBA
	scale       byte
	locked      bool
	dimension   byte
	origin      protocol.BlockPos
	decorations []protocol.MapDecoration
	tracked     int
	updates     int
	filled      int
	known       []bool
}

const (
	mapSide = 128
	maxMaps = 1024
)

func (x *screenState) mapData(p *packet.ClientBoundMapItemData) string {
	m := x.maps[p.MapID]
	if m == nil {
		if len(x.maps) >= maxMaps {
			return "more than 1024 maps"
		}
		if x.maps == nil {
			x.maps = map[int64]*mapPicture{}
		}
		m = &mapPicture{im: image.NewNRGBA(image.Rect(0, 0, mapSide, mapSide)), known: make([]bool, mapSide*mapSide)}
		x.maps[p.MapID] = m
	}
	m.locked, m.dimension, m.origin = p.LockedMap, p.Dimension, p.Origin
	m.updates++
	setOptional(&m.scale, p.Scale)
	if v, ok := p.Decorations.Value(); ok {
		m.decorations = v[:min(len(v), 1024)]
	}
	if v, ok := p.TrackedObjects.Value(); ok {
		m.tracked = len(v)
	}
	pixels, ok := p.Pixels.Value()
	if !ok {
		return ""
	}
	w, _ := p.Width.Value()
	h, _ := p.Height.Value()
	x0, _ := p.XOffset.Value()
	y0, _ := p.YOffset.Value()
	if w < 1 || h < 1 || x0 < 0 || y0 < 0 || w > mapSide || h > mapSide || x0+w > mapSide || y0+h > mapSide || len(pixels) < int(w*h) {
		return "a map update of " + strconv.Itoa(int(w)) + "x" + strconv.Itoa(int(h)) + " at " + strconv.Itoa(int(x0)) + "," + strconv.Itoa(int(y0)) + " with " + strconv.Itoa(len(pixels)) + " pixels"
	}
	for y := range int(h) {
		for i := range int(w) {
			c := pixels[y*int(w)+i]
			at := (y+int(y0))*mapSide + i + int(x0)
			copy(m.im.Pix[at*4:], []uint8{c.R, c.G, c.B, c.A})
			if !m.known[at] {
				m.known[at] = true
				m.filled++
			}
		}
	}
	return ""
}

// askMap asks for a map that the player holds or sees but has no picture of.
func (s *session) askMap(id int64) error {
	x := &s.screen
	if x.maps[id] != nil || x.mapAsked[id] || len(x.mapAsked) >= maxMaps {
		return nil
	}
	if x.mapAsked == nil {
		x.mapAsked = map[int64]bool{}
	}
	x.mapAsked[id] = true
	return s.send(&packet.MapInfoRequest{MapID: id})
}

func (m *mapPicture) state(id int64) object {
	list := make([]object, len(m.decorations))
	for i, d := range m.decorations {
		list[i] = object{"type": d.Type, "rotation": d.Rotation, "x": int8(d.X), "y": int8(d.Y), "label": clip(d.Label, 256)}
	}
	return object{"id": formatID(id), "scale": m.scale, "locked": m.locked, "dimension": m.dimension, "origin": m.origin, "decorations": list,
		"tracked": m.tracked, "updates": m.updates, "filled": round3(float64(m.filled) / (mapSide * mapSide))}
}

func (s *session) message(source, msg, kind string) {
	s.sequence++
	s.messages = append(s.messages, object{"sequence": s.sequence, "message": clip(msg, 8192), "source": clip(source, 1024), "kind": kind, "tick": s.tick})
	if len(s.messages) > 64 {
		s.messages = s.messages[1:]
	}
}

var textKinds = [...]string{"Raw", "Chat", "Translation", "Popup", "JukeboxPopup", "Tip", "System", "Whisper", "Announcement", "Whisper", "Object", "Announcement"}

func (s *session) textPacket(p *packet.Text) {
	text := p.Message
	switch p.TextType {
	case packet.TextTypeObject, packet.TextTypeObjectWhisper, packet.TextTypeObjectAnnouncement:
		text = s.rawText(p.Message)
	case packet.TextTypeTranslation, packet.TextTypePopup, packet.TextTypeJukeboxPopup, packet.TextTypeTip:
		text = s.translate(p.Message, p.Parameters...)
	default:
		if p.NeedsTranslation {
			text = s.translate(p.Message, p.Parameters...)
		}
	}
	x := &s.screen
	switch p.TextType {
	case packet.TextTypePopup:
		x.popup.set(text, s.tick)
		return
	case packet.TextTypeJukeboxPopup:
		x.jukebox.set(text, s.tick)
		return
	case packet.TextTypeTip:
		x.tip.set(text, s.tick)
		return
	}
	kind := "Chat"
	if int(p.TextType) < len(textKinds) {
		kind = textKinds[p.TextType]
	}
	s.message(p.SourceName, text, kind)
}

func (s *session) receiveScreen(pk packet.Packet) (bool, error) {
	x := &s.screen
	switch p := pk.(type) {
	case *packet.Text:
		s.textPacket(p)
	case *packet.Chat:
		s.signedChat(p)
	case *packet.CommandOutput:
		for _, m := range p.OutputMessages[:min(len(p.OutputMessages), 64)] {
			s.message("", s.commandText(m), "System")
		}
	case *packet.SetTitle:
		read := s.keys
		switch p.ActionType {
		case packet.TitleActionTitleTextObject, packet.TitleActionSubtitleTextObject, packet.TitleActionActionbarTextObject:
			read = s.rawText
		}
		x.setTitle(p, s.tick, func(text string) string { return read(clip(text, maxFormText)) })
		s.ui.stale = true
	case *packet.ToastRequest:
		if len(x.toasts) == maxToasts {
			x.toasts = x.toasts[1:]
		}
		x.toasts = append(x.toasts, toast{s.readText(p.Title), s.readText(p.Message), s.tick})
	case *packet.BossEvent:
		s.bossEvent(p)
	case *packet.SetDisplayObjective:
		x.board.display(p, s.readText(p.DisplayName))
	case *packet.RemoveObjective:
		x.board.remove(clip(p.ObjectiveName, 512))
	case *packet.SetScore:
		x.board.update(p.Entries)
	case *packet.SetScoreboardIdentity:
		x.board.identify(p)
	case *packet.SetHud:
		if x.hidden == nil {
			x.hidden = map[int32]bool{}
		}
		for _, e := range p.Elements[:min(len(p.Elements), 64)] {
			if p.Visibility == packet.HudVisibilityHide {
				x.hidden[e] = true
			} else {
				delete(x.hidden, e)
			}
		}
	case *packet.UpdateClientInputLocks:
		x.locks = p.Locks
	case *packet.LocatorBar:
		x.locator(p.Waypoints)
	case *packet.ModalFormRequest:
		if x.form != nil && len(x.under) < maxForms {
			x.under = append(x.under, x.form)
		}
		x.form = s.newForm(p.FormID, p.FormData)
		x.opened++
	case *packet.ServerSettingsResponse:
		x.settings = s.newForm(p.FormID, p.FormData)
		x.opened++
	case *packet.ClientBoundCloseForm:
		// The client closes all of them, and tells the server so for each.
		for x.form != nil {
			f := x.form
			s.forgetForm(f)
			s.answered(object{"kind": "form", "form_id": f.ID, "closed_by": "server"})
			if err := s.send(&packet.ModalFormResponse{FormID: f.ID, CancelReason: protocol.Option(uint8(packet.ModalFormCancelReasonUserClosed))}); err != nil {
				return true, err
			}
		}
	case *packet.NPCDialogue:
		return true, s.openDialogue(p)
	case *packet.ClientBoundDataDrivenUIShowScreen:
		s.showScreen(p)
	case *packet.ClientBoundDataDrivenUICloseScreen:
		return true, s.closeScreens(p.FormID)
	case *packet.ClientBoundDataDrivenUIReload:
		s.note("ClientBoundDataDrivenUIReload", object{})
	case *packet.ClientBoundDataStore:
		s.updateStore(p.Updates)
	case *packet.OpenSign:
		x.sign = &openSign{p.Position, p.FrontSide}
		x.opened++
	case *packet.ClientBoundMapItemData:
		if why := x.mapData(p); why != "" {
			s.problem("map %d: %s", p.MapID, why)
		}
	case *packet.GUIDataPickItem:
		x.itemText.set(s.readText(p.ItemName), s.tick)
		x.itemMore = s.readText(p.ItemEffects)
	case *packet.OnScreenTextureAnimation:
		x.animation = object{"effect": effectName(int32(p.AnimationType)), "id": p.AnimationType, "tick": s.tick}
	default:
		return false, nil
	}
	return true, nil
}

func (s *session) signedChat(p *packet.Chat) {
	room, _ := p.RoomID.Value()
	s.note("Chat", object{"room": clip(room, 256), "message_id": clip(p.SignedChat.MessageID, 256)})
	name, text := p.SignedChat.AuthorName, p.SignedChat.ScanText
	if f, ok := p.Formatting.Value(); ok {
		around := func(before protocol.Optional[string], text string, after protocol.Optional[string]) string {
			a, _ := before.Value()
			b, _ := after.Value()
			return clip(a, 1024) + text + clip(b, 1024)
		}
		name, text = around(f.NamePrefix, name, f.NamePostfix), around(f.MessagePrefix, text, f.MessagePostfix)
	}
	s.message(name, text, "Chat")
}

// stepScreen drops what has been shown long enough.
func (s *session) stepScreen() {
	x := &s.screen
	kept := x.toasts[:0]
	for _, t := range x.toasts {
		if s.tick-t.since < toastTicks*uint64(max(1, len(x.toasts))) {
			kept = append(kept, t)
		}
	}
	x.toasts = kept
	if x.totemOn && s.tick-x.totemAt > totemTicks {
		x.totemOn = false
	}
	s.watchHand()
	s.watchScreens()
	s.stepShapes()
	s.stepCracks()
	s.checkScreens()
}

// answered keeps how the last dialogs were closed, for scripts that check it.
func (s *session) answered(row object) {
	row["tick"] = s.tick
	s.screen.answers = append(s.screen.answers, row)
	if len(s.screen.answers) > 16 {
		s.screen.answers = s.screen.answers[1:]
	}
}

func (s *session) hudState() object {
	x := &s.screen
	t := &x.title
	hud := object{"health": s.health, "food": s.food, "held_slot": s.held, "hidden": []string{}, "input_locks": []string{}}
	title := object{"text": t.title, "subtitle": t.subtitle, "fade_in": t.in, "stay": t.stay, "fade_out": t.out, "visible": t.alpha(s.tick) > 0, "alpha": round3(t.alpha(s.tick))}
	if t.shown {
		title["age"] = s.tick - t.since
	}
	hud["title"] = title
	hud["action_bar"] = object{"text": t.actionBar, "visible": t.barShown && s.tick-t.barSince < actionTicks}
	hud["popup"] = object{"text": x.popup.text, "visible": x.popup.alive(s.tick, popupTicks)}
	hud["jukebox"] = object{"text": x.jukebox.text, "visible": x.jukebox.alive(s.tick, popupTicks)}
	hud["tip"] = object{"text": x.tip.text, "visible": x.tip.alive(s.tick, tipTicks)}
	hud["item_text"] = object{"name": x.itemText.text, "effects": x.itemMore, "visible": x.itemText.alive(s.tick, popupTicks)}
	toasts := []object{}
	for _, t := range x.toasts {
		toasts = append(toasts, object{"title": t.title, "message": t.message, "age": s.tick - t.since})
	}
	hud["toasts"] = toasts
	hud["forms_open"] = len(x.under) + boolInt(x.form != nil)
	hud["dialogs_opened"] = x.opened
	bosses := []object{}
	for _, id := range x.sortedBosses() {
		b := x.bosses[id]
		bosses = append(bosses, object{"id": formatID(id), "title": b.title, "progress": b.health, "color": named(bossColors[:], int(b.color)),
			"overlay": named(bossOverlays[:], int(b.overlay))})
	}
	hud["boss_bars"] = bosses
	hud["scoreboard"] = s.scoreboardState()
	hidden := []string{}
	for _, e := range slices.Sorted(maps.Keys(x.hidden)) {
		hidden = append(hidden, named(hudElements, int(e)))
	}
	hud["hidden"] = hidden
	locks := []string{}
	for _, l := range lockNames {
		if x.locks&l.bit != 0 {
			locks = append(locks, l.name)
		}
	}
	hud["input_locks"], hud["input_lock_bits"] = locks, x.locks
	waypoints := object{}
	for id, w := range x.waypoints {
		waypoints[id.String()] = w
	}
	locations := object{}
	for id, at := range x.locations {
		locations[formatID(id)] = at
	}
	hud["locator_bar"] = object{"waypoints": waypoints, "players": locations}
	own := s.self()
	hud["effects"] = append([]mobEffect{}, own.activeEffects(s.tick)...)
	experience := object{"level": own.Attribute["minecraft:player.level"], "progress": own.Attribute["minecraft:player.experience"]}
	hud["experience"] = experience
	hud["saturation"], hud["absorption"] = own.Attribute["minecraft:player.saturation"], own.Attribute["minecraft:absorption"]
	if x.animation != nil {
		hud["texture_animation"] = x.animation
	}
	return hud
}

// screensOpen names what covers the view, the front one last.
func (s *session) screensOpen() []string {
	x := &s.screen
	screens := []string{}
	if !s.loaded() || s.life.changing != nil {
		screens = append(screens, "Loading")
	} else {
		screens = append(screens, "Gameplay")
	}
	for _, d := range x.screens {
		screens = append(screens, d.id)
	}
	if s.window != nil {
		screens = append(screens, "Container")
	}
	if x.dialogue != nil {
		screens = append(screens, "NpcDialogue")
	}
	if x.sign != nil {
		screens = append(screens, "Sign")
	}
	if x.settings != nil {
		screens = append(screens, "ServerSettings")
	}
	if x.form != nil {
		screens = append(screens, "Form")
	}
	if s.life.dead {
		screens = append(screens, "Death")
	}
	return screens
}

func (x *screenState) signState() any {
	if x.sign == nil {
		return nil
	}
	return object{"position": x.sign.position, "front": x.sign.front}
}

func (s *session) mapsState() []object {
	out := []object{}
	for _, id := range slices.Sorted(maps.Keys(s.screen.maps)) {
		if len(out) < 64 {
			out = append(out, s.screen.maps[id].state(id))
		}
	}
	return out
}

func (x *screenState) storeState() map[string]any {
	out := make(map[string]any, len(x.store))
	for name, v := range x.store {
		out[name] = v.value
	}
	return out
}

func trimColor(text string) string { return strings.TrimSpace(plainText(text)) }
