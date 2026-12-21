package js

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"unsafe"

	"modernc.org/libc"
	lib "modernc.org/libquickjs"
	"modernc.org/quickjs"
)

// vm is one QuickJS runtime and context (modernc.org/quickjs: QuickJS translated to Go, no cgo). It is used by one
// goroutine at a time.
type vm struct {
	q       *quickjs.VM
	global  quickjs.Value
	atoms   map[string]quickjs.Atom
	failure string
	loader  *moduleLoader
}

// moduleLoader resolves and loads modules for one runtime. Its errors are thrown as rquickjs threw them, a
// ReferenceError "Error resolving module '<name>' from '<base>': <message>" or "Error loading module '<name>':
// <message>".
type moduleLoader struct {
	resolve func(base, name string) (string, error)
	load    func(name string) (string, error)
}

func newVM(loader *moduleLoader) (*vm, error) {
	q, err := quickjs.NewVM()
	if err != nil {
		return nil, err
	}
	machine := &vm{q: q, atoms: map[string]quickjs.Atom{}, loader: loader}
	if err := installLoader(q, loader); err != nil {
		q.Close()
		return nil, err
	}
	machine.global = q.GlobalObject()
	if err := machine.evalScript(helpersSource + compatSource); err != nil {
		machine.close()
		return nil, err
	}
	return machine, nil
}

// compatSource adds what QuickJS-ng (the Rust build's engine) has built in and QuickJS does not, and scripts may use.
const compatSource = `(() => {
  const define = (target, name, value) => {
    if (!(name in target)) {
      Object.defineProperty(target, name, { value, writable: true, configurable: true, enumerable: false });
    }
  };
  const letters = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/';
  define(globalThis, 'btoa', function btoa(data) {
    const text = String(data);
    let out = '';
    for (let index = 0; index < text.length; index += 3) {
      const codes = [text.charCodeAt(index), text.charCodeAt(index + 1), text.charCodeAt(index + 2)];
      for (const code of codes) {
        if (code > 255) {
          throw new DOMExceptionLike('Invalid character', 'InvalidCharacterError');
        }
      }
      const [a, b, c] = codes;
      out += letters[a >> 2] + letters[((a & 3) << 4) | (b >> 4 || 0)];
      out += index + 1 < text.length ? letters[((b & 15) << 2) | (c >> 6 || 0)] : '=';
      out += index + 2 < text.length ? letters[c & 63] : '=';
    }
    return out;
  });
  define(globalThis, 'atob', function atob(data) {
    const text = String(data).replace(/[\t\n\f\r ]/g, '');
    if (text.length % 4 === 1 || /[^A-Za-z0-9+/=]/.test(text) || /=[^=]/.test(text)) {
      throw new DOMExceptionLike('Invalid character', 'InvalidCharacterError');
    }
    let out = '';
    let bits = 0;
    let count = 0;
    for (const char of text.replace(/=+$/, '')) {
      bits = (bits << 6) | letters.indexOf(char);
      count += 6;
      if (count >= 8) {
        count -= 8;
        out += String.fromCharCode((bits >> count) & 255);
      }
    }
    return out;
  });
  function DOMExceptionLike(message, name) {
    const error = new Error(message);
    error.name = name;
    return error;
  }
  define(Array, 'fromAsync', async function fromAsync(items, map, thisArg) {
    const out = [];
    let index = 0;
    const iterator = items[Symbol.asyncIterator] ? items : (items[Symbol.iterator] ? items : Array.from(items));
    for await (const item of iterator) {
      out.push(map ? await map.call(thisArg, item, index) : item);
      index++;
    }
    return out;
  });
  define(Error, 'captureStackTrace', function captureStackTrace(target) {
    const stack = new Error().stack;
    target.stack = stack.slice(stack.indexOf('\n') + 1);
  });
  // QuickJS 2026-06-04 gives BigInt.asUintN's result back as a negative number when its top bit is set
  // (asUintN(32, -1n) is -1n, not 4294967295n); the drifter's hashed homes depend on it.
  const unsigned = BigInt.asUintN;
  Object.defineProperty(BigInt, 'asUintN', {
    value: {
      asUintN(bits, bigint) {
        const result = unsigned(bits, bigint);
        return result < 0n ? result + (1n << BigInt(Math.trunc(Number(bits)))) : result;
      },
    }.asUintN,
    writable: true,
    configurable: true,
    enumerable: false,
  });
  // quickjs-ng's localeCompare answers -1, 0 or 1; QuickJS's the difference of the first unequal code points.
  const compare = String.prototype.localeCompare;
  Object.defineProperty(String.prototype, 'localeCompare', {
    value: {
      localeCompare(that) {
        return Math.sign(compare.apply(this, arguments));
      },
    }.localeCompare,
    writable: true,
    configurable: true,
    enumerable: false,
  });
})();
`

