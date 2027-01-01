package bedrock

import (
	"os"
	"path/filepath"
	"testing"

	"azaleajs/internal/bedrock/jsonui"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// uiSession is a player whose copy of the game's pack has these files, and whose
// server sent the others.
func uiSession(t testing.TB, vanilla map[string]string, pack map[string][]byte) (*session, *[]packet.Packet) {
	t.Helper()
	dir := t.TempDir()
	vanilla["blocks.json"] = "{}"
	for name, data := range vanilla {
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	v, err := openVanilla(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, sent := plainsSession(t, nil, nil)
	var layers []layer
	if pack != nil {
		layers = append(layers, layer{name: "server", files: pack})
	}
	s.usePacks(loadAssetsOver(v, layers))
	return s, sent
}

// outlineOf lists what shows on a screen.
func outlineOf(o *openScreen) string {
	out := ""
	o.All(func(c *jsonui.Control) { out += c.Path() + "\n" })
	return out
}
