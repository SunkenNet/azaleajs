package engine

import (
	"fmt"
	"math"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"azaleajs/internal/assets"
	"azaleajs/internal/chat"
	"azaleajs/internal/client"
	"azaleajs/internal/core"
	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/nbt"
	"azaleajs/internal/nbt/jsonvalue"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
	"azaleajs/internal/registry/data"
)

type Converter struct {
	id             js.BotID
	client         *client.Client
	stats          *Stats
	started        time.Time
	connectStarted time.Time
	spawned        bool
	inPlayCounted  bool
	online         bool
	ticks          uint64
	hasGameTime    bool
	lastGameTime   uint64
	lastGameAt     time.Time
	hasLastTick    bool
	lastTickAt     time.Time
	// One death is one event: a vanilla death sends health 0 and PlayerCombatKill, and health above 0 or a
	// respawn ends it.
	dead        bool
	undelivered *atomic.Uint32
	name        string
	inGame      bool
}

func NewConverter(id js.BotID, name string, c *client.Client, stats *Stats, connectStarted time.Time) *Converter {
	return &Converter{
		id:             id,
		name:           name,
		client:         c,
		stats:          stats,
		started:        time.Now(),
		connectStarted: connectStarted,
		undelivered:    &atomic.Uint32{},
	}
}

func TextOf(t chat.FormattedText) string {
	if t == nil {
		return ""
	}
	return chat.Plain(t)
}

func ComponentJSON(t chat.FormattedText) jsonv.Value {
	if t == nil {
		return nil
	}
	return fromJSONValue(chat.ToJSON(t))
}

func NBTJSON(root *nbt.Compound) jsonv.Value {
	return fromJSONValue(nbt.RootToJSON(root))
}

func JSONToNBT(value jsonv.Value) nbt.Tag {
	parsed, err := jsonvalue.Unmarshal([]byte(jsonv.Marshal(value)))
	if err != nil {
		return nil
	}
	root := nbt.RootFromJSON(parsed)
	if root == nil {
		return nil
	}
	return *root
}

func Vec3JSON(v core.Vec3) *jsonv.Object {
	return vec3JSON(v.X, v.Y, v.Z)
}

func vec3JSON(x, y, z float64) *jsonv.Object {
	return jsonv.Obj("x", jsonv.Float(x), "y", jsonv.Float(y), "z", jsonv.Float(z))
}

func PlayerInfoJSON(info client.PlayerInfo) jsonv.Value {
	return jsonv.Obj(
		"uuid", info.UUID.String(),
		"username", info.Profile.Name,
		"gamemode", strings.ToLower(info.GameMode.Name()),
		"ping", jsonv.Int(int64(info.Latency)),
		"displayName", optionalText(info.DisplayName),
	)
}

func fromJSONValue(value any) jsonv.Value {
	switch typed := value.(type) {
	case nil:
		return nil
	case bool:
		return typed
	case string:
		return typed
	case int64:
		return jsonv.Int(typed)
	case uint64:
		return jsonv.Uint(typed)
	case float64:
		return jsonv.Float(typed)
	case []any:
		out := make([]jsonv.Value, len(typed))
		for index, item := range typed {
			out[index] = fromJSONValue(item)
		}
		return out
	case *jsonvalue.Object:
		object := jsonv.NewObject()
		for key, item := range typed.All() {
			object.Set(key, fromJSONValue(item))
		}
		return object
	}
	return nil
}

func optionalText(t chat.FormattedText) jsonv.Value {
	if t == nil {
		return nil
	}
	return TextOf(t)
}

func (cv *Converter) event(name string, data jsonv.Value) js.BotMsg {
	return js.Event{ID: cv.id, Name: name, Data: data}
}

func (cv *Converter) Finish() {
	if cv.online {
		cv.online = false
		cv.stats.Online.Add(^uint64(0))
	}
}

