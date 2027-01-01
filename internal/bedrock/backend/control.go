package backend

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"time"

	"azaleajs/internal/bedrock"
	"azaleajs/internal/js/jsonv"
)

// The player's control endpoint, in process: the same request and reply JSON
// over a channel into the player's event loop instead of a socket into a child process. Only the session goroutine
// uses it.

type endpoint interface {
	call(request jsonv.Value) (jsonv.Value, error)
	screenshot(args jsonv.Value) (jsonv.Value, error)
	close()
}

const (
	replyTimeout = 30 * time.Second
	quitTimeout  = time.Second
	quitWait     = 4 * time.Second
)

func cache() (string, error) {
	root, ok := os.LookupEnv("XDG_CACHE_HOME")
	if !ok {
		home, found := os.LookupEnv("HOME")
		if !found {
			home, found = os.LookupEnv("USERPROFILE")
		}
		if !found {
			return "", errors.New("set XDG_CACHE_HOME or HOME for Bedrock")
		}
		root = filepath.Join(home, ".cache")
	}
	return filepath.Join(root, "azaleajs", "bedrock"), nil
}

type control struct {
	calls   chan bedrock.Call
	ended   chan struct{}
	err     error
	profile string
}

// launch starts the player's event loop; it connects in the background and answers `state` with the Connecting
// screen until it is in the world.
func launch(address, name, assets string) (*control, error) {
	root, err := cache()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	profile, err := os.MkdirTemp(root, "bot-")
	if err != nil {
		return nil, err
	}
	c := &control{calls: make(chan bedrock.Call), ended: make(chan struct{}), profile: profile}
	go func() {
		c.err = bedrock.Play(address, name, assets, c.calls)
		close(c.ended)
	}()
	return c, nil
}

func (c *control) call(request jsonv.Value) (jsonv.Value, error) {
	value, err := c.exchange(request, replyTimeout)
	if err != nil {
		return nil, fmt.Errorf("Bedrock control: %w", err)
	}
	return value, nil
}

func (c *control) exchange(request jsonv.Value, timeout time.Duration) (jsonv.Value, error) {
	reply := make(chan bedrock.Reply, 1)
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case c.calls <- bedrock.Call{Request: []byte(jsonv.Marshal(request)), Reply: reply}:
	case <-c.ended:
		return nil, c.closed()
	case <-timer.C:
		return nil, errors.New("Bedrock control timed out")
	}
	select {
	case answer := <-reply:
		return decode(answer)
	case <-c.ended:
		select {
		case answer := <-reply:
			return decode(answer)
		default:
			return nil, c.closed()
		}
	case <-timer.C:
		return nil, errors.New("Bedrock control timed out")
	}
}

func decode(answer bedrock.Reply) (jsonv.Value, error) {
	if answer.Failed {
		return nil, fmt.Errorf("Bedrock: %s", jsonv.Marshal(answer.Error))
	}
	return jsonv.Parse(string(answer.Result))
}

func (c *control) closed() error {
	if c.err != nil {
		return fmt.Errorf("Bedrock exited: %w", c.err)
	}
	return errors.New("Bedrock control channel closed")
}

// close asks the player to quit and waits a little for it, then closes its requests, which ends its loop whatever
// it was doing.
func (c *control) close() {
	if _, err := c.exchange(jsonv.Obj("cmd", "quit"), quitTimeout); err == nil {
		select {
		case <-c.ended:
		case <-time.After(quitWait):
		}
	}
	close(c.calls)
	os.RemoveAll(c.profile)
}

