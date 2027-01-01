package bedrock

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Sounds are mixed in software, one block of samples per game tick, so a
// replay mixes the same stream as the live session.
const (
	mixRate       = 44100
	tickSamples   = mixRate / 20
	maxSoundSecs  = 30
	maxVoices     = 32
	defaultMaxDst = 16.0
)

type voice struct {
	name    string
	samples []float32
	pos     float64
	step    float64
	gain    float64
	paused  bool
	stopped bool
	done    bool
	// quiet voices keep their place even when nobody can hear them.
	quiet bool
}

type mixer struct {
	voices  []*voice
	played  int
	peak    float64
	capture []float32
	record  bool
}

// play starts a voice. Pitch resamples, as the game raises a sound's pitch
// by playing it faster.
func (m *mixer) play(name string, samples []float32, pitch, gain float64) bool {
	if len(samples) == 0 || gain <= 0 || pitch <= 0 {
		return false
	}
	if len(m.voices) == maxVoices {
		m.voices = m.voices[1:]
	}
	m.voices = append(m.voices, &voice{name: name, samples: samples, step: pitch, gain: gain})
	m.played++
	return true
}

// start adds a voice that its owner steers from tick to tick.
func (m *mixer) start(name string, samples []float32, pitch float64) *voice {
	v := &voice{name: name, samples: samples, step: pitch, quiet: true}
	if len(samples) < 2 || pitch <= 0 {
		v.done = true
		return v
	}
	if len(m.voices) == maxVoices {
		m.voices[0].done = true
		m.voices = m.voices[1:]
	}
	m.voices = append(m.voices, v)
	m.played++
	return v
}

func (m *mixer) silence() {
	for _, v := range m.voices {
		v.stopped = true
	}
}

func (m *mixer) tick() []float32 {
	out := make([]float32, tickSamples)
	live := m.voices[:0]
	for _, v := range m.voices {
		if v.stopped {
			v.done = true
			continue
		}
		if v.paused {
			live = append(live, v)
			continue
		}
		for i := range out {
			k := int(v.pos)
			if k+1 >= len(v.samples) {
				v.pos = float64(len(v.samples))
				break
			}
			f := float32(v.pos - float64(k))
			out[i] += float32(v.gain) * (v.samples[k]*(1-f) + v.samples[k+1]*f)
			v.pos += v.step
		}
		if int(v.pos)+1 < len(v.samples) {
			live = append(live, v)
		} else {
			v.done = true
		}
	}
	m.voices = live
	m.peak = 0
	for i, x := range out {
		out[i] = max(-1, min(1, x))
		m.peak = max(m.peak, math.Abs(float64(out[i])))
	}
	if m.record {
		m.capture = append(m.capture, out...)
	}
	return out
}

func (m *mixer) state() object {
	names := make([]string, len(m.voices))
	for i, v := range m.voices {
		names[i] = v.name
	}
	return object{"playing": names, "played": m.played, "peak": round3(m.peak)}
}

func falloff(d, minDist, maxDist float64) float64 {
	if d <= minDist {
		return 1
	}
	if d >= maxDist {
		return 0
	}
	return 1 - (d-minDist)/(maxDist-minDist)
}

// Within one pack the game prefers ogg, then fsb, then wav.
var soundExts = []string{".ogg", ".fsb", ".wav"}

func (a *assets) soundPCM(name string) ([]float32, error) {
	if a.pcm == nil {
		a.pcm = map[string]pcmResult{}
	}
	key := strings.ToLower(name)
	if r, ok := a.pcm[key]; ok {
		return r.samples, r.err
	}
	file, ok := a.packFile(key, soundExts...)
	var samples []float32
	var err error
	switch {
	case !ok:
		err = fmt.Errorf("no pack provides %s", name)
	case strings.HasSuffix(file, ".wav"):
		samples, err = decodeWAV(a.files[file])
	case strings.HasSuffix(file, ".ogg"):
		samples, err = decodeWithFFmpeg(a.files[file])
	default:
		err = fmt.Errorf("%s: FSB sound banks are not decoded", file)
	}
	if err != nil {
		err = fmt.Errorf("sound %s: %w", name, err)
	}
	a.pcm[key] = pcmResult{samples, err}
	return samples, err
}

type pcmResult struct {
	samples []float32
	err     error
}