func (cv *Converter) Convert(event client.Event) []js.BotMsg {
	var out []js.BotMsg
	switch ev := event.(type) {
	case client.InitEvent:
		cv.inGame = true
		cv.stats.Configuring.Remove(uint64(cv.id))
	case client.LoginEvent:
		debugJoinf("[join] bot %d login after %d ms", cv.id, time.Since(cv.started).Milliseconds())
		cv.stats.Logins.Add(1)
		cv.stats.LoginTimes.Record(uint64(time.Since(cv.connectStarted).Milliseconds()))
		out = append(out, cv.event("login", nil))
	case client.SpawnEvent:
		if !cv.spawned {
			debugJoinf("[join] bot %d spawn after %d ms", cv.id, time.Since(cv.started).Milliseconds())
		}
		if !cv.inPlayCounted {
			cv.inPlayCounted = true
			cv.stats.RecordJoin(uint64(time.Since(cv.connectStarted).Milliseconds()))
			cv.stats.RecordInPlay(cv.name)
			cv.stats.Sessions.Add(1)
		}
		if !cv.online {
			cv.online = true
			cv.stats.Online.Add(1)
		}
		cv.spawned = true
		out = append(out, cv.event("spawn", nil))
	case client.ChatEvent:
		out = append(out, cv.convertChat(ev.Packet))
	case client.TickEvent:
		now := time.Now()
		if cv.hasLastTick {
			gap := now.Sub(cv.lastTickAt)
			if gap.Milliseconds() > 1000 {
				if _, set := os.LookupEnv("AZALEAJS_DEBUG_TICKS"); set {
					fmt.Fprintf(os.Stderr, "[engine] bot %d waited %d ms between ticks (t=%.1fs)\n",
						cv.id, gap.Milliseconds(), time.Since(cv.started).Seconds())
				}
			}
		}
		cv.hasLastTick = true
		cv.lastTickAt = now
		cv.ticks++
		cv.stats.Ticks.Add(1)
		if cv.undelivered.Add(1) == 1 {
			out = append(out, js.Tick{ID: cv.id, Ticks: cv.undelivered})
		}
	case client.PacketEvent:
		// azalea raises its packet event only for packets that decoded.
		if ev.Packet != nil {
			cv.stats.Packets.Add(1)
			out = cv.convertPacket(ev.Packet, out)
		}
	case client.AddPlayerEvent:
		out = append(out, cv.event("addPlayer", PlayerInfoJSON(ev.Info)))
	case client.RemovePlayerEvent:
		out = append(out, cv.event("removePlayer", PlayerInfoJSON(ev.Info)))
	case client.UpdatePlayerEvent:
		out = append(out, cv.event("updatePlayer", PlayerInfoJSON(ev.Info)))
	case client.DeathEvent:
		if !cv.dead {
			cv.dead = true
			cv.stats.Deaths.Add(1)
			message := ""
			if ev.Packet != nil {
				message = TextOf(ev.Packet.Message)
			}
			out = append(out, cv.event("death", jsonv.Obj("message", message)))
		}
	case client.DisconnectEvent:
		out = cv.convertDisconnect(ev.Reason, out)
	case client.ConnectionFailedEvent:
		cv.stats.RecordFailedConnect(cv.name, ErrnoName(ev.Err))
		cv.stats.Errors.Add(1)
		message := "connection failed: " + assets.IOError(ev.Err).Error()
		out = append(out, cv.event("error", jsonv.Obj("message", message)))
		out = append(out, js.Ended{ID: cv.id, Reason: message})
	case client.ReceiveChunkEvent:
		cv.stats.Chunks.Add(1)
		out = append(out, cv.event("receiveChunk", jsonv.Obj("x", jsonv.Int(int64(ev.Pos.X)), "z", jsonv.Int(int64(ev.Pos.Z)))))
	}
	return out
}

func (cv *Converter) convertDisconnect(reason chat.FormattedText, out []js.BotMsg) []js.BotMsg {
	reasonText := "disconnected"
	if reason != nil {
		reasonText = TextOf(reason)
	}
	reasonJSON := ComponentJSON(reason)
	kicked := reason != nil
	cv.stats.Disconnects.Add(1)
	configuring := cv.stats.Configuring.Remove(uint64(cv.id))
	if kicked {
		cv.stats.Kicks.Add(1)
		state := "login"
		if cv.inGame {
			state = "play"
		} else if configuring {
			state = "config"
		}
		cv.stats.RecordDisconnected(cv.name, state, reasonText)
	}
	out = append(out, cv.event("disconnect", jsonv.Obj("reason", reasonText, "json", reasonJSON, "kicked", kicked)))
	if !cv.stats.Quitting.Remove(uint64(cv.id)) {
		cv.stats.Lost.Add(1)
	}
	ended := reasonText
	if kicked {
		ended = "kicked: " + reasonText
	}
	return append(out, js.Ended{ID: cv.id, Reason: ended})
}

func (cv *Converter) convertChat(packet client.ChatPacket) js.BotMsg {
	message := packet.Message()
	kind, overlay := "player", false
	switch {
	case packet.System != nil:
		kind, overlay = "system", packet.System.Overlay
	case packet.Disguised != nil:
		kind = "disguised"
	}
	sender, hasSender, content := packet.SplitSenderAndContent()
	var senderJSON jsonv.Value
	if hasSender {
		senderJSON = sender
	}
	return cv.event("chat", jsonv.Obj(
		"message", TextOf(message),
		"json", ComponentJSON(message),
		"kind", kind,
		"overlay", overlay,
		"sender", senderJSON,
		"content", content,
		"whisper", packet.IsWhisper(),
	))
}

func entityID(id core.MinecraftEntityID) jsonv.Number {
	return jsonv.Int(int64(id))
}

func f32JSON(value float32) jsonv.Number {
	return jsonv.Float(float64(value))
}

func u32JSON(value uint32) jsonv.Number {
	return jsonv.Uint(uint64(value))
}

