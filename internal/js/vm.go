package js

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"azaleajs/internal/v8"
)

// scriptEngine is what runs the scripts of one runtime: V8 (v8.go) where this build has it, else QuickJS (quickjs.go).
// It is used by one goroutine at a time.
type scriptEngine interface {
	close()
	// evalScript runs global code; its file is `<eval>`.
	evalScript(source string) error
	// evalModule runs module code and the jobs it queued until its promise settles.
	evalModule(source string) error
	// runJobs runs the promise jobs until there are none; a job's error is reported.
	runJobs(report func(string))
	// call calls `globalThis[name](args...)`. A json.RawMessage argument arrives parsed.
	call(name string, args ...any) error
	// native makes fn `globalThis[name]`. It gets int, float64, string, bool, nil, undefinedValue or objectValue.
	native(name string, fn func(args []any) any) error
}

type (
	undefinedValue = v8.Undefined
	// objectValue is an object a script passed to a native, as JSON.
	objectValue = v8.Object
)

// vm is a script engine with the natives' failures.
type vm struct {
	scriptEngine
	failure string
}

// moduleLoader resolves and loads modules for one runtime. Its errors are thrown as rquickjs threw them, a
// ReferenceError "Error resolving module '<name>' from '<base>': <message>" or "Error loading module '<name>':
// <message>".
type moduleLoader struct {
	resolve func(base, name string) (string, error)
	load    func(name string) (string, error)
}

// newVM starts V8 if this build has it, else QuickJS. AZALEAJS_ENGINE (`v8` or `quickjs`) insists on one. A V8 that is
// there and does not start is an error: QuickJS would run the same scripts, but several times slower.
func newVM(loader *moduleLoader) (*vm, error) {
	start := newQuickJS
	switch wanted := os.Getenv("AZALEAJS_ENGINE"); wanted {
	case "quickjs":
	case "", "v8":
		if wanted == "" && !v8.Included() {
			break
		}
		if err := v8.Load(); err != nil {
			return nil, fmt.Errorf("%w (AZALEAJS_ENGINE=quickjs does without it)", err)
		}
		start = newV8
	default:
		return nil, fmt.Errorf("AZALEAJS_ENGINE is v8 or quickjs, not %q", wanted)
	}
	engine, err := start(loader)
	if err != nil {
		return nil, err
	}
	return &vm{scriptEngine: engine}, nil
}

// failureMark is what a native returns to have its JavaScript wrapper throw `new Error(<the failure>)`; modernc's
// own host-function errors are TypeErrors, rquickjs threw Errors.
const failureMark = "\x00azaleajs:failure\x00"

func (m *vm) fail(message string) any {
	m.failure = message
	return failureMark
}

// rawJSON passes JSON text to JavaScript as the value it describes.
func rawJSON(text string) json.RawMessage {
	return json.RawMessage(text)
}

// nativePrelude builds `__azaleajs` from the registered natives: a native that can fail is wrapped so that its failure
// is thrown as `new Error(message)` whose stack starts at the caller, as rquickjs's was.
//
// A custom native is a function expression of `raw` (the Go function), `mark` and `raise`.
func nativePrelude(natives []nativeFunction) string {
	var out strings.Builder
	out.WriteString("globalThis.__azaleajs = (() => {\n")
	out.WriteString("const mark = " + jsString(failureMark) + ";\n")
	out.WriteString("const failure = globalThis['__azaleajs$failure'];\n")
	out.WriteString("const native = {};\n")
	out.WriteString("const raise = () => { const error = new Error(failure()); const stack = error.stack; " +
		"const first = stack.indexOf('\\n'); error.stack = first < 0 ? '' : stack.slice(stack.indexOf('\\n', first + 1) + 1); throw error; };\n")
	for _, native := range natives {
		raw := "globalThis[" + jsString("__azaleajs$"+native.name) + "]"
		key := "native[" + jsString(native.name) + "]"
		switch {
		case native.wrapper != "":
			out.WriteString("{ const raw = " + raw + "; " + key + " = " + native.wrapper + "; }\n")
		case native.fails:
			out.WriteString("{ const raw = " + raw + "; " + key +
				" = function (...args) { const result = raw(...args); if (result === mark) { raise(); } return result; }; }\n")
		default:
			out.WriteString(key + " = " + raw + ";\n")
		}
	}
	out.WriteString("delete globalThis['__azaleajs$failure'];\n")
	for _, native := range natives {
		out.WriteString("delete globalThis[" + jsString("__azaleajs$"+native.name) + "];\n")
	}
	out.WriteString("return native;\n})();\n")
	return out.String()
}

type nativeFunction struct {
	name    string
	fn      func(args []any) any
	fails   bool
	wrapper string
}

// register installs the natives as `globalThis.__azaleajs`.
func (m *vm) register(natives []nativeFunction, values map[string]any) error {
	if err := m.native("__azaleajs$failure", func([]any) any { return m.failure }); err != nil {
		return err
	}
	for _, native := range natives {
		if err := m.native("__azaleajs$"+native.name, native.fn); err != nil {
			return err
		}
	}
	source := nativePrelude(natives)
	for name, value := range values {
		encoded, err := json.Marshal(value)
		if err != nil {
			return err
		}
		source += "globalThis.__azaleajs[" + jsString(name) + "] = " + string(encoded) + ";\n"
	}
	return m.evalScript(source)
}

func jsString(text string) string {
	encoded, _ := json.Marshal(text)
	return string(encoded)
}