func (m *vm) close() {
	removeLoader(m.q)
	m.global.Free()
	m.q.Close()
}

func (m *vm) atom(name string) (quickjs.Atom, error) {
	if atom, ok := m.atoms[name]; ok {
		return atom, nil
	}
	atom, err := m.q.NewAtom(name)
	if err != nil {
		return atom, err
	}
	m.atoms[name] = atom
	return atom, nil
}

// failureMark is what a native returns to have its JavaScript wrapper throw `new Error(<the failure>)`; modernc's
// own host-function errors are TypeErrors, rquickjs threw Errors.
const failureMark = "\x00azaleajs:failure\x00"

func (m *vm) fail(message string) any {
	m.failure = message
	return failureMark
}

// evalScript runs global code; its file is `<eval>`.
func (m *vm) evalScript(source string) error {
	_, err := m.q.Eval(source, quickjs.EvalGlobal)
	return describeError(err)
}

// evalModule runs module code and the jobs it queued until its promise settles.
func (m *vm) evalModule(source string) error {
	promise, err := m.q.EvalValue(source, quickjs.EvalModule)
	if err != nil {
		return describeError(err)
	}
	defer promise.Free()
	var failure error
	settled := false
	chained, err := promise.Then(func(quickjs.Value) { settled = true }, func(reason quickjs.Value) {
		settled = true
		failure = errors.New(m.describeValue(reason))
	})
	if err != nil {
		return describeError(err)
	}
	chained.Free()
	for range 1000 {
		if settled {
			break
		}
		ran, _ := m.q.ExecutePendingJobs()
		if ran == 0 && !settled {
			break
		}
	}
	if !settled {
		return errors.New("the module did not finish")
	}
	return failure
}

// describeValue is how the Rust build described a thrown value: an Error's message and stack, anything else as JSON.
func (m *vm) describeValue(value quickjs.Value) string {
	err := quickjs.ErrorFromValue(value)
	if err.Name != "" {
		return describeError(err).Error()
	}
	if text, jsonErr := value.MarshalJSON(); jsonErr == nil && len(text) > 0 {
		return string(text)
	}
	return err.Error()
}

// describeError is the Rust build's describe(): an exception's message and stack, or the value as text.
func describeError(err error) error {
	if err == nil {
		return nil
	}
	var thrown *quickjs.Error
	if !errors.As(err, &thrown) {
		return err
	}
	if thrown.Name == "" {
		return errors.New(thrown.Error())
	}
	if thrown.Stack == "" {
		return errors.New(thrown.Message)
	}
	return errors.New(thrown.Message + "\n" + thrown.Stack)
}

// runJobs runs the promise jobs until there are none (at most 100,000 a turn); a job's error is printed.
func (m *vm) runJobs(report func(string)) {
	ran := 0
	for ran <= 100_000 {
		count, err := m.q.ExecutePendingJobs()
		if err != nil {
			var thrown *quickjs.Error
			message := err.Error()
			if errors.As(err, &thrown) && thrown.Stack != "" {
				message = thrown.Stack
			}
			report(message)
		}
		if count == 0 {
			return
		}
		ran += count
	}
}

