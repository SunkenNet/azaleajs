package js

import "azaleajs/internal/js/jsonv"

// Backend is a bot's operations and completion checks: the Java engine's bot control or a Bedrock client. No client
// handle or engine lock is held by the runtime's promise queue.
type Backend interface {
	Call(name string, args jsonv.Value) (OpResult, error)
	// Scan writes the world scan into out and reports whether there was anything to scan.
	Scan(params ScanParams, out *[]int32) bool
	Disconnect()
}

// OpResult is an op's answer: Done or Pending.
type OpResult interface {
	isOpResult()
}

// Done is an op that answered at once.
type Done struct {
	Value jsonv.Value
}

// Pending is an op that takes time; Poll is asked on each of the bot's ticks until it settles.
type Pending struct {
	Poll func() (settled bool, value jsonv.Value, err error)
}

func (Done) isOpResult()    {}
func (Pending) isOpResult() {}