func i32JSON(value int32) jsonv.Number {
	return jsonv.Int(int64(value))
}

func textEvent(t chat.FormattedText) *jsonv.Object {
	return jsonv.Obj("text", TextOf(t), "json", ComponentJSON(t))
}

// silentPacket reports the packets of a crowd moving about, which
// convertPacket makes no message of. They are most of a crowded run's
// packets, so they are counted where they arrive rather than handed to the
// bot's forwarder.
func silentPacket(packet game.ClientboundPacket) bool {
	switch packet.(type) {
	case *game.ClientboundMoveEntityPos, *game.ClientboundMoveEntityPosRot, *game.ClientboundMoveEntityRot,
		*game.ClientboundRotateHead, *game.ClientboundEntityPositionSync, *game.ClientboundSetEntityMotion,
		*game.ClientboundSetEntityData, *game.ClientboundUpdateAttributes, *game.ClientboundSetEquipment:
		return true
	}
	return false
}

func (cv *Converter) convertPacket(packet game.ClientboundPacket, out []js.BotMsg) []js.BotMsg {
	switch p := packet.(type) {
	case *game.ClientboundSetHealth:
		if p.Health > 0 {
			cv.dead = false
		}
		out = append(out, cv.event("setHealth", jsonv.Obj("health", f32JSON(p.Health), "food", u32JSON(p.Food), "saturation", f32JSON(p.Saturation))))
	case *game.ClientboundAddEntity:
		cv.stats.EntitiesAdded.Add(1)
		name := p.EntityType.String()
		out = append(out, cv.event("addEntity", jsonv.Obj(
			"id", entityID(p.EntityID),
			"uuid", p.UUID.String(),
			"kind", ShortName(name),
			"category", EntityCategory(name),
			"position", Vec3JSON(p.Position),
			"data", i32JSON(p.Data),
		)))
	case *game.ClientboundRemoveEntities:
		ids := make([]jsonv.Value, len(p.EntityIds))
		for index, id := range p.EntityIds {
			ids[index] = entityID(id)
		}
		out = append(out, cv.event("removeEntities", jsonv.Obj("ids", ids)))
	case *game.ClientboundHurtAnimation:
		out = append(out, cv.event("hurtAnimation", jsonv.Obj("id", entityID(p.EntityID), "sourceId", nil)))
	case *game.ClientboundDamageEvent:
		var source jsonv.Value
		if p.SourceCauseID.Valid {
			source = entityID(p.SourceCauseID.ID)
		}
		var position jsonv.Value
		if p.SourcePosition != nil {
			position = Vec3JSON(*p.SourcePosition)
		}
		out = append(out, cv.event("damageEvent", jsonv.Obj(
			"id", entityID(p.EntityID), "sourceId", source, "sourcePosition", position, "typeId", u32JSON(p.SourceTypeID),
		)))
	case *game.ClientboundAnimate:
		action := animationActionName(p.Action)
		if strings.Contains(action, "Swing") {
			out = append(out, cv.event("animate", jsonv.Obj("id", entityID(p.EntityID), "action", action)))
		}
	case *game.ClientboundSound:
		out = append(out, js.PositionedSound{ID: cv.id, Name: soundName(p.Sound),
			X: p.X, Y: p.Y, Z: p.Z, Volume: p.Volume, Pitch: p.Pitch})
	case *game.ClientboundSoundEntity:
		out = append(out, cv.event("sound", jsonv.Obj(
			"name", soundName(p.Sound),
			"entityId", entityID(p.EntityID),
			"position", nil,
			"volume", f32JSON(p.Volume),
			"pitch", f32JSON(p.Pitch),
		)))
	case *game.ClientboundBlockUpdate:
		position := vec3JSON(float64(p.Pos.X), float64(p.Pos.Y), float64(p.Pos.Z))
		out = append(out, cv.event("blockUpdate", jsonv.Obj("position", position, "stateId", u32JSON(uint32(p.BlockState)))))
	case *game.ClientboundSectionBlocksUpdate:
		for _, state := range p.States {
			x := p.SectionPos.X*16 + int32(state.Pos.X)
			y := p.SectionPos.Y*16 + int32(state.Pos.Y)
			z := p.SectionPos.Z*16 + int32(state.Pos.Z)
			position := vec3JSON(float64(x), float64(y), float64(z))
			out = append(out, cv.event("blockUpdate", jsonv.Obj("position", position, "stateId", u32JSON(uint32(state.State)))))
		}
	case *game.ClientboundOpenScreen:
		out = append(out, cv.event("openScreen", jsonv.Obj(
			"id", i32JSON(p.ContainerID),
			"type", ShortName(p.MenuType.String()),
			"title", TextOf(p.Title),
			"titleJson", ComponentJSON(p.Title),
		)))
	case *game.ClientboundContainerClose:
		out = append(out, cv.event("containerClose", jsonv.Obj("id", i32JSON(p.ContainerID))))
	case *game.ClientboundContainerSetContent:
		out = append(out, cv.event("containerSetContent", jsonv.Obj("id", i32JSON(p.ContainerID), "count", jsonv.Int(int64(len(p.Items))))))
	case *game.ClientboundContainerSetSlot:
		out = append(out, cv.event("containerSetSlot", jsonv.Obj("id", i32JSON(p.ContainerID), "slot", jsonv.Uint(uint64(p.Slot)))))
	case *game.ClientboundSetCursorItem:
		out = append(out, cv.event("setCursorItem", nil))
	case *game.ClientboundSetPlayerInventory:
		out = append(out, cv.event("setPlayerInventory", jsonv.Obj("slot", u32JSON(p.Slot))))
	case *game.ClientboundBlockChangedAck:
		out = append(out, cv.event("blockChangedAck", jsonv.Obj("seq", u32JSON(p.Seq))))
	case *game.ClientboundSetTime:
		out = append(out, cv.event("setTime", cv.setTime(p)))
	case *game.ClientboundPongResponse:
		now := PingTime(cv.stats)
		if now >= p.Time {
			micros := (now - p.Time) / 1000
			if micros < 60_000_000 {
				cv.stats.RTTHistogram.RecordMicros(micros)
			}
		}
	case *game.ClientboundSetTitleText:
		out = append(out, cv.event("setTitleText", textEvent(p.Text)))
	case *game.ClientboundSetSubtitleText:
		out = append(out, cv.event("setSubtitleText", textEvent(p.Text)))
	case *game.ClientboundSetActionBarText:
		out = append(out, cv.event("setActionBarText", textEvent(p.Text)))
	case *game.ClientboundClearTitles:
		out = append(out, cv.event("clearTitles", nil))
	case *game.ClientboundBossEvent:
		out = append(out, cv.event("bossEvent", bossEventJSON(p)))
	case *game.ClientboundSetObjective:
		out = append(out, cv.event("setObjective", objectiveJSON(p)))
	case *game.ClientboundSetDisplayObjective:
		out = append(out, cv.event("setDisplayObjective", jsonv.Obj(
			"slot", strings.ToLower(enumName(displaySlotNames, int(p.Slot))), "name", p.ObjectiveName,
		)))
	case *game.ClientboundSetScore:
		out = append(out, cv.event("setScore", jsonv.Obj(
			"owner", p.Owner,
			"objective", p.ObjectiveName,
			"value", i32JSON(int32(p.Score)),
			"display", optionalText(p.Display),
			"numberFormat", numberFormatJSON(p.NumberFormat),
		)))
	case *game.ClientboundResetScore:
		var objective jsonv.Value
		if p.ObjectiveName != nil {
			objective = *p.ObjectiveName
		}
		out = append(out, cv.event("resetScore", jsonv.Obj("owner", p.Owner, "objective", objective)))
	case *game.ClientboundSetPlayerTeam:
		out = append(out, cv.event("setPlayerTeam", teamJSON(p)))
	case *game.ClientboundTabList:
		out = append(out, cv.event("tabList", jsonv.Obj("header", TextOf(p.Header), "footer", TextOf(p.Footer))))
	case *game.ClientboundShowDialog:
		out = append(out, cv.event("showDialog", dialogJSON(p.Dialog)))
	case *game.ClientboundClearDialog:
		out = append(out, cv.event("clearDialog", nil))
	case *game.ClientboundCommands:
		out = append(out, cv.event("commands", commandsJSON(p)))
	case *game.ClientboundCommandSuggestions:
		out = append(out, cv.event("commandSuggestions", jsonv.Obj("id", u32JSON(p.RequestID), "matches", suggestionTexts(p.Suggestions))))
	case *game.ClientboundGameEvent:
		out = append(out, cv.event("gameEvent", jsonv.Obj("event", enumName(eventTypeNames, int(p.Event)), "param", f32JSON(p.Param))))
	case *game.ClientboundSetExperience:
		out = append(out, cv.event("setExperience", jsonv.Obj(
			"progress", f32JSON(p.ExperienceProgress), "level", u32JSON(p.ExperienceLevel), "points", u32JSON(p.TotalExperience),
		)))
	case *game.ClientboundTakeItemEntity:
		out = append(out, cv.event("takeItemEntity", jsonv.Obj(
			"collectorId", entityID(p.PlayerID), "collectedId", u32JSON(p.ItemID), "amount", u32JSON(p.Amount),
		)))
	case *game.ClientboundSetHeldSlot:
		out = append(out, cv.event("setHeldSlot", jsonv.Obj("slot", u32JSON(p.Slot))))
	case *game.ClientboundRespawn:
		cv.dead = false
		out = append(out, cv.event("respawn", nil))
	case *game.ClientboundResourcePackPush:
		out = append(out, cv.event("resourcePackPush", nil))
	case *game.ClientboundUpdateAdvancements:
		out = append(out, cv.event("updateAdvancements", advancementsJSON(p)))
	case *game.ClientboundAwardStats:
		out = append(out, cv.event("awardStats", statsJSON(p)))
	case *game.ClientboundOpenSignEditor:
		position := jsonv.Obj("x", i32JSON(p.Pos.X), "y", i32JSON(p.Pos.Y), "z", i32JSON(p.Pos.Z))
		out = append(out, cv.event("openSignEditor", jsonv.Obj("position", position, "front", p.IsFrontText)))
	case *game.ClientboundMerchantOffers:
		out = append(out, cv.event("merchantOffers", merchantOffersJSON(p)))
	case *game.ClientboundContainerSetData:
		out = append(out, cv.event("containerSetData", jsonv.Obj(
			"id", i32JSON(p.ContainerID), "property", jsonv.Uint(uint64(p.Property)), "value", jsonv.Int(int64(int16(p.Value))),
		)))
	}
	return out
}

