package js

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/v8"
)

func importError(t *testing.T, host *Host, specifier string) string {
	t.Helper()
	_, err := host.Call(0, "__azaleajs_import", jsonv.Obj("specifier", specifier), 10*time.Second)
	if err == nil {
		t.Fatalf("%s imported", specifier)
	}
	return err.Error()
}

func expectLines(t *testing.T, got string, want ...string) {
	t.Helper()
	lines := strings.Split(got, "\n")
	if len(lines) < len(want) {
		t.Errorf("got %q, want lines starting %q", got, want)
		return
	}
	for index, prefix := range want {
		if !strings.HasPrefix(lines[index], prefix) {
			t.Errorf("line %d: got %q, want it to start %q (all: %q)", index, lines[index], prefix, got)
		}
	}
}

// A script's error names its file and line as the Rust build's did: the message, then the stack from the frame that
// threw (`    at <function> (<file>:<line>:<column>)`). The columns are the engine's (QuickJS and quickjs-ng count
// them differently); file, line and message are the same.
func TestErrorsNameTheirFileAndLine(t *testing.T) {
	dir := normalizePath(t.TempDir())
	writeFile(t, filepath.Join(dir, "throws.js"), "// one\nexport function boom() {\n  throw new Error('kaboom');\n}\nboom();\n")
	writeFile(t, filepath.Join(dir, "bad.js"), "export const x = ;\n")
	writeFile(t, filepath.Join(dir, "imports.js"), "import './nothing.js';\n")
	writeFile(t, filepath.Join(dir, "typed.ts"),
		"const x: number = 1;\nexport function f(): void {\n  throw new TypeError('typed ' + x);\n}\nf();\n")
	host := startTestHost(t, newFakeEngine(), 1, nil, dir)
	throws := filepath.Join(dir, "throws.js")
	expectLines(t, importError(t, host, throws), "kaboom", "    at boom ("+throws+":3:", "    at <anonymous> ("+throws+":5:")
	bad := filepath.Join(dir, "bad.js")
	got := importError(t, host, bad)
	expectLines(t, got, got[:strings.IndexByte(got, '\n')], "    at "+bad+":1:")
	if !strings.Contains(strings.ToLower(got), "unexpected token") {
		t.Errorf("a syntax error reads %q", got)
	}
	typed := filepath.Join(dir, "typed.ts")
	expectLines(t, importError(t, host, typed), "typed 1", "    at f ("+typed+":3:")
	imports := filepath.Join(dir, "imports.js")
	missing := joinPath(dir, "./nothing.js")
	message := "Error resolving module './nothing.js' from '" + imports + "': no module `./nothing.js` (looked for " +
		missing + ")"
	// QuickJS (and quickjs-ng, as rquickjs used it) formats a thrown message in a 256-byte buffer.
	if len(message) > 255 && v8.Load() != nil {
		message = message[:255]
	}
	if got, want := importError(t, host, imports), "ReferenceError: "+message; got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if got, want := importError(t, host, "azaleajs:nope"),
		"ReferenceError: Error resolving module 'azaleajs:nope' from 'azaleajs:runtime': no bundled module `azaleajs:nope`"; got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// A failing native throws an Error whose stack starts at the script that called it, as rquickjs's did.
func TestANativeFailureIsAnErrorFromItsCaller(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	_, err := evalOn(host, 0, "const { native } = await import('azaleajs:runtime');\nnative.op(99, 'jump', '{}');",
		10*time.Second)
	if err == nil {
		t.Fatal("no error")
	}
	expectLines(t, err.Error(), "bot 99 is not connected (op jump)", "    at <anonymous> (<input>:5:")
	result := mustEval(t, host, 0, "const { native } = await import('azaleajs:runtime'); try { native.op(99, 'jump', '{}'); } "+
		"catch (error) { return [error instanceof Error, error.name, error.message]; }")
	jsonEqual(t, result, `[true,"Error","bot 99 is not connected (op jump)"]`, "the thrown value")
	if _, err := evalOn(host, 0, "throw 'a string';", 10*time.Second); err == nil || err.Error() != "a string" {
		t.Error(err)
	}
}

// A job's unhandled error is printed with its stack, and the runtime carries on.
func TestAnUnhandledRejectionDoesNotStopTheRuntime(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	mustEval(t, host, 0, "Promise.reject(new Error('nobody listens')); return null;")
	jsonEqual(t, mustEval(t, host, 0, "return 'still here';"), `"still here"`, "after")
}
