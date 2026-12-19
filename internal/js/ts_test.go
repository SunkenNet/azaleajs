package js

import (
	"strings"
	"testing"
)

func TestStripsTypesAndKeepsCode(t *testing.T) {
	source := `
            interface Point { x: number; y: number }
            type Name = string;
            export function add(a: number, b: number): number { return a + b; }
            export class Bot<T> { private name: Name; constructor(name: Name) { this.name = name; } hello(): string { return ` + "`hi ${this.name}`" + `; } }
            enum Mode { Idle, Busy }
            export const mode: Mode = Mode.Busy;
            const p = { x: 1, y: 2 } as Point;
            export default p.x satisfies number;
        `
	out, err := StripTypes("test.ts", source)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "interface") || strings.Contains(out, ": number") {
		t.Error(out)
	}
	if !strings.Contains(out, "function add(a, b)") || !strings.Contains(out, "Mode") {
		t.Error(out)
	}
}

func TestTypeOnlyImportsAreDropped(t *testing.T) {
	source := "import type { Blackboard } from 'azaleajs:goap';\nexport function f(bb: Blackboard): number { return bb.fact('x'); }\n"
	out, err := StripTypes("script.ts", source)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "azaleajs:goap") {
		t.Error(out)
	}
}

func TestReportsSyntaxErrors(t *testing.T) {
	_, err := StripTypes("bad.ts", "export const = ;")
	if err == nil {
		t.Fatal("parsed")
	}
	if !strings.HasPrefix(err.Error(), "bad.ts: TypeScript did not parse:\nbad.ts:1:") {
		t.Error(err)
	}
}
