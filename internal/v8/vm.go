//go:build linux || darwin || windows

package v8

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
)

// heapMax is the most one VM's objects may take; V8 ends the process there. It takes far less, and grows as it needs.
const heapMax = 1 << 30

// The kinds of a value, as in engine.h.
const (
	kindUndefined = iota
	kindNull
	kindBool
	kindInt
	kindNumber
	kindText
	kindJSON
	kindError
)

// value is engine.h's az_value. The text is an address and not a pointer: the C side writes there too.
type value struct {
	kind   int32
	number float64
	text   uintptr
	length uintptr
}

const argumentsMax = 12

// VM is one V8 isolate with one context. One goroutine makes it, uses it and closes it; New keeps that goroutine on its
// thread, as V8 measures the stack there.
type VM struct {
	id      uintptr
	c       uintptr
	host    Host
	natives []func(args []any) any
	// kept is the text of the host's last answer, which the C side reads after the call.
	kept string
}

var (
	vms    sync.Map
	lastID atomic.Uint64
)

func New(host Host) (*VM, error) {
	if err := Load(); err != nil {
		return nil, err
	}
	runtime.LockOSThread()
	vm := &VM{id: uintptr(lastID.Add(1)), host: host}
	vms.Store(vm.id, vm)
	vm.c, _, _ = purego.SyscallN(calls.create, vm.id, heapMax)
	if vm.c == 0 {
		vms.Delete(vm.id)
		runtime.UnlockOSThread()
		return nil, errors.New("V8 could not start: the library was built against another version of it")
	}
	return vm, nil
}

func (vm *VM) Close() {
	purego.SyscallN(calls.free, vm.c)
	vms.Delete(vm.id)
	runtime.UnlockOSThread()
}

// Native makes fn globalThis[name]. fn gets int, float64, string, bool, nil, Undefined or Object, and answers with one of
// them.
func (vm *VM) Native(name string, fn func(args []any) any) error {
	vm.natives = append(vm.natives, fn)
	made, _, _ := purego.SyscallN(calls.native, vm.c, address(name), uintptr(len(name)), uintptr(len(vm.natives)-1))
	runtime.KeepAlive(name)
	if byte(made) == 0 {
		return fmt.Errorf("could not define %s", name)
	}
	return nil
}

// Eval runs global code.
func (vm *VM) Eval(source string) error { return vm.eval(source, 0) }

// EvalModule runs module code and the promise jobs it queued until it has finished.
func (vm *VM) EvalModule(source string) error { return vm.eval(source, 1) }

func (vm *VM) eval(source string, isModule uintptr) error {
	var out value
	purego.SyscallN(calls.eval, vm.c, address(source), uintptr(len(source)), isModule, uintptr(unsafe.Pointer(&out)))
	runtime.KeepAlive(source)
	return failure(&out)
}

// Call calls globalThis[name](args...).
func (vm *VM) Call(name string, args ...any) error {
	if len(args) > argumentsMax {
		return fmt.Errorf("%s: at most %d arguments", name, argumentsMax)
	}
	var in [argumentsMax]value
	for index, arg := range args {
		if err := in[index].set(arg); err != nil {
			return fmt.Errorf("%s: argument %d: %w", name, index, err)
		}
	}
	var out value
	purego.SyscallN(calls.call, vm.c, address(name), uintptr(len(name)), uintptr(unsafe.Pointer(&in)), uintptr(len(args)), uintptr(unsafe.Pointer(&out)))
	runtime.KeepAlive(name)
	runtime.KeepAlive(args)
	return failure(&out)
}

// RunJobs runs the promise jobs until there are none.
func (vm *VM) RunJobs() { purego.SyscallN(calls.runJobs, vm.c) }

func address(text string) uintptr { return uintptr(unsafe.Pointer(unsafe.StringData(text))) }

