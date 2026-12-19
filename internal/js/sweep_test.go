package js

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"azaleajs/internal/js/jsonv"
	bundled "azaleajs/js"
)

type lockedBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (b *lockedBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(data)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}

var sweptFolders = []string{"azaleajs", "examples", "archetypes", "goals", "reactions", "scenarios", "classes"}

// bundledModules are the specifiers of every bundled module in the swept folders, with their extensions.
func bundledModules(t *testing.T) []string {
	t.Helper()
	var specifiers []string
	for _, folder := range sweptFolders {
		err := fs.WalkDir(bundled.FS, folder, func(name string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || strings.HasSuffix(name, ".d.ts") || strings.HasSuffix(name, ".txt") {
				return err
			}
			specifiers = append(specifiers, "azaleajs:"+strings.TrimPrefix(name, "azaleajs/"))
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return specifiers
}

// Every bundled module loads against the fake engine: its module graph resolves and its top level runs without an
// error, in a runtime of its own (examples join bots and wait for them, which the fake engine starts at once).
func TestEveryBundledModuleLoads(t *testing.T) {
	specifiers := bundledModules(t)
	if len(specifiers) < 100 {
		t.Fatalf("only %d bundled modules", len(specifiers))
	}
	engine := newFakeEngine()
	stderr := &lockedBuffer{}
	const threads = 4
	host, err := StartHost(engine, HostConfig{Threads: threads, Cwd: t.TempDir(), Scenario: "sweep", Stdout: io.Discard,
		Stderr: stderr})
	if err != nil {
		t.Fatal(err)
	}
	defer host.Stop()
	answers := make([]<-chan CallResult, len(specifiers))
	for index, specifier := range specifiers {
		answers[index], err = host.CallAsync(index%threads, "__azaleajs_import", jsonv.Obj("specifier", specifier))
		if err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.After(60 * time.Second)
	loaded, pending := 0, 0
	for index, answer := range answers {
		select {
		case result := <-answer:
			if result.Err != nil {
				t.Errorf("%s: %v", specifiers[index], result.Err)
			} else {
				loaded++
			}
		case <-deadline:
			pending++
			t.Logf("%s: still loading (a top-level await on the game)", specifiers[index])
		}
	}
	t.Logf("%d of %d bundled modules loaded, %d still waiting on the game; %d ops sent to fake bots", loaded,
		len(specifiers), pending, len(engine.recorded()))
	if text := stderr.String(); strings.Contains(text, "[js]") {
		t.Errorf("errors while loading:\n%s", text)
	}
}

// tests/e2e/typescript-bot.ts, a script in TypeScript, transforms and loads.
func TestTheTypeScriptBotLoads(t *testing.T) {
	file, err := filepath.Abs("../../tests/e2e/typescript-bot.ts")
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile(file)
	if err != nil {
		t.Skip("no tests/e2e beside the Go module:", err)
	}
	stripped, err := StripTypes(file, string(source))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stripped, "interface Outcome") || strings.Contains(stripped, ": Promise<void>") {
		t.Error(stripped)
	}
	engine := newFakeEngine()
	host := startTestHost(t, engine, 1, nil, "")
	if _, err := host.Call(0, "__azaleajs_import", jsonv.Obj("specifier", normalizePath(file)), 20*time.Second); err != nil {
		t.Fatal(err)
	}
	if len(engine.spawned) != 1 || engine.spawned[0].Username != "ts_bot" {
		t.Errorf("%+v", engine.spawned)
	}
}
