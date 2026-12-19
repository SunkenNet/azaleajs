// Package osthread gives a goroutine an OS thread of its own under a name, as the Rust build's named threads
// (azaleajs-js-0, ...), so that thread's CPU time is that goroutine's alone. Go's scheduler threads run every other
// goroutine in turn and all carry the executable's name, so no one of them stands for a part of the program.
package osthread

import (
	"os"
	"runtime"
	"sync"
)

var (
	mu    sync.Mutex
	owned = map[int]string{}
)

// Own locks the calling goroutine to its OS thread for the rest of its life and names the thread (on Linux). The
// goroutine must not unlock it: when the goroutine returns the runtime ends the thread, and its name with it. release
// forgets the thread; call it as the goroutine returns.
func Own(name string) (release func()) {
	runtime.LockOSThread()
	id := currentID()
	// The main thread's name is the process's (ps, top), and the runtime never ends that thread: a goroutine that lands
	// there (only where nothing locked the main goroutine to it, as cmd/azaleajs does) is locked but left unnamed.
	if id == 0 || id == os.Getpid() {
		return func() {}
	}
	setName(name)
	mu.Lock()
	owned[id] = name
	mu.Unlock()
	return func() {
		mu.Lock()
		delete(owned, id)
		mu.Unlock()
	}
}

// Owned is whether the thread with this id (a Linux thread id) belongs to a goroutine that called Own.
func Owned(id int) bool {
	mu.Lock()
	defer mu.Unlock()
	_, ok := owned[id]
	return ok
}
