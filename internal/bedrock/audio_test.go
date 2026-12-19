package bedrock

import (
	"bytes"
	"encoding/binary"
	"math"
	"os/exec"
	"strings"
	"testing"
)

// toneWAV is a sine at amplitude 0.9 with the given PCM layout.
func toneWAV(hz, secs float64, rate, bits, channels int) []byte {
	frames := int(secs * float64(rate))
	var data bytes.Buffer
	for i := range frames {
		x := .9 * math.Sin(2*math.Pi*hz*float64(i)/float64(rate))
		for range channels {
			switch bits {
			case 8:
				data.WriteByte(byte(128 + x*127))
			case 16:
				binary.Write(&data, binary.LittleEndian, int16(x*32767))
			case 24:
				v := int32(x * 8388607)
				data.Write([]byte{byte(v), byte(v >> 8), byte(v >> 16)})
			case 32:
				binary.Write(&data, binary.LittleEndian, math.Float32bits(float32(x)))
			}
		}
	}
	format := uint16(1)
	if bits == 32 {
		format = 3
	}
	var b bytes.Buffer
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(36+data.Len()))
	b.WriteString("WAVEfmt ")
	for _, field := range []any{uint32(16), format, uint16(channels), uint32(rate), uint32(rate * bits / 8 * channels), uint16(bits / 8 * channels), uint16(bits)} {
		binary.Write(&b, binary.LittleEndian, field)
	}
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(data.Len()))
	b.Write(data.Bytes())
	return b.Bytes()
}

// dominantHz counts zero crossings, enough for a pure tone.
func dominantHz(samples []float32) float64 {
	crossings := 0
	for i := 1; i < len(samples); i++ {
		if (samples[i-1] < 0) != (samples[i] < 0) {
			crossings++
		}
	}
	return float64(crossings) / 2 / (float64(len(samples)) / mixRate)
}

func TestDecodeWAVLayouts(t *testing.T) {
	for _, c := range []struct{ rate, bits, channels int }{{44100, 16, 1}, {22050, 16, 2}, {11025, 8, 1}, {48000, 24, 2}, {32000, 32, 1}} {
		samples, err := decodeWAV(toneWAV(500, .5, c.rate, c.bits, c.channels))
		if err != nil {
			t.Fatal(c, err)
		}
		if n := len(samples); n < mixRate/2-2 || n > mixRate/2+2 {
			t.Fatal(c, "resampled length", n)
		}
		peak := 0.0
		for _, x := range samples {
			peak = max(peak, math.Abs(float64(x)))
		}
		if hz := dominantHz(samples); math.Abs(hz-500) > 10 || peak < .85 || peak > .92 {
			t.Fatal(c, "tone", hz, peak)
		}
	}
	good := toneWAV(500, .1, 8000, 16, 1)
	for name, b := range map[string][]byte{
		"not riff":  []byte("OggS...."),
		"no data":   good[:36],
		"bad bits":  append(append([]byte{}, good[:34]...), append([]byte{12, 0}, good[36:]...)...),
		"too long":  toneWAV(1, maxSoundSecs+1, 1000, 8, 1),
		"no fmt":    append([]byte("RIFF\x00\x00\x00\x00WAVE"), good[36:]...),
		"truncated": good[:10],
	} {
		if _, err := decodeWAV(b); err == nil {
			t.Error(name, "accepted")
		}
	}
}

