//go:build !linux && !darwin && !windows

package v8

import "errors"

var errUnavailable = errors.New("V8 is not available on this system")

func Load() error { return errUnavailable }

func Included() bool { return false }

// VM is never made here.
type VM struct{}

func New(Host) (*VM, error)                      { return nil, errUnavailable }
func (*VM) Close()                               {}
func (*VM) Native(string, func([]any) any) error { return errUnavailable }
func (*VM) Eval(string) error                    { return errUnavailable }
func (*VM) EvalModule(string) error              { return errUnavailable }
func (*VM) Call(string, ...any) error            { return errUnavailable }
func (*VM) RunJobs()                             {}
