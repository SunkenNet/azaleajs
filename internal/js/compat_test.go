package js

import "testing"

// What scripts had from quickjs-ng under the Rust build and QuickJS lacks or answers otherwise (vm.go's compatSource
// and the runtime module's globals), checked against what quickjs-ng and Node answer.
func TestTheEngineAnswersAsQuickJSNGDid(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	result := mustEval(t, host, 0, `
        const big = [BigInt.asUintN(64, 11400714819258585512n), BigInt.asUintN(32, -1n), BigInt.asUintN(64, -5n),
          BigInt.asUintN(8, 257n), BigInt.asUintN(0, 5n), BigInt.asIntN(64, 0x9e3779b97f4a7c15n)].map(String);
        let refused = null;
        try { BigInt.asUintN(64, 1); } catch (error) { refused = error.name; }
        const stack = {};
        Error.captureStackTrace(stack);
        let microtask = false;
        queueMicrotask(() => { microtask = true; });
        await null;
        return {
          big, refused, length: BigInt.asUintN.length, name: BigInt.asUintN.name,
          compare: ['Hello'.localeCompare('hello'), 'b'.localeCompare('a'), 'a'.localeCompare('a'), 'é'.localeCompare('e\u0301')],
          base64: [btoa('azalea\u00ff'), atob('YXphbGVh/w=='), atob(' YQ== ')],
          fromAsync: await Array.fromAsync((async function* () { yield 1; yield 2; })(), (x) => x * 10),
          stack: typeof stack.stack, microtask, performance: typeof performance.now(),
        };`)
	jsonEqual(t, result, `{"big":["11400714819258585512","4294967295","18446744073709551611","1","0","-7046029254386353131"],`+
		`"refused":"TypeError","length":2,"name":"asUintN","compare":[-1,1,0,0],`+
		`"base64":["YXphbGVh/w==","azaleaÿ","a"],"fromAsync":[10,20],"stack":"string","microtask":true,`+
		`"performance":"number"}`, "compat")
}
