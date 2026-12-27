package js

import "azaleajs/internal/v8"

// v8Engine is one V8 isolate and context.
type v8Engine struct {
	machine *v8.VM
	report  func(string)
}

func newV8(loader *moduleLoader) (scriptEngine, error) {
	engine := &v8Engine{report: func(string) {}}
	machine, err := v8.New(v8.Host{
		Resolve:  loader.resolve,
		Load:     loader.load,
		JobError: func(text string) { engine.report(text) },
	})
	if err != nil {
		return nil, err
	}
	engine.machine = machine
	if err := machine.Eval(compatSource); err != nil {
		machine.Close()
		return nil, err
	}
	return engine, nil
}

func (e *v8Engine) close() { e.machine.Close() }

func (e *v8Engine) evalScript(source string) error { return e.machine.Eval(source) }

func (e *v8Engine) evalModule(source string) error { return e.machine.EvalModule(source) }

func (e *v8Engine) runJobs(report func(string)) {
	e.report = report
	e.machine.RunJobs()
}

func (e *v8Engine) call(name string, args ...any) error { return e.machine.Call(name, args...) }

func (e *v8Engine) native(name string, fn func(args []any) any) error {
	return e.machine.Native(name, fn)
}
