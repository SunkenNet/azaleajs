package bedrock

import (
	"math"
	"strings"
	"testing"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func soundSession(t testing.TB) *session {
	s, _ := plainsSession(t, map[string][]byte{
		"sounds/sound_definitions.json": []byte(`{"format_version":"1.14.0","sound_definitions":{
			"test.tone":{"category":"ambient","max_distance":20,"sounds":["sounds/tone"]},"test.song":{"category":"music","sounds":["sounds/tone"]},"test.lost":{"sounds":["sounds/lost"]},
			"mob.test.say":{"sounds":["sounds/tone"]},"random.click":{"sounds":["sounds/tone"]}}}`),
		"sounds.json":     []byte(`{"individual_event_sounds":{"events":{"click":{"sound":"random.click","volume":0.5,"pitch":[0.8,1.2]}}},"entity_sounds":{"entities":{"test:mob":{"volume":0.7,"pitch":1,"events":{"ambient":"mob.test.say"}}}}}`),
		"sounds/tone.wav": toneWAV(440, 1, 22050, 16, 1)}, nil)
	return s
}

func TestSoundsWithHandlesLoopsAndUpdates(t *testing.T) {
	s := soundSession(t)
	for _, p := range s.assets.problems {
		if !strings.Contains(p, "lost") {
			t.Error(p)
		}
	}
	play := func(name string, more func(*packet.PlaySound)) {
		p := &packet.PlaySound{SoundName: name, Position: s.pos.Add(vec{3, 0, 0}), Volume: 1, Pitch: 1, LoopCount: -1}
		if more != nil {
			more(p)
		}
		receive(t, s, p)
	}
	handle := func(n uint64) func(*packet.PlaySound) {
		return func(p *packet.PlaySound) { p.Handle, p.LoopCount = some(n), 3 }
	}
	play("test.tone", nil)
	s.step()
	if s.audio.peak < .05 || len(s.audio.voices) != 1 {
		t.Error("the tone is heard", s.audio.state())
	}
	near := s.sounds.active[0].voice.gain
	for range 25 {
		s.step()
	}
	if len(s.sounds.active) != 0 {
		t.Error("a second later it is over")
	}
	play("test.tone", func(p *packet.PlaySound) { handle(7)(p); p.Position = s.pos.Add(vec{12, 0, 0}) })
	s.step()
	if g := s.sounds.active[0].voice.gain; g >= near || g <= 0 {
		t.Error("farther away is quieter", g, near)
	}
	for range 30 {
		s.step()
	}
	row := at(t, s.topic(t, "sounds"), "active", 0)
	if at(t, row, "handle") != "7" || at(t, row, "loops") != 3. || at(t, row, "playing") != true || s.sounds.active[0].played != 2 {
		t.Error("the second round", row)
	}
	update := func(u protocol.SoundDataUpdate) {
		receive(t, s, &packet.ClientboundUpdateSoundData{ServerSoundHandle: 7, Update: u})
		s.step()
	}
	update(protocol.SoundDataUpdate{Type: protocol.SoundDataUpdateSetPitch, Pitch: 2})
	if p := s.sounds.active[0].voice.step; p != 2 {
		t.Error("pitch", p)
	}
	update(protocol.SoundDataUpdate{Type: protocol.SoundDataUpdatePause})
	where := s.sounds.active[0].voice.pos
	s.step()
	if s.sounds.active[0].voice.pos != where {
		t.Error("paused")
	}
	update(protocol.SoundDataUpdate{Type: protocol.SoundDataUpdateResume})
	update(protocol.SoundDataUpdate{Type: protocol.SoundDataUpdateFade, TargetVolume: 0, Duration: .5})
	for range 4 {
		s.step()
	}
	if v := s.sounds.active[0].volume; math.Abs(v-.5) > .11 {
		t.Error("half way through the fade", v)
	}
	update(protocol.SoundDataUpdate{Type: protocol.SoundDataUpdateStop})
	if len(s.sounds.active) != 0 {
		t.Error("stopped by its handle")
	}
	play("test.song", handle(8))
	play("test.tone", handle(9))
	receive(t, s, &packet.StopSound{SoundName: "test.song"})
	if len(s.sounds.active) != 1 || s.sounds.active[0].name != "test.tone" {
		t.Error("stopped by its name")
	}
	receive(t, s, &packet.StopSound{StopAll: true})
	if len(s.sounds.active) != 0 {
		t.Error("all stopped")
	}
	// Sounds that cannot be played are in the state with the reason.
	play("test.unknown", nil)
	play("test.lost", nil)
	receive(t, s, &packet.LevelSoundEvent{SoundType: "click", Position: s.pos}, &packet.LevelSoundEvent{SoundType: "ambient", EntityType: "test:mob", Position: s.pos}, &packet.LevelSoundEvent{SoundType: "nothing", Position: s.pos})
	recent := at(t, s.topic(t, "sounds"), "recent").([]any)
	last := recent[len(recent)-5:]
	for i, want := range []struct {
		name   string
		played bool
	}{{"test.unknown", false}, {"test.lost", false}, {"random.click", true}, {"mob.test.say", true}, {"nothing", false}} {
		if at(t, last[i], "name") != want.name || at(t, last[i], "played") != want.played {
			t.Error(want, last[i])
		}
		if !want.played && at(t, last[i], "problem") == nil {
			t.Error("without a reason", last[i])
		}
	}
	if at(t, last[2], "event") != "click" || at(t, last[2], "volume") != .5 || at(t, last[3], "volume") != .7 {
		t.Error("the event's volume", last[2], last[3])
	}
	if at(t, s.topic(t, "sounds"), "heard", "test.tone") != 3. {
		t.Error("how often each was heard", at(t, s.topic(t, "sounds"), "heard"))
	}
}
