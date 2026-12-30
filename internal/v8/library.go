//go:build linux || darwin || windows

package v8

import (
	"compress/gzip"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// embedded has the packed library of this build, if there was one to put in (embed_*.go).
var embedded embed.FS

const packedLibrary = "library/" + runtime.GOOS + "_" + runtime.GOARCH + "/v8.gz"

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
	library, err := openLibrary(path)
	release()
	if err != nil {
		return fmt.Errorf("could not load V8: %w", err)
	}
	for name, at := range map[string]*uintptr{
		"az_start": &calls.start, "az_new": &calls.create, "az_free": &calls.free, "az_free_text": &calls.freeText,
		"az_native": &calls.native, "az_eval": &calls.eval, "az_call": &calls.call, "az_run_jobs": &calls.runJobs,
	} {
		if *at, err = symbolOf(library, name); err != nil {
			return fmt.Errorf("the V8 library lacks %s: %w", name, err)
		}
	}
	host := [...]uintptr{purego.NewCallback(onNative), purego.NewCallback(onResolve), purego.NewCallback(onLoad), purego.NewCallback(onJobError)}
	// A hidden switch for looking into a run: AZALEAJS_V8_FLAGS="--perf-basic-prof" names the scripts' functions to perf.
	options := append([]byte(flags+" "+os.Getenv("AZALEAJS_V8_FLAGS")), 0)
	purego.SyscallN(calls.start, uintptr(unsafe.Pointer(&host)), compileThreads, uintptr(unsafe.Pointer(&options[0])))
	return nil
})

// Load loads the library once for the process, or says why there is none.
func Load() error { return load() }

// Included reports whether there is a library to load: this build's own or the one that AZALEAJS_V8_LIBRARY names.
func Included() bool {
	_, err := fs.Stat(embedded, packedLibrary)
	return err == nil || os.Getenv("AZALEAJS_V8_LIBRARY") != ""
}

// libraryFile is where the system finds the library; release undoes what it took to put it there, once it is loaded.
func libraryFile() (path string, release func(), err error) {
	if path := os.Getenv("AZALEAJS_V8_LIBRARY"); path != "" {
		return path, func() {}, nil
	}
	packed, err := embedded.Open(packedLibrary)
	if err != nil {
		return "", nil, errors.New("this build has no V8: scripts/v8.sh makes it, for the builds that follow")
	}
	defer packed.Close()
	return placeLibrary(packed.(io.ReadSeeker))
}

func unpack(packed io.Reader, to io.Writer) error {
	unpacked, err := gzip.NewReader(packed)
	if err != nil {
		return err
	}
	_, err = io.Copy(to, unpacked)
	return err
}