func (c *control) screenshot(args jsonv.Value) (jsonv.Value, error) {
	raw := filepath.Join(c.profile, "frame.png")
	shot, err := c.call(jsonv.Obj("cmd", "screenshot", "path", raw, "trace", jsonv.Get(args, "trace") == true,
		"overlay", jsonv.Get(args, "overlay") != false))
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(raw)
	if err != nil {
		return nil, err
	}
	frame, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	bounds := frame.Bounds()
	width := clampSize(jsonv.Get(args, "width"), bounds.Dx(), 1920)
	height := clampSize(jsonv.Get(args, "height"), bounds.Dy(), 1080)
	encoded := data
	if width != bounds.Dx() || height != bounds.Dy() {
		var out bytes.Buffer
		if err := png.Encode(&out, resizeTriangle(frame, width, height)); err != nil {
			return nil, err
		}
		encoded = out.Bytes()
	}
	var path jsonv.Value
	if target, ok := jsonv.AsString(jsonv.Get(args, "path")); ok {
		if extension(target) != "png" {
			return nil, errors.New("expected a .png path")
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(target, encoded, 0o644); err != nil {
			return nil, err
		}
		path = target
	}
	return jsonv.Obj("png", base64.StdEncoding.EncodeToString(encoded), "width", jsonv.Int(int64(width)),
		"height", jsonv.Int(int64(height)), "path", path, "textured", true, "renderer", "bedrock",
		"actors", jsonv.Get(shot, "actors")), nil
}

func clampSize(value jsonv.Value, fallback, limit int) int {
	size := uint64(fallback)
	if requested, ok := jsonv.AsU64(value); ok {
		size = requested
	}
	return int(min(max(size, 16), uint64(limit)))
}

// extension is Path::extension: what follows the file name's last dot, unless the name starts with its only dot.
func extension(path string) string {
	name := filepath.Base(path)
	dot := -1
	for index := len(name) - 1; index > 0; index-- {
		if name[index] == '.' {
			dot = index
			break
		}
	}
	if dot < 0 || name == ".." {
		return ""
	}
	return name[dot+1:]
}

// resizeTriangle is image 0.25's resize_exact with FilterType::Triangle: a vertical then a horizontal pass of a
// triangle kernel widened by the scale when shrinking, in f32, rounded to the nearest 8-bit value.
func resizeTriangle(source image.Image, width, height int) *image.NRGBA {
	bounds := source.Bounds()
	sourceWidth, sourceHeight := bounds.Dx(), bounds.Dy()
	pixels := make([][4]float32, sourceWidth*sourceHeight)
	for y := range sourceHeight {
		for x := range sourceWidth {
			c := color.NRGBAModel.Convert(source.At(bounds.Min.X+x, bounds.Min.Y+y)).(color.NRGBA)
			pixels[y*sourceWidth+x] = [4]float32{float32(c.R), float32(c.G), float32(c.B), float32(c.A)}
		}
	}
	vertical := make([][4]float32, sourceWidth*height)
	for outY := range height {
		left, weights := triangleWeights(outY, sourceHeight, height)
		for x := range sourceWidth {
			var sum [4]float32
			for index, weight := range weights {
				pixel := pixels[(left+index)*sourceWidth+x]
				for channel := range 4 {
					sum[channel] += float32(pixel[channel] * weight)
				}
			}
			vertical[outY*sourceWidth+x] = sum
		}
	}
	out := image.NewNRGBA(image.Rect(0, 0, width, height))
	for outX := range width {
		left, weights := triangleWeights(outX, sourceWidth, width)
		for y := range height {
			var sum [4]float32
			for index, weight := range weights {
				pixel := vertical[y*sourceWidth+left+index]
				for channel := range 4 {
					sum[channel] += float32(pixel[channel] * weight)
				}
			}
			offset := out.PixOffset(outX, y)
			for channel := range 4 {
				out.Pix[offset+channel] = uint8(math.Round(float64(min(max(sum[channel], 0), 255))))
			}
		}
	}
	return out
}

func triangleWeights(out, from, to int) (int, []float32) {
	ratio := float32(from) / float32(to)
	scale := max(ratio, 1)
	support := scale
	center := (float32(out) + 0.5) * ratio
	left := int(min(max(int64(math.Floor(float64(center-support))), 0), int64(from)-1))
	right := int(min(max(int64(math.Ceil(float64(center+support))), int64(left)+1), int64(from)))
	center -= 0.5
	weights := make([]float32, 0, right-left)
	var sum float32
	for i := left; i < right; i++ {
		x := float32(math.Abs(float64((float32(i) - center) / scale)))
		weight := float32(0)
		if x < 1 {
			weight = 1 - x
		}
		weights = append(weights, weight)
		sum += weight
	}
	for index := range weights {
		weights[index] /= sum
	}
	return left, weights
}