// call calls `globalThis[name](args...)`. A json.RawMessage argument arrives parsed.
func (m *vm) call(name string, args ...any) error {
	atom, err := m.atom(name)
	if err != nil {
		return err
	}
	function, err := m.global.GetPropertyValue(atom)
	if err != nil {
		return describeError(err)
	}
	defer function.Free()
	// Call checks callability itself. Only cross back into JS for the detailed type on failure.
	_, err = function.Call(m.global, args...)
	if err != nil {
		if kind := m.typeOf(function); kind != "function" {
			return fmt.Errorf("Error converting from js '%s' into type 'function'", kind)
		}
	}
	return describeError(err)
}

// typeOf names a value's type as rquickjs's conversion errors did.
func (m *vm) typeOf(value quickjs.Value) string {
	if value.IsUndefined() {
		return "undefined"
	}
	atom, err := m.atom(typeNameHelper)
	if err != nil {
		return "object"
	}
	helper, err := m.global.GetPropertyValue(atom)
	if err != nil {
		return "object"
	}
	defer helper.Free()
	name, err := helper.Call(quickjs.UndefinedValue, value)
	if text, ok := name.(string); ok && err == nil {
		return text
	}
	return "object"
}

const typeNameHelper = "__azaleajs$typeName"

const helpersSource = `Object.defineProperty(globalThis, '` + typeNameHelper + `', { value: (value) => {
  switch (typeof value) {
    case 'undefined': return 'undefined';
    case 'boolean': return 'bool';
    case 'number': return Number.isInteger(value) && value >= -2147483648 && value <= 2147483647 ? 'int' : 'float';
    case 'string': return 'string';
    case 'function': return 'function';
    case 'symbol': return 'symbol';
    case 'bigint': return 'big_int';
  }
  return value === null ? 'null' : 'object';
} });
`

// rawJSON passes JSON text to JavaScript as the value it describes.
func rawJSON(text string) json.RawMessage {
	return json.RawMessage(text)
}

// The engine's runtime and the thread-local state of its C stack, read from modernc.org/quickjs's VM: the module
// loader must throw ReferenceErrors as the Rust build's did, which the package's own loader (TypeErrors with its
// own prefix) cannot. The fields are found by name, so a changed layout fails loudly at start (see TestLoaderHook).
type engineHandles struct {
	tls      *libc.TLS
	cRuntime uintptr
}

func handlesOf(q *quickjs.VM) (engineHandles, error) {
	machine := reflect.ValueOf(q).Elem()
	runtimeField := machine.FieldByName("runtime")
	if !runtimeField.IsValid() || runtimeField.Kind() != reflect.Pointer {
		return engineHandles{}, errors.New("modernc.org/quickjs: VM has no runtime field")
	}
	runtimePointer := *(*unsafe.Pointer)(unsafe.Pointer(runtimeField.UnsafeAddr()))
	runtime := reflect.NewAt(runtimeField.Type().Elem(), runtimePointer).Elem()
	cRuntime := runtime.FieldByName("cRuntime")
	tls := runtime.FieldByName("tls")
	if !cRuntime.IsValid() || cRuntime.Kind() != reflect.Uintptr || !tls.IsValid() ||
		tls.Type() != reflect.TypeFor[*libc.TLS]() {
		return engineHandles{}, errors.New("modernc.org/quickjs: the runtime's fields changed")
	}
	return engineHandles{
		tls:      *(**libc.TLS)(unsafe.Pointer(tls.UnsafeAddr())),
		cRuntime: *(*uintptr)(unsafe.Pointer(cRuntime.UnsafeAddr())),
	}, nil
}

var (
	loadersMu sync.Mutex
	loaders   = map[uintptr]*moduleLoader{}
	loaderOf  = map[*quickjs.VM]uintptr{}
)

func installLoader(q *quickjs.VM, loader *moduleLoader) error {
	handles, err := handlesOf(q)
	if err != nil {
		return err
	}
	loadersMu.Lock()
	loaders[handles.cRuntime] = loader
	loaderOf[q] = handles.cRuntime
	loadersMu.Unlock()
	lib.XJS_SetModuleLoaderFunc2(handles.tls, handles.cRuntime, cFunction(normalizeModule), cFunction(loadModule), 0,
		handles.cRuntime)
	return nil
}

