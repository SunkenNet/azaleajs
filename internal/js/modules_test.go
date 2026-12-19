package js

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBundledNames(t *testing.T) {
	if path, ok := BundledPath("azaleajs:player"); !ok || path != "azaleajs/player" {
		t.Error(path, ok)
	}
	if path, ok := BundledPath("azaleajs:archetypes/miner"); !ok || path != "archetypes/miner" {
		t.Error(path, ok)
	}
	if name, ok := Alias("node:fs"); !ok || name != "azaleajs:fs" {
		t.Error(name, ok)
	}
	if _, ok := Alias("mineflayer"); ok {
		t.Error("there is no mineflayer layer: scripts use azaleajs:client")
	}
	if _, _, ok := BundledSource("azaleajs/runtime"); !ok {
		t.Error("the runtime module is bundled")
	}
}

func TestAReloadIsTheSameFileUnderANewName(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "domain.ts"), []byte("export const x: number = 1;"), 0o644); err != nil {
		t.Fatal(err)
	}
	resolver := ScriptResolver{Dirs: NewScriptDirs(nil), Cwd: dir}
	file, err := resolver.ResolveName("", "./domain.ts")
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := resolver.ResolveName("", file+"?reload=3")
	if err != nil || reloaded != file+"?reload=3" {
		t.Fatal(reloaded, err)
	}
	first, err := ModuleSource(file)
	if err != nil {
		t.Fatal(err)
	}
	second, err := ModuleSource(reloaded)
	if err != nil || first != second {
		t.Error(second, err)
	}
	if beside, err := resolver.ResolveName(reloaded, "./domain.ts"); err != nil || beside != file {
		t.Error("a relative import from the reloaded module resolves beside it:", beside, err)
	}
}

func TestOverridesComeFirst(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "archetypes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "archetypes/idler.js"), []byte("export default 1;"), 0o644); err != nil {
		t.Fatal(err)
	}
	resolver := ScriptResolver{Dirs: NewScriptDirs([]string{dir}), Cwd: dir}
	resolved, err := resolver.ResolveName("", "azaleajs:archetypes/idler")
	if err != nil || !strings.HasSuffix(filepath.ToSlash(resolved), "archetypes/idler.js") {
		t.Error(resolved, err)
	}
	if bundled, err := resolver.ResolveName("", "azaleajs:archetypes/wanderer"); err != nil ||
		bundled != "azaleajs:archetypes/wanderer" {
		t.Error(bundled, err)
	}
	_, err = resolver.ResolveName("", "left-pad")
	want := "cannot import `left-pad`: only `azaleajs:` modules, `events`, `fs`, `path` and file paths can be imported"
	if err == nil || err.Error() != want {
		t.Error(err)
	}
}

// The resolver's other refusals, word for word as the Rust build words them.
func TestResolveErrors(t *testing.T) {
	dir := t.TempDir()
	resolver := ScriptResolver{Dirs: NewScriptDirs(nil), Cwd: dir}
	if _, err := resolver.ResolveName("", "azaleajs:nothing-here"); err == nil ||
		err.Error() != "no bundled module `azaleajs:nothing-here`" {
		t.Error(err)
	}
	_, err := resolver.ResolveName("", "./missing")
	want := "no module `./missing` (looked for " + dir + string(filepath.Separator) + "./missing)"
	if filepath.Separator == '/' && (err == nil || err.Error() != want) {
		t.Error(err)
	}
	if _, err := ModuleSource(filepath.Join(dir, "gone.js")); err == nil ||
		!strings.HasPrefix(err.Error(), "could not read "+filepath.Join(dir, "gone.js")+": ") {
		t.Error(err)
	}
}

func TestBundledFolders(t *testing.T) {
	archetypes := BundledFolder("archetypes")
	if len(archetypes) == 0 {
		t.Fatal("no bundled archetypes")
	}
	for index, script := range archetypes {
		if index > 0 && archetypes[index-1].Path >= script.Path {
			t.Error("sorted", script.Path)
		}
		if script.Source == "" {
			t.Error("empty", script.Path)
		}
	}
}
