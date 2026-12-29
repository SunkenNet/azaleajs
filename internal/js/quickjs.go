package js

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"unsafe"

	"modernc.org/libc"
	lib "modernc.org/libquickjs"
	"modernc.org/quickjs"
)

// quickJS is one QuickJS runtime and context (modernc.org/quickjs: QuickJS translated to Go, no cgo).
type quickJS struct {
	q      *quickjs.VM
	global quickjs.Value
	atoms  map[string]quickjs.Atom
}

func newQuickJS(loader *moduleLoader) (scriptEngine, error) {
	q, err := quickjs.NewVM()
	if err != nil {
		return nil, err
	}
	machine := &quickJS{q: q, atoms: map[string]quickjs.Atom{}}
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

func (m *quickJS) close() {
	removeLoader(m.q)
	m.global.Free()
	m.q.Close()
}

func (m *quickJS) atom(name string) (quickjs.Atom, error) {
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

func (m *quickJS) evalScript(source string) error {
	_, err := m.q.Eval(source, quickjs.EvalGlobal)
	return describeError(err)
}

func (m *quickJS) evalModule(source string) error {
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
func (m *quickJS) describeValue(value quickjs.Value) string {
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

// runJobs runs at most 100,000 jobs a turn.
func (m *quickJS) runJobs(report func(string)) {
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

func (m *quickJS) call(name string, args ...any) error {
	atom, err := m.atom(name)
	if err != nil {
		return err
	}
	function, err := m.global.GetPropertyValue(atom)
	if err != nil {
		return describeError(err)
	}
	defer function.Free()
	for index, arg := range args {
		// quickjs marshals a Go float via JSON, which has no NaN and no infinity.
		if number, ok := arg.(float32); ok {
			args[index] = m.q.NewFloat64(float64(number))
		}
	}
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
func (m *quickJS) typeOf(value quickjs.Value) string {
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

// native registers fn; what quickjs hands over as its own types arrives as the natives know them.
func (m *quickJS) native(name string, fn func(args []any) any) error {
	return m.q.RegisterFunc(name, func(args ...any) any {
		for index, arg := range args {
			switch arg := arg.(type) {
			case quickjs.Undefined:
				args[index] = undefinedValue{}
			case *quickjs.Object:
				args[index] = objectValue(arg.String())
			}
		}
		result := fn(args)
		if _, ok := result.(undefinedValue); ok {
			return quickjs.Undefined{}
		}
		return result
	}, false)
}
