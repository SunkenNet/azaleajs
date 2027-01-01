package bedrock

import (
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// A sound that the server started. It is mixed when a pack of the server has a
// file for it that can be decoded, and kept in the state in any case.
type sound struct {
	name     string
	file     string
	at       vec
	volume   float64
	pitch    float64
	loops    int32
	played   int32
	handle   *uint64
	actor    uint64
	anywhere bool
	start    uint64
	skip     float64
	paused   bool
	length   float64
	voice    *voice
	samples  []float32
	def      *soundDefinition
	gain     float64
	fade     *soundFade
	problem  string
	source   string
}

type soundFade struct {
	from, to float64
	started  uint64
	seconds  float64
}

const (
	maxSounds   = 256
	recentCount = 32
)

type soundState struct {
	active []*sound
	recent []object
	heard  map[string]int
	rng    *rand.Rand
}

func (s *session) remember(name, source string, at vec, more object) {
	x := &s.sounds
	if x.heard == nil {
		x.heard = map[string]int{}
	}
	if x.heard[name] > 0 || len(x.heard) < 4096 {
		x.heard[name]++
	}
	row := object{"name": name, "source": source, "position": at, "tick": s.tick}
	for k, v := range more {
		row[k] = v
	}
	if len(x.recent) == recentCount {
		x.recent = x.recent[1:]
	}
	x.recent = append(slices.Clip(x.recent), row)
}

// playAt plays a sound of a pack, as an effect or an event of the game asks.
func (s *session) playAt(name string, at vec, volume, pitch float64) {
	s.startSound(&sound{name: clip(name, 512), at: at, volume: volume, pitch: pitch, loops: -1, source: "client"})
}

func (s *session) startSound(x *sound) {
	x.volume, x.pitch = max(0, min(100, finite(x.volume))), max(.01, min(16, finite(x.pitch)))
	x.start = max(x.start, s.tick)
	if x.skip > 0 || x.start > s.tick {
		// The offset counts from when the sound starts.
		x.skip = max(0, x.skip)
	}
	if s.sounds.rng == nil {
		s.sounds.rng = rand.New(rand.NewPCG(7, 11))
	}
	if s.assets != nil {
		x.def = s.assets.sounds[strings.ToLower(x.name)]
	}
	switch {
	case x.def == nil:
		x.problem = "in no sound_definitions.json of the server's packs"
	default:
		f, ok := x.def.pick(s.sounds.rng)
		if !ok {
			x.problem = "the definition has no sounds"
			break
		}
		x.file = f.name
		samples, err := s.assets.soundPCM(f.name)
		if err != nil {
			x.problem = err.Error()
			s.problem("%v", err)
			break
		}
		x.samples, x.length = samples, float64(len(samples))/mixRate/(x.pitch*f.pitch)
		x.gain = f.volume
		x.pitch *= f.pitch
	}
	more := object{"volume": round3(x.volume), "pitch": round3(x.pitch), "played": x.samples != nil}
	if x.problem != "" {
		more["problem"] = x.problem
	}
	s.remember(x.name, x.source, x.at, more)
	if x.samples == nil && x.handle == nil && x.loops < 0 {
		return
	}
	if len(s.sounds.active) >= maxSounds {
		s.stopSound(s.sounds.active[0])
		s.sounds.active = s.sounds.active[1:]
	}
	s.sounds.active = append(s.sounds.active, x)
	s.tuneSound(x)
}

func (s *session) stopSound(x *sound) {
	if x.voice != nil {
		x.voice.stopped = true
	}
}

// tuneSound starts a sound when its time comes, and follows its place, volume
// and pitch. It reports false once the sound is over.
func (s *session) tuneSound(x *sound) bool {
	if s.tick < x.start {
		return true
	}
	if x.actor != 0 {
		if a := s.actorOrSelf(x.actor); a != nil {
			x.at = s.feetOf(a).Add(vec{0, a.Height / 2, 0})
		}
	}
	if f := x.fade; f != nil {
		t := 1.0
		if f.seconds > 0 {
			t = min(1, float64(s.tick-f.started)*tickSeconds/f.seconds)
		}
		x.volume = f.from + (f.to-f.from)*t
		if t >= 1 {
			x.fade = nil
		}
	}
	if x.samples == nil {
		// Its end is unknown, as the file is. It stays until the server stops it.
		return x.handle != nil || x.loops >= 0
	}
	if x.voice == nil || x.voice.done {
		if x.voice != nil {
			if x.loops < 0 || x.played > x.loops {
				return false
			}
		}
		x.voice = s.audio.start(x.name, x.samples, x.pitch)
		x.voice.pos = x.skip * mixRate * x.pitch
		x.skip = 0
		x.played++
	}
	gain := x.gain * x.volume
	if !x.anywhere {
		ear := s.pos
		if s.freeCamera != nil && s.rig.look.listener == protocol.AudioListenerCamera {
			ear = s.freeCamera.Position
		}
		// A louder sound also reaches farther.
		reach := x.def.maxDist * max(1, x.volume)
		gain = x.gain * min(1, x.volume) * falloff(float64(ear.Sub(x.at).Len()), x.def.minDist, max(reach, x.def.minDist+.001))
	}
	x.voice.gain, x.voice.step, x.voice.paused = gain, x.pitch, x.paused
	return true
}

func (s *session) stepSound() {
	kept := s.sounds.active[:0]
	for _, x := range s.sounds.active {
		if s.tuneSound(x) {
			kept = append(kept, x)
		}
	}
	clear(s.sounds.active[len(kept):])
	s.sounds.active = kept
}

func (s *session) playPacket(p *packet.PlaySound, source string) *sound {
	x := &sound{name: clip(p.SoundName, 512), at: finiteVec(p.Position), volume: float64(p.Volume), pitch: float64(p.Pitch), loops: p.LoopCount,
		anywhere: p.BypassListenerRangeCheck, source: source}
	if h, ok := p.Handle.Value(); ok {
		x.handle = &h
	}
	if v, ok := p.PlaybackPositionSeconds.Value(); ok {
		x.skip = max(0, min(3600, finite(float64(v))))
	}
	if v, ok := p.StartDelaySeconds.Value(); ok {
		x.start = s.tick + uint64(max(0, min(3600, finite(float64(v))))/tickSeconds)
	}
	if v, ok := p.AttachOptions.Value(); ok {
		x.actor = v.EntityRuntimeID
	}
	s.startSound(x)
	return x
}

func (s *session) receiveSound(pk packet.Packet) (bool, error) {
	switch p := pk.(type) {
	case *packet.PlaySound:
		s.playPacket(p, "PlaySound")
	case *packet.LevelSoundEvent:
		at := finiteVec(p.Position)
		if v, ok := p.FireAtPosition.Value(); ok {
			at = finiteVec(v)
		}
		s.eventSound(p, at)
	case *packet.StopSound:
		kept := s.sounds.active[:0]
		for _, x := range s.sounds.active {
			if p.StopAll || strings.EqualFold(x.name, p.SoundName) || p.StopMusicLegacy && x.def != nil && x.def.category == "music" {
				s.stopSound(x)
				continue
			}
			kept = append(kept, x)
		}
		s.sounds.active = kept
		if p.StopAll {
			s.audio.silence()
		}
		s.remember(clip(p.SoundName, 512), "StopSound", s.pos, object{"all": p.StopAll})
	case *packet.ClientboundUpdateSoundData:
		s.updateSound(p)
	case *packet.RecordStarted:
		s.note("RecordStarted", object{"position": p.Position, "handle": formatNumber(float64(p.Handle))})
	case *packet.ClientboundPlayAudioContent:
		x := s.playPacket(&p.Sound, "ClientboundPlayAudioContent")
		x.problem = "the audio is behind a signed link of an online service"
		s.note("ClientboundPlayAudioContent", object{"type": p.PlaybackType, "name": clip(p.Sound.SoundName, 512)})
	case *packet.ClientboundOnlineMusicPlaybackResponse:
		s.note("ClientboundOnlineMusicPlaybackResponse", object{"request": p.RequestID, "state": p.State})
	case *packet.ClientboundMusicPlaybackFailure:
		s.note("ClientboundMusicPlaybackFailure", object{"failures": len(p.Failures)})
	default:
		return false, nil
	}
	return true, nil
}

// eventSound plays a sound of the game by the name of its event. Which files
// that means is in sounds.json, by block, entity or alone.
func (s *session) eventSound(p *packet.LevelSoundEvent, at vec) {
	event := strings.ToLower(clip(p.SoundType, 256))
	x := &sound{at: at, volume: 1, pitch: 1, loops: -1, anywhere: p.DisableRelativeVolume, source: "LevelSoundEvent"}
	if s.assets != nil {
		if e, ok := s.assets.soundEvent(event, shortName(p.EntityType)); ok {
			x.name, x.volume, x.pitch = e.sound, e.volume, e.pitch
		}
	}
	if x.name == "" {
		s.remember(event, "LevelSoundEvent", at, object{"entity": clip(p.EntityType, 256), "data": p.ExtraData, "baby": p.BabyMob, "played": false,
			"problem": "the event is in no sounds.json of the server's packs"})
		return
	}
	s.startSound(x)
	s.sounds.recent[len(s.sounds.recent)-1]["event"] = event
}

func (s *session) updateSound(p *packet.ClientboundUpdateSoundData) {
	found := false
	kept := s.sounds.active[:0]
	for _, x := range s.sounds.active {
		if x.handle == nil || *x.handle != p.ServerSoundHandle {
			kept = append(kept, x)
			continue
		}
		found = true
		u := p.Update
		switch u.Type {
		case protocol.SoundDataUpdateStop:
			s.stopSound(x)
			continue
		case protocol.SoundDataUpdateSetVolume:
			x.volume, x.fade = max(0, min(100, finite(float64(u.Volume)))), nil
		case protocol.SoundDataUpdateSetPitch:
			x.pitch = max(.01, min(16, finite(float64(u.Pitch))))
		case protocol.SoundDataUpdateFade:
			x.fade = &soundFade{x.volume, max(0, min(100, finite(float64(u.TargetVolume)))), s.tick, max(0, min(3600, finite(float64(u.Duration))))}
		case protocol.SoundDataUpdateSeekTo:
			if x.voice != nil {
				x.voice.pos = max(0, min(1e9, finite(float64(u.Seconds))*mixRate))
			}
		case protocol.SoundDataUpdatePause, protocol.SoundDataUpdateResume:
			x.paused = u.Type == protocol.SoundDataUpdatePause
		}
		kept = append(kept, x)
	}
	s.sounds.active = kept
	names := []string{"stop", "set_volume", "set_pitch", "fade", "seek_to", "pause", "resume"}
	s.note("ClientboundUpdateSoundData", object{"handle": formatNumber(float64(p.ServerSoundHandle)), "update": named(names, int(p.Update.Type)), "known": found})
}

func (s *session) soundsState() object {
	active := []object{}
	for _, x := range s.sounds.active {
		row := object{"name": x.name, "position": x.at, "volume": round3(x.volume), "pitch": round3(x.pitch), "loops": x.loops, "paused": x.paused,
			"playing": x.voice != nil && !x.voice.done, "file": x.file, "source": x.source}
		if x.voice != nil {
			row["seconds"] = round3(x.voice.pos / mixRate)
			row["gain"] = round3(x.voice.gain)
		}
		if x.handle != nil {
			row["handle"] = formatNumber(float64(*x.handle))
		}
		if x.actor != 0 {
			row["actor"] = x.actor
		}
		if x.length > 0 {
			row["length"] = round3(x.length)
		}
		if x.problem != "" {
			row["problem"] = x.problem
		}
		active = append(active, row)
	}
	return object{"active": active, "recent": append([]object{}, s.sounds.recent...), "heard": s.sounds.heard}
}

type eventSound struct {
	sound         string
	volume, pitch float64
}

// soundEvent finds the sound of an event: an entity's own first.
func (a *assets) soundEvent(event, entity string) (eventSound, bool) {
	if e, ok := a.soundEvents["entity/"+entity+"/"+event]; ok && entity != "" {
		return e, true
	}
	e, ok := a.soundEvents["event/"+event]
	return e, ok
}

func middle(v any, fallback float64) float64 {
	switch x := v.(type) {
	case float64:
		return finite(x)
	case []any:
		if len(x) == 2 {
			a, okA := x[0].(float64)
			b, okB := x[1].(float64)
			if okA && okB {
				return finite((a + b) / 2)
			}
		}
	}
	return fallback
}

// parseSoundEvents reads sounds.json, which names the sound of each event.
func (a *assets) parseSoundEvents(data []byte) error {
	var doc struct {
		Individual struct {
			Events map[string]any
		} `json:"individual_event_sounds"`
		Entity struct {
			Defaults struct{ Events map[string]any }
			Entities map[string]struct {
				Events        map[string]any
				Volume, Pitch any
			}
		} `json:"entity_sounds"`
	}
	if err := decodeJSON(data, &doc); err != nil {
		return err
	}
	put := func(key string, v any, volume, pitch float64) {
		if len(a.soundEvents) >= 1<<16 {
			return
		}
		switch x := v.(type) {
		case string:
			if x != "" {
				a.soundEvents[strings.ToLower(key)] = eventSound{x, volume, pitch}
			}
		case map[string]any:
			if name, _ := x["sound"].(string); name != "" {
				a.soundEvents[strings.ToLower(key)] = eventSound{name, middle(x["volume"], volume), middle(x["pitch"], pitch)}
			}
		}
	}
	for name, v := range doc.Individual.Events {
		put("event/"+name, v, 1, 1)
	}
	for kind, e := range doc.Entity.Entities {
		for name, v := range e.Events {
			put("entity/"+shortName(kind)+"/"+name, v, middle(e.Volume, 1), middle(e.Pitch, 1))
		}
	}
	return nil
}