// set describes arg. Its text stays where it is, so arg has to be kept until the C side has read it.
func (v *value) set(arg any) error {
	switch arg := arg.(type) {
	case Undefined:
		v.kind = kindUndefined
	case nil:
		v.kind = kindNull
	case bool:
		v.kind = kindBool
		if arg {
			v.number = 1
		}
	case int:
		v.setInt(int64(arg))
	case int32:
		v.setInt(int64(arg))
	case int64:
		v.setInt(arg)
	case uint64:
		v.kind, v.number = kindNumber, float64(arg)
	case float32:
		v.kind, v.number = kindNumber, float64(arg)
	case float64:
		v.kind, v.number = kindNumber, arg
	case string:
		v.kind, v.text, v.length = kindText, address(arg), uintptr(len(arg))
	case Object:
		v.kind, v.text, v.length = kindJSON, address(string(arg)), uintptr(len(arg))
	case JSON:
		text := unsafe.String(unsafe.SliceData(arg), len(arg))
		v.kind, v.text, v.length = kindJSON, address(text), uintptr(len(text))
	default:
		return errors.New("V8 takes no " + fmt.Sprintf("%T", arg))
	}
	return nil
}

func (v *value) setInt(number int64) {
	v.kind, v.number = kindNumber, float64(number)
	if number >= math.MinInt32 && number <= math.MaxInt32 {
		v.kind = kindInt
	}
}

// string copies the text out of C's memory.
func (v *value) string() string {
	if v.length == 0 {
		return ""
	}
	return string(unsafe.Slice(*(**byte)(unsafe.Pointer(&v.text)), v.length))
}

func (v *value) get() any {
	switch v.kind {
	case kindNull:
		return nil
	case kindBool:
		return v.number != 0
	case kindInt:
		return int(v.number)
	case kindNumber:
		return v.number
	case kindText:
		return v.string()
	case kindJSON:
		return Object(v.string())
	}
	return Undefined{}
}

func failure(out *value) error {
	if out.kind != kindError {
		return nil
	}
	text := out.string()
	purego.SyscallN(calls.freeText, out.text)
	return Error(text)
}

func of(id uintptr) *VM {
	vm, _ := vms.Load(id)
	return vm.(*VM)
}

// answer writes the host's answer to out; the text is read before the C side calls again.
func (vm *VM) answer(out *value, result any) {
	switch text := result.(type) {
	case string:
		vm.kept = text
	case Object:
		vm.kept = string(text)
	}
	if err := out.set(result); err != nil {
		vm.kept = err.Error()
		_ = out.set(vm.kept)
	}
}

func (vm *VM) refuse(out *value, err error) {
	vm.kept = err.Error()
	*out = value{kind: kindError, text: address(vm.kept), length: uintptr(len(vm.kept))}
}

// guarded runs Go code that V8 called: a panic must not unwind through V8's frames.
func guarded(work func() (string, error)) (result string, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("panic: %v", recovered)
		}
	}()
	return work()
}

// The functions that the C side calls answer through their arguments. Windows wants a result all the same, which nobody reads.

func onNative(host uintptr, index int32, arguments *[argumentsMax]value, count int32, out *value) uintptr {
	vm := of(host)
	args := make([]any, count)
	for i := range args {
		args[i] = arguments[i].get()
	}
	vm.answer(out, vm.natives[index](args))
	return 0
}

func withMessage(prefix string, err error) error {
	if err.Error() == "" {
		return errors.New(prefix)
	}
	return errors.New(prefix + ": " + err.Error())
}

func onResolve(host uintptr, base, name, out *value) uintptr {
	vm, from, wanted := of(host), base.string(), name.string()
	resolved, err := guarded(func() (string, error) { return vm.host.Resolve(from, wanted) })
	if err != nil {
		vm.refuse(out, withMessage("Error resolving module '"+wanted+"' from '"+from+"'", err))
		return 0
	}
	vm.answer(out, resolved)
	return 0
}

func onLoad(host uintptr, name, out *value) uintptr {
	vm, wanted := of(host), name.string()
	source, err := guarded(func() (string, error) { return vm.host.Load(wanted) })
	if err != nil {
		vm.refuse(out, withMessage("Error loading module '"+wanted+"'", err))
		return 0
	}
	vm.answer(out, source)
	return 0
}

func onJobError(host uintptr, text *value) uintptr {
	of(host).host.JobError(text.string())
	return 0
}