func (cv *Converter) setTime(p *game.ClientboundSetTime) *jsonv.Object {
	now := time.Now()
	if cv.hasGameTime && p.GameTime > cv.lastGameTime {
		wall := now.Sub(cv.lastGameAt)
		if wall < 10*time.Second {
			cv.stats.GameTicks.Add(p.GameTime - cv.lastGameTime)
			cv.stats.GameWallNs.Add(uint64(wall.Nanoseconds()))
		}
	}
	cv.hasGameTime = true
	cv.lastGameTime = p.GameTime
	cv.lastGameAt = now
	if cv.stats.Sprinting.Load() {
		cv.stats.GameTimeFirst.CompareAndSwap(0, p.GameTime)
		storeMax(&cv.stats.GameTimeLast, p.GameTime)
	}
	// 26.3 sends the world clocks only when they change; dayTime is null otherwise.
	var dayTime, dayRate jsonv.Value
	for _, update := range p.ClockUpdates {
		// Rust matched on the clock's Debug text, `WorldClock { id: N }`, which never names the overworld: the
		// first clock always wins.
		clockName := strings.ToLower(fmt.Sprintf("WorldClock { id: %d }", uint32(update.Key)))
		if strings.Contains(clockName, "overworld") || dayTime == nil {
			dayTime = jsonv.Uint(update.Value.TotalTicks)
			dayRate = f32JSON(update.Value.Rate)
		}
	}
	return jsonv.Obj("gameTime", jsonv.Uint(p.GameTime), "dayTime", dayTime, "dayRate", dayRate)
}

