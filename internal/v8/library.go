//go:build linux || darwin

package v8

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// embedded is the packed library of this build, if it has one (embed_*.go).
var embedded []byte

const (
	compileThreads = 4
	// Bots play for hours: code that rests for a while is kept, as compiling it again costs more than its memory.
	// Temporal is not in the library (scripts/v8.sh).
	flags = "--no-flush-bytecode --no-harmony-temporal"
)

var calls struct {
	start, create, free, freeText, native, eval, call, runJobs uintptr
}

var load = sync.OnceValue(func() error {
	path, release, err := libraryFile()
	if err != nil {
		return err
	}
	library, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	release()
	if err != nil {
		return fmt.Errorf("could not load V8: %w", err)
	}
	for name, at := range map[string]*uintptr{
		"az_start": &calls.start, "az_new": &calls.create, "az_free": &calls.free, "az_free_text": &calls.freeText,
		"az_native": &calls.native, "az_eval": &calls.eval, "az_call": &calls.call, "az_run_jobs": &calls.runJobs,
	} {
		if *at, err = purego.Dlsym(library, name); err != nil {
			return fmt.Errorf("the V8 library lacks %s: %w", name, err)
		}
	}
	host := [...]uintptr{purego.NewCallback(onNative), purego.NewCallback(onResolve), purego.NewCallback(onLoad), purego.NewCallback(onJobError)}
	options := append([]byte(flags), 0)
	purego.SyscallN(calls.start, uintptr(unsafe.Pointer(&host)), compileThreads, uintptr(unsafe.Pointer(&options[0])))
	return nil
})

// Load loads the library once for the process, or says why there is none.
func Load() error { return load() }

// libraryFile is where dlopen finds the library; release undoes what it took to put it there.
func libraryFile() (path string, release func(), err error) {
	if path := os.Getenv("AZALEAJS_V8_LIBRARY"); path != "" {
		return path, func() {}, nil
	}
	if len(embedded) == 0 {
		return "", nil, errors.New("this build has no V8")
	}
	unpacked, err := gzip.NewReader(bytes.NewReader(embedded))
	if err != nil {
		return "", nil, err
	}
	file, path, err := libraryTarget()
	if err != nil {
		return "", nil, err
	}
	if _, err := io.Copy(file, unpacked); err != nil {
		file.Close()
		return "", nil, err
	}
	// dlopen maps the file; the name and the descriptor may go then.
	return path, func() {
		file.Close()
		if runtime.GOOS != "linux" {
			os.Remove(path)
		}
	}, nil
}
