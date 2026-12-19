// Package watch reloads scripts: a scripts folder is watched (polled every 500 ms), and when a script in it changes,
// appears or goes, the GOAP domain is loaded again into every running GOAP brain (azaleajs:goap's
// `__azaleajs_reloadScripts`): its scripted goals, actions, sensors and controllers are replaced, and the brain plans
// afresh with them.
package watch

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
)

const Poll = 500 * time.Millisecond

// A scripts folder has archetypes/, scenarios/ and azaleajs/<module> below it.
const depth = 4

type Changes struct {
	Changed []string
	Removed []string
}

func (c Changes) Empty() bool {
	return len(c.Changed) == 0 && len(c.Removed) == 0
}

func isScript(path string) bool {
	name := filepath.Base(path)
	if strings.HasSuffix(name, ".d.ts") {
		return false
	}
	for _, extension := range []string{".ts", ".mts", ".js", ".mjs"} {
		if strings.HasSuffix(name, extension) {
			return true
		}
	}
	return false
}

func scanInto(folder string, depth int, out map[string]time.Time) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return
	}
	for _, entry := range entries {
		path := filepath.Join(folder, entry.Name())
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if info.IsDir() {
			if depth > 0 {
				scanInto(path, depth-1, out)
			}
		} else if isScript(path) {
			out[path] = info.ModTime()
		}
	}
}

func Scan(folders []string) map[string]time.Time {
	out := map[string]time.Time{}
	for _, folder := range folders {
		scanInto(folder, depth, out)
	}
	return out
}

func Diff(before, after map[string]time.Time) Changes {
	var changes Changes
	for path, at := range after {
		if was, ok := before[path]; !ok || !was.Equal(at) {
			changes.Changed = append(changes.Changed, path)
		}
	}
	for path := range before {
		if _, ok := after[path]; !ok {
			changes.Removed = append(changes.Removed, path)
		}
	}
	sort.Strings(changes.Changed)
	sort.Strings(changes.Removed)
	return changes
}

type Watcher struct {
	stop chan struct{}
	done chan struct{}
	once sync.Once
}

func (w *Watcher) Stop() {
	if w == nil {
		return
	}
	w.once.Do(func() { close(w.stop) })
	<-w.done
}

func Watch(folders []string, onChange func(Changes)) *Watcher {
	w := &Watcher{stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(w.done)
		known := Scan(folders)
		ticker := time.NewTicker(Poll)
		defer ticker.Stop()
		for {
			select {
			case <-w.stop:
				return
			case <-ticker.C:
			}
			now := Scan(folders)
			changes := Diff(known, now)
			known = now
			if !changes.Empty() {
				onChange(changes)
			}
		}
	}()
	return w
}

func ReloadInto(host *js.Host, changes Changes) (uint64, error) {
	argument := jsonv.Obj("changed", jsonv.From(changes.Changed), "removed", jsonv.From(changes.Removed))
	var updated uint64
	for index := range host.Runtimes {
		if _, err := host.Call(index, "__azaleajs_import", jsonv.Obj("specifier", "azaleajs:goap"), 30*time.Second); err != nil {
			return 0, err
		}
		answer, err := host.Call(index, "__azaleajs_reloadScripts", jsonv.Clone(argument), 60*time.Second)
		if err != nil {
			return 0, err
		}
		count, _ := jsonv.AsU64(jsonv.Get(answer, "updated"))
		updated += count
	}
	return updated, nil
}

func AppliedLine(changes Changes, brains uint64) string {
	return fmt.Sprintf("scripts: %d changed, %d removed; applied to %d GOAP brain(s)", len(changes.Changed),
		len(changes.Removed), brains)
}