func bossEventJSON(p *game.ClientboundBossEvent) *jsonv.Object {
	id := p.UUID.String()
	switch op := p.Operation.(type) {
	case game.BossEventOperationAdd:
		return jsonv.Obj("op", "add", "id", id, "title", TextOf(op.Value.Name), "progress", f32JSON(op.Value.Progress),
			"color", bossBarColorName(op.Value.Style.Color))
	case game.BossEventOperationRemove:
		return jsonv.Obj("op", "remove", "id", id)
	case game.BossEventOperationUpdateProgress:
		return jsonv.Obj("op", "progress", "id", id, "progress", f32JSON(op.Value))
	case game.BossEventOperationUpdateName:
		return jsonv.Obj("op", "name", "id", id, "title", TextOf(op.Value))
	case game.BossEventOperationUpdateStyle:
		return jsonv.Obj("op", "style", "id", id, "color", bossBarColorName(op.Value.Color))
	case game.BossEventOperationUpdateProperties:
		return jsonv.Obj("op", "properties", "id", id)
	}
	return jsonv.Obj("op", "properties", "id", id)
}

func objectiveJSON(p *game.ClientboundSetObjective) *jsonv.Object {
	switch method := p.Method.(type) {
	case game.ObjectiveMethodAdd:
		return jsonv.Obj("op", "set", "name", p.ObjectiveName, "title", TextOf(method.DisplayName),
			"numberFormat", numberFormatJSON(method.NumberFormat))
	case game.ObjectiveMethodChange:
		return jsonv.Obj("op", "set", "name", p.ObjectiveName, "title", TextOf(method.DisplayName),
			"numberFormat", numberFormatJSON(method.NumberFormat))
	}
	return jsonv.Obj("op", "remove", "name", p.ObjectiveName)
}

func teamParametersJSON(params game.TeamParameters) *jsonv.Object {
	var color jsonv.Value
	if params.Color != nil {
		color = strings.ToLower(enumName(chatFormattingNames, int(*params.Color)))
	}
	return jsonv.Obj(
		"displayName", TextOf(params.DisplayName),
		"prefix", TextOf(params.PlayerPrefix),
		"suffix", TextOf(params.PlayerSuffix),
		"color", color,
	)
}

