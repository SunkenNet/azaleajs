// Package v8 runs scripts in V8, which compiles what runs often. The engine is a shared library: engine.c in front of
// the V8 that rusty_v8 (Deno) builds, linked by scripts/v8.sh. This package loads it with purego, so azaleajs itself
// stays pure Go.
//
// The library is part of every build that is made once scripts/v8.sh has linked it for the target: Linux and Windows on
// x86-64 so far. AZALEAJS_V8_LIBRARY names another file. Without either, internal/js runs its scripts in QuickJS.
package v8

import "encoding/json"

// Undefined is JavaScript's undefined, as an argument or an answer of a host function. null is nil.
type Undefined struct{}

// Object is an object that a script passed to a host function, as JSON.
type Object string

func (o Object) String() string { return string(o) }

// Host is what a VM asks of the program around it. All of it is called on the VM's goroutine.
type Host struct {
	// Resolve names the module that `name` stands for in the module `base`.
	Resolve func(base, name string) (string, error)
	// Load is a resolved module's source.
	Load func(name string) (string, error)
	// JobError hears of an error that a promise job threw.
	JobError func(text string)
}

// Error is what a script threw: an Error's message and stack, or the value as text.
type Error string

func (e Error) Error() string { return string(e) }

// JSON is an argument that a script gets parsed.
type JSON = json.RawMessage