// decodeWAV reads PCM (8, 16, 24 or 32 bit) or float WAV, downmixes to mono
// and resamples to the mix rate.
func decodeWAV(b []byte) ([]float32, error) {
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, errors.New("not a RIFF WAVE file")
	}
	var format, channels, bits int
	var rate int
	var data []byte
	for p := 12; p+8 <= len(b); {
		id, size := string(b[p:p+4]), int(binary.LittleEndian.Uint32(b[p+4:]))
		body := b[p+8:]
		if size > len(body) {
			size = len(body)
		}
		switch id {
		case "fmt ":
			if size < 16 {
				return nil, errors.New("short fmt chunk")
			}
			format = int(binary.LittleEndian.Uint16(body))
			channels = int(binary.LittleEndian.Uint16(body[2:]))
			rate = int(binary.LittleEndian.Uint32(body[4:]))
			bits = int(binary.LittleEndian.Uint16(body[14:]))
			if format == 0xfffe && size >= 26 {
				format = int(binary.LittleEndian.Uint16(body[24:]))
			}
		case "data":
			data = body[:size]
		}
		p += 8 + size + size&1
	}
	if channels < 1 || channels > 8 || rate < 1000 || rate > 192000 {
		return nil, fmt.Errorf("unsupported layout: %d channels at %d Hz", channels, rate)
	}
	if format != 1 && !(format == 3 && bits == 32) || bits%8 != 0 || bits < 8 || bits > 32 {
		return nil, fmt.Errorf("unsupported encoding %d at %d bits", format, bits)
	}
	if data == nil {
		return nil, errors.New("no data chunk")
	}
	width := bits / 8 * channels
	frames := len(data) / width
	if frames > rate*maxSoundSecs {
		return nil, fmt.Errorf("longer than %d seconds", maxSoundSecs)
	}
	mono := make([]float32, frames)
	for i := range frames {
		var sum float64
		for c := range channels {
			s := data[i*width+c*bits/8:]
			switch {
			case format == 3:
				sum += float64(math.Float32frombits(binary.LittleEndian.Uint32(s)))
			case bits == 8:
				sum += (float64(s[0]) - 128) / 128
			case bits == 16:
				sum += float64(int16(binary.LittleEndian.Uint16(s))) / 32768
			case bits == 24:
				sum += float64(int32(uint32(s[0])<<8|uint32(s[1])<<16|uint32(s[2])<<24)>>8) / 8388608
			default:
				sum += float64(int32(binary.LittleEndian.Uint32(s))) / 2147483648
			}
		}
		mono[i] = float32(sum / float64(channels))
	}
	return resample(mono, rate), nil
}

func resample(in []float32, rate int) []float32 {
	if rate == mixRate || len(in) < 2 {
		return in
	}
	n := int(int64(len(in)) * mixRate / int64(rate))
	out := make([]float32, n)
	ratio := float64(rate) / mixRate
	for i := range out {
		x := float64(i) * ratio
		k := min(int(x), len(in)-2)
		f := float32(x - float64(k))
		out[i] = in[k]*(1-f) + in[k+1]*f
	}
	return out
}

// Ogg Vorbis has no decoder in the standard library; recordings already
// need ffmpeg, so sounds use it too.
func decodeWithFFmpeg(b []byte) ([]float32, error) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return nil, errors.New("decoding ogg needs ffmpeg on PATH")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffmpeg", "-loglevel", "error", "-i", "pipe:0", "-t", fmt.Sprint(maxSoundSecs), "-f", "f32le", "-ac", "1", "-ar", fmt.Sprint(mixRate), "pipe:1")
	cmd.Stdin = bytes.NewReader(b)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg: %v %s", err, strings.TrimSpace(stderr.String()))
	}
	raw := out.Bytes()
	samples := make([]float32, len(raw)/4)
	for i := range samples {
		samples[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:]))
	}
	return samples, nil
}

func encodeWAV(samples []float32) []byte {
	var b bytes.Buffer
	size := len(samples) * 2
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(36+size))
	b.WriteString("WAVEfmt ")
	for _, field := range []any{uint32(16), uint16(1), uint16(1), uint32(mixRate), uint32(mixRate * 2), uint16(2), uint16(16)} {
		binary.Write(&b, binary.LittleEndian, field)
	}
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(size))
	for _, x := range samples {
		binary.Write(&b, binary.LittleEndian, int16(max(-1, min(1, x))*32767))
	}
	return b.Bytes()
}

// muxAudio adds the mixed sound track to a finished video recording.
func muxAudio(path string, samples []float32) error {
	wav := path + ".audio.wav"
	if err := os.WriteFile(wav, encodeWAV(samples), 0o644); err != nil {
		return err
	}
	defer os.Remove(wav)
	dot := strings.LastIndex(path, ".")
	if dot < 0 {
		dot = len(path)
	}
	tmp := path[:dot] + ".mux" + path[dot:]
	cmd := exec.Command("ffmpeg", "-loglevel", "error", "-y", "-i", path, "-i", wav, "-c:v", "copy", "-c:a", "aac", "-map", "0:v", "-map", "1:a", tmp)
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}