func teamJSON(p *game.ClientboundSetPlayerTeam) *jsonv.Object {
	switch method := p.Method.(type) {
	case game.TeamMethodAdd:
		return jsonv.Obj("op", "add", "team", p.Name, "params", teamParametersJSON(method.Parameters),
			"players", jsonStrings(method.Players))
	case game.TeamMethodRemove:
		return jsonv.Obj("op", "remove", "team", p.Name)
	case game.TeamMethodChange:
		return jsonv.Obj("op", "change", "team", p.Name, "params", teamParametersJSON(method.Value))
	case game.TeamMethodJoin:
		return jsonv.Obj("op", "join", "team", p.Name, "players", jsonStrings(method.Value))
	case game.TeamMethodLeave:
		return jsonv.Obj("op", "leave", "team", p.Name, "players", jsonStrings(method.Value))
	}
	return jsonv.Obj("op", "remove", "team", p.Name)
}

func suggestionTexts(suggestions game.Suggestions) jsonv.Value {
	texts := make([]string, len(suggestions.Suggestions))
	for index, suggestion := range suggestions.Suggestions {
		texts[index] = suggestion.Text
	}
	// azalea sorts the suggestions it reads; the Go packet keeps them as sent.
	slices.Sort(texts)
	return jsonStrings(texts)
}

func numberFormatJSON(format common.NumberFormat) jsonv.Value {
	switch typed := format.(type) {
	case common.NumberFormatBlank:
		return jsonv.Obj("type", "blank")
	case common.NumberFormatStyled:
		return jsonv.Obj("type", "styled")
	case common.NumberFormatFixed:
		return jsonv.Obj("type", "fixed", "text", TextOf(typed.Value))
	}
	return nil
}

func soundName(holder registry.Holder[registry.SoundEvent, core.CustomSound]) string {
	if holder.Direct == nil {
		return ShortName(holder.Reference.String())
	}
	return customSoundDebug(*holder.Direct)
}

func customSoundDebug(sound core.CustomSound) string {
	rangeText := "None"
	if sound.Range != nil {
		rangeText = "Some(" + rustFloatDebug(float64(*sound.Range), 32) + ")"
	}
	return "CustomSound { sound_id: " + sound.SoundID.String() + ", range: " + rangeText + " }"
}

func rustFloatDebug(value float64, bitSize int) string {
	switch {
	case math.IsNaN(value):
		return "NaN"
	case math.IsInf(value, 1):
		return "inf"
	case math.IsInf(value, -1):
		return "-inf"
	case value == 0:
		if math.Signbit(value) {
			return "-0.0"
		}
		return "0.0"
	}
	magnitude := math.Abs(value)
	if magnitude >= 1e-4 && magnitude < 1e16 {
		text := strconv.FormatFloat(value, 'f', -1, bitSize)
		if !strings.Contains(text, ".") {
			text += ".0"
		}
		return text
	}
	mantissa, exponentText, _ := strings.Cut(strconv.FormatFloat(value, 'e', -1, bitSize), "e")
	exponent, _ := strconv.Atoi(exponentText)
	return mantissa + "e" + strconv.Itoa(exponent)
}

func dialogJSON(holder common.DataHolder[data.Dialog, *nbt.Compound]) *jsonv.Object {
	if holder.Direct == nil {
		return jsonv.Obj("registry", fmt.Sprintf("Dialog { id: %d }", uint32(holder.Reference)))
	}
	return jsonv.Obj("data", NBTJSON(*holder.Direct))
}

func idName(name fmt.Stringer) string {
	return ShortName(name.String())
}

func advancementsJSON(p *game.ClientboundUpdateAdvancements) *jsonv.Object {
	added := make([]jsonv.Value, len(p.Added))
	for index, positioned := range p.Added {
		holder := positioned.Advancement
		var parent, title, description, icon, frame jsonv.Value
		if holder.Value.ParentID != nil {
			parent = idName(*holder.Value.ParentID)
		}
		hidden := false
		if display := holder.Value.Display; display != nil {
			title = TextOf(display.Title)
			description = TextOf(display.Description)
			icon = idName(display.Icon.Kind)
			frame = strings.ToLower(enumName(frameTypeNames, int(display.Frame)))
			hidden = display.Hidden
		}
		requirements := make([]jsonv.Value, len(holder.Value.Requirements))
		for group, names := range holder.Value.Requirements {
			requirements[group] = jsonStrings(names)
		}
		added[index] = jsonv.Obj(
			"id", idName(holder.ID),
			"parent", parent,
			"title", title,
			"description", description,
			"icon", icon,
			"frame", frame,
			"hidden", hidden,
			"requirements", requirements,
		)
	}
	removed := make([]jsonv.Value, len(p.Removed))
	for index, id := range p.Removed {
		removed[index] = idName(id)
	}
	progress := jsonv.NewObject()
	for _, entry := range p.Progress {
		dates := map[string]*uint64{}
		for _, criterion := range entry.Value {
			dates[criterion.Key] = criterion.Value.Date
		}
		// azalea keeps an advancement's criteria in a HashMap, whose order is random: sorted here.
		names := make([]string, 0, len(dates))
		for name := range dates {
			names = append(names, name)
		}
		slices.Sort(names)
		criteria := jsonv.NewObject()
		for _, name := range names {
			var date jsonv.Value
			if dates[name] != nil {
				date = jsonv.Uint(*dates[name])
			}
			criteria.Set(name, date)
		}
		progress.Set(idName(entry.Key), criteria)
	}
	return jsonv.Obj("reset", p.ShouldReset, "added", added, "removed", removed, "progress", progress)
}

