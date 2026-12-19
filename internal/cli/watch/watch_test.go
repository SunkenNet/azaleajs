package watch

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestALookFindsNewChangedAndRemovedScripts(t *testing.T) {
	folder := t.TempDir()
	if err := os.MkdirAll(filepath.Join(folder, "archetypes"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.ts", "export class A {}")
	write("types.d.ts", "")
	write("notes.txt", "")
	before := Scan([]string{folder})
	if len(before) != 1 {
		t.Fatalf("%v", before)
	}
	write("archetypes/b.js", "export {}")
	if err := os.Remove(filepath.Join(folder, "a.ts")); err != nil {
		t.Fatal(err)
	}
	after := Scan([]string{folder})
	changes := Diff(before, after)
	if !reflect.DeepEqual(changes.Changed, []string{filepath.Join(folder, "archetypes", "b.js")}) {
		t.Fatalf("changed %v", changes.Changed)
	}
	if !reflect.DeepEqual(changes.Removed, []string{filepath.Join(folder, "a.ts")}) {
		t.Fatalf("removed %v", changes.Removed)
	}
	if !Diff(after, after).Empty() {
		t.Fatal("no change expected")
	}
	if got := AppliedLine(changes, 3); got != "scripts: 1 changed, 1 removed; applied to 3 GOAP brain(s)" {
		t.Fatal(got)
	}
}