func removeLoader(q *quickjs.VM) {
	loadersMu.Lock()
	defer loadersMu.Unlock()
	if runtime, ok := loaderOf[q]; ok {
		delete(loaders, runtime)
		delete(loaderOf, q)
	}
}

// cFunction is a Go function as the translated C code calls function pointers.
func cFunction(function any) uintptr {
	type iface [2]uintptr
	return (*iface)(unsafe.Pointer(&function))[1]
}

var percentS = []byte("%s\x00")

func throwReferenceError(tls *libc.TLS, ctx uintptr, message string) {
	text, err := libc.CString(message)
	if err != nil {
		return
	}
	defer libc.Xfree(tls, text)
	arguments := tls.Alloc(16)
	defer tls.Free(16)
	lib.XJS_ThrowReferenceError(tls, ctx, uintptr(unsafe.Pointer(&percentS[0])), libc.VaList(arguments+8, text))
}

func loaderFor(opaque uintptr) *moduleLoader {
	loadersMu.Lock()
	defer loadersMu.Unlock()
	return loaders[opaque]
}

// guarded runs Go code the engine called; a panic must not unwind through the engine's frames.
func guarded(work func() (string, error)) (result string, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("panic: %v", recovered)
		}
	}()
	return work()
}

func withMessage(prefix string, err error) string {
	if err.Error() == "" {
		return prefix
	}
	return prefix + ": " + err.Error()
}

func normalizeModule(tls *libc.TLS, ctx, baseName, moduleName, opaque uintptr) uintptr {
	loader := loaderFor(opaque)
	base := libc.GoString(baseName)
	name := libc.GoString(moduleName)
	if loader == nil {
		throwReferenceError(tls, ctx, fmt.Sprintf("Error resolving module '%s' from '%s'", name, base))
		return 0
	}
	resolved, err := guarded(func() (string, error) { return loader.resolve(base, name) })
	if err != nil {
		throwReferenceError(tls, ctx, withMessage(fmt.Sprintf("Error resolving module '%s' from '%s'", name, base), err))
		return 0
	}
	text, err := libc.CString(resolved)
	if err != nil {
		return 0
	}
	defer libc.Xfree(tls, text)
	return lib.Xjs_strdup(tls, ctx, text)
}

func loadModule(tls *libc.TLS, ctx, moduleName, opaque uintptr, attributes lib.TJSValue) uintptr {
	loader := loaderFor(opaque)
	name := libc.GoString(moduleName)
	if loader == nil {
		throwReferenceError(tls, ctx, fmt.Sprintf("Error loading module '%s'", name))
		return 0
	}
	source, err := guarded(func() (string, error) { return loader.load(name) })
	if err != nil {
		throwReferenceError(tls, ctx, withMessage(fmt.Sprintf("Error loading module '%s'", name), err))
		return 0
	}
	text, err := libc.CString(source)
	if err != nil {
		return 0
	}
	defer libc.Xfree(tls, text)
	compiled := lib.XJS_Eval(tls, ctx, text, libc.Tsize_t(len(source)), moduleName,
		int32(lib.MJS_EVAL_TYPE_MODULE|lib.MJS_EVAL_FLAG_COMPILE_ONLY))
	if compiled.Ftag == lib.EJS_TAG_EXCEPTION {
		return 0
	}
	module := *(*uintptr)(unsafe.Pointer(&compiled))
	lib.XFreeValue(tls, ctx, compiled)
	return module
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
	if err := m.q.RegisterFunc("__azaleajs$failure", func() string { return m.failure }, false); err != nil {
		return err
	}
	for _, native := range natives {
		fn := native.fn
		if err := m.q.RegisterFunc("__azaleajs$"+native.name, func(args ...any) any { return fn(args) }, false); err != nil {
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