type awardedStat struct {
	kind  string
	key   string
	value int32
}

func statKindAndKey(stat game.Stat) (string, string) {
	switch typed := stat.(type) {
	case game.StatMined:
		return "mined", idName(typed.Value)
	case game.StatCrafted:
		return "crafted", idName(typed.Value)
	case game.StatUsed:
		return "used", idName(typed.Value)
	case game.StatBroken:
		return "broken", idName(typed.Value)
	case game.StatPickedUp:
		return "picked_up", idName(typed.Value)
	case game.StatDropped:
		return "dropped", idName(typed.Value)
	case game.StatKilled:
		return "killed", idName(typed.Value)
	case game.StatKilledBy:
		return "killed_by", idName(typed.Value)
	case game.StatCustom:
		return "custom", idName(typed.Value)
	}
	return "", ""
}

func statsJSON(p *game.ClientboundAwardStats) *jsonv.Object {
	var awarded []awardedStat
	for _, entry := range p.Stats {
		kind, key := statKindAndKey(entry.Key)
		// azalea reads the stats into a HashMap: a stat sent twice keeps its last value.
		at := slices.IndexFunc(awarded, func(stat awardedStat) bool { return stat.kind == kind && stat.key == key })
		if at >= 0 {
			awarded[at].value = entry.Value
			continue
		}
		awarded = append(awarded, awardedStat{kind: kind, key: key, value: entry.Value})
	}
	slices.SortStableFunc(awarded, func(a, b awardedStat) int {
		if order := strings.Compare(a.kind, b.kind); order != 0 {
			return order
		}
		return strings.Compare(a.key, b.key)
	})
	stats := make([]jsonv.Value, len(awarded))
	for index, stat := range awarded {
		stats[index] = jsonv.Obj("type", stat.kind, "key", stat.key, "value", i32JSON(stat.value))
	}
	return jsonv.Obj("stats", stats)
}

func itemCostJSON(cost game.ItemCost) *jsonv.Object {
	return jsonv.Obj("item", idName(cost.Item), "count", i32JSON(cost.Count))
}

func merchantOffersJSON(p *game.ClientboundMerchantOffers) *jsonv.Object {
	offers := make([]jsonv.Value, len(p.Offers))
	for index, offer := range p.Offers {
		var costB, result jsonv.Value
		if offer.CostB != nil {
			costB = itemCostJSON(*offer.CostB)
		}
		if offer.Result.IsPresent() {
			result = jsonv.Obj("item", idName(offer.Result.Kind), "count", i32JSON(offer.Result.Count))
		}
		offers[index] = jsonv.Obj(
			"costA", itemCostJSON(offer.BaseCostA),
			"costB", costB,
			"result", result,
			"outOfStock", offer.OutOfStock,
			"uses", i32JSON(offer.Uses),
			"maxUses", i32JSON(offer.MaxUses),
			"xp", i32JSON(offer.XP),
			"specialPriceDiff", i32JSON(offer.SpecialPriceDiff),
			"priceMultiplier", f32JSON(offer.PriceMultiplier),
			"demand", i32JSON(offer.Demand),
		)
	}
	return jsonv.Obj(
		"id", i32JSON(p.ContainerID),
		"offers", offers,
		"level", u32JSON(p.VillagerLevel),
		"xp", u32JSON(p.VillagerXP),
		"showProgress", p.ShowProgress,
		"canRestock", p.CanRestock,
	)
}

func optionalNumber[T any](value *T, number func(T) jsonv.Number) jsonv.Value {
	if value == nil {
		return nil
	}
	return number(*value)
}

func numberBounds[T any](kind string, bounds game.BrigadierNumber[T], number func(T) jsonv.Number) *jsonv.Object {
	return jsonv.Obj("parser", kind, "min", optionalNumber(bounds.Min, number), "max", optionalNumber(bounds.Max, number))
}