func TestMixerPitchGainAndClip(t *testing.T) {
	flat := make([]float32, tickSamples*2+1)
	for i := range flat {
		flat[i] = .5
	}
	var m mixer
	m.record = true
	m.play("a", flat, 1, 1)
	if out := m.tick(); out[0] != .5 || m.peak != .5 || len(m.voices) != 1 {
		t.Fatal("first tick", out[0], m.peak, len(m.voices))
	}
	m.tick()
	if len(m.voices) != 0 || len(m.capture) != 2*tickSamples {
		t.Fatal("voice should end after two ticks", len(m.voices), len(m.capture))
	}
	m.play("fast", flat, 2, 1)
	m.tick()
	if len(m.voices) != 0 {
		t.Fatal("doubled pitch should finish in one tick")
	}
	for range 3 {
		m.play("loud", flat, 1, 1)
	}
	if out := m.tick(); out[0] != 1 || m.peak != 1 {
		t.Fatal("mix should clip", out[0])
	}
	m = mixer{}
	for i := range maxVoices + 5 {
		m.play(strings.Repeat("v", i+1), flat, 1, .1)
	}
	if len(m.voices) != maxVoices || m.played != maxVoices+5 || m.voices[0].name != strings.Repeat("v", 6) {
		t.Fatal("oldest voices should make room", len(m.voices), m.played)
	}
	if m.play("silent", flat, 1, 0) || m.play("empty", nil, 1, 1) {
		t.Fatal("inaudible sounds should not start")
	}
	if falloff(1, 2, 16) != 1 || falloff(16, 2, 16) != 0 || falloff(9, 2, 16) != .5 {
		t.Fatal("falloff")
	}
}

func TestEncodeWAVRoundTrip(t *testing.T) {
	in, err := decodeWAV(toneWAV(300, .2, mixRate, 16, 1))
	if err != nil {
		t.Fatal(err)
	}
	out, err := decodeWAV(encodeWAV(in))
	if err != nil || len(out) != len(in) || math.Abs(float64(out[100]-in[100])) > 1e-3 {
		t.Fatal("round trip", err, len(out), len(in))
	}
}

func TestSoundsFollowPacksAndDistance(t *testing.T) {
	defs := `{"sound_definitions":{"x.near":{"max_distance":4,"sounds":["sounds/tone"]},"x.bad":{"min_distance":5,"max_distance":2,"sounds":["sounds/tone"]}}}`
	top := map[string][]byte{"sounds/tone.wav": toneWAV(800, .2, 22050, 16, 1)}
	base := map[string][]byte{"sounds/sound_definitions.json": []byte(defs), "sounds/tone.wav": toneWAV(200, .2, 22050, 16, 1), "sounds/bank.fsb": []byte("FSB5")}
	a := loadAssets([]layer{{name: "top", files: top}, {name: "base", files: base}})
	if len(a.problems) != 1 || !strings.Contains(a.problems[0], "min_distance") {
		t.Fatal("bad distances should be reported", a.problems)
	}
	samples, err := a.soundPCM("sounds/tone")
	if err != nil || math.Abs(dominantHz(samples)-800) > 15 {
		t.Fatal("the higher pack's file should play", err, dominantHz(samples))
	}
	if _, err := a.soundPCM("sounds/bank"); err == nil || !strings.Contains(err.Error(), "FSB") {
		t.Fatal("FSB banks are not decoded", err)
	}
	if _, err := a.soundPCM("sounds/none"); err == nil {
		t.Fatal("missing sound decoded")
	}
	d := a.sounds["x.near"]
	if d.maxDist != 4 || falloff(5, d.minDist, d.maxDist) != 0 {
		t.Fatal("max_distance", d)
	}
}

func TestOggThroughFFmpeg(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	var ogg bytes.Buffer
	cmd := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=600:duration=0.3", "-c:a", "libvorbis", "-f", "ogg", "pipe:1")
	cmd.Stdout = &ogg
	if err := cmd.Run(); err != nil {
		t.Skip("ffmpeg cannot encode vorbis here: ", err)
	}
	a := loadAssets([]layer{{name: "p", files: map[string][]byte{"sounds/s.ogg": ogg.Bytes(), "sounds/s.wav": toneWAV(100, .1, 8000, 8, 1)}}})
	samples, err := a.soundPCM("sounds/s")
	if err != nil {
		t.Fatal(err)
	}
	if hz := dominantHz(samples); math.Abs(hz-600) > 15 || len(samples) < mixRate/4 {
		t.Fatal("ogg should win over wav in the same pack and decode", hz, len(samples))
	}
	if _, err := decodeWithFFmpeg([]byte("not ogg")); err == nil {
		t.Fatal("garbage decoded")
	}
}