func parserJSON(parser game.BrigadierParser) *jsonv.Object {
	switch typed := parser.(type) {
	case game.BrigadierParserBool:
		return jsonv.Obj("parser", "brigadier:bool")
	case game.BrigadierParserInteger:
		return numberBounds("brigadier:integer", typed.Value, i32JSON)
	case game.BrigadierParserLong:
		return numberBounds("brigadier:long", typed.Value, func(value int64) jsonv.Number { return jsonv.Int(value) })
	case game.BrigadierParserFloat:
		return numberBounds("brigadier:float", typed.Value, f32JSON)
	case game.BrigadierParserDouble:
		return numberBounds("brigadier:double", typed.Value, jsonv.Float)
	case game.BrigadierParserString:
		kind := "single_word"
		switch typed.Value {
		case game.BrigadierStringQuotablePhrase:
			kind = "quotable_phrase"
		case game.BrigadierStringGreedyPhrase:
			kind = "greedy_phrase"
		}
		return jsonv.Obj("parser", "brigadier:string", "stringKind", kind)
	case game.BrigadierParserEntity:
		return jsonv.Obj("parser", "minecraft:entity")
	case game.BrigadierParserGameProfile:
		return jsonv.Obj("parser", "minecraft:game_profile")
	}
	return jsonv.Obj("parser", "minecraft:"+toSnake(parserVariantName(parser)))
}

func toSnake(name string) string {
	var out strings.Builder
	for index, character := range name {
		if character >= 'A' && character <= 'Z' && index > 0 {
			out.WriteByte('_')
		}
		if character >= 'A' && character <= 'Z' {
			character += 'a' - 'A'
		}
		out.WriteRune(character)
	}
	return out.String()
}

func commandsJSON(p *game.ClientboundCommands) *jsonv.Object {
	entries := make([]jsonv.Value, len(p.Entries))
	for index, node := range p.Entries {
		var entry *jsonv.Object
		switch nodeType := node.NodeType.(type) {
		case game.NodeTypeLiteral:
			entry = jsonv.Obj("nodeType", "literal", "name", nodeType.Name)
		case game.NodeTypeArgument:
			entry = parserJSON(nodeType.Parser)
			entry.Set("nodeType", "argument")
			entry.Set("name", nodeType.Name)
			var suggestions jsonv.Value
			if nodeType.SuggestionsType != nil {
				suggestions = nodeType.SuggestionsType.String()
			}
			entry.Set("suggestionsType", suggestions)
		default:
			entry = jsonv.Obj("nodeType", "root")
		}
		entry.Set("isExecutable", node.IsExecutable)
		children := make([]jsonv.Value, len(node.Children))
		for child, id := range node.Children {
			children[child] = u32JSON(id)
		}
		entry.Set("children", children)
		entry.Set("redirectNode", optionalNumber(node.RedirectNode, u32JSON))
		entries[index] = entry
	}
	return jsonv.Obj("entries", entries, "rootIndex", u32JSON(p.RootIndex))
}

func enumName(names []string, index int) string {
	if index < 0 || index >= len(names) {
		return strconv.Itoa(index)
	}
	return names[index]
}

func animationActionName(action game.AnimationAction) string {
	return enumName(animationActionNames, int(action))
}

func bossBarColorName(color game.BossBarColor) string {
	return strings.ToLower(enumName(bossBarColorNames, int(color)))
}

var animationActionNames = []string{"SwingMainHand", "Hurt", "WakeUp", "SwingOffHand", "CriticalHit", "MagicCriticalHit"}

var bossBarColorNames = []string{"Pink", "Blue", "Red", "Green", "Yellow", "Purple", "White"}

var displaySlotNames = []string{
	"List", "Sidebar", "BelowName", "TeamBlack", "TeamDarkBlue", "TeamDarkGreen", "TeamDarkAqua", "TeamDarkRed",
	"TeamDarkPurple", "TeamGold", "TeamGray", "TeamDarkGray", "TeamBlue", "TeamGreen", "TeamAqua", "TeamRed",
	"TeamLightPurple", "TeamYellow", "TeamWhite",
}

var eventTypeNames = []string{
	"NoRespawnBlockAvailable", "StartRaining", "StopRaining", "ChangeGameMode", "WinGame", "DemoEvent",
	"ArrowHitPlayer", "RainLevelChange", "ThunderLevelChange", "PufferFishSting", "GuardianElderEffect",
	"ImmediateRespawn", "LimitedCrafting", "WaitForLevelChunks",
}

var frameTypeNames = []string{"Task", "Challenge", "Goal"}

var chatFormattingNames = []string{
	"Black", "DarkBlue", "DarkGreen", "DarkAqua", "DarkRed", "DarkPurple", "Gold", "Gray", "DarkGray", "Blue",
	"Green", "Aqua", "Red", "LightPurple", "Yellow", "White", "Obfuscated", "Strikethrough", "Bold", "Underline",
	"Italic", "Reset",
}

// parserVariantName is the parser's variant as azalea names it: its type without BrigadierParser.
func parserVariantName(parser game.BrigadierParser) string {
	switch parser.(type) {
	case nil:
		return "Unknown"
	case game.BrigadierParserUUID:
		return "Uuid"
	}
	return strings.TrimPrefix(reflect.TypeOf(parser).Name(), "BrigadierParser")
}
