package main

import (
	"net"
	"net/http"
	"net/http/pprof"
	"os"
	"runtime"
)

// A hidden switch for profiling a run: AZALEAJS_PPROF=host:port serves net/http/pprof there.
func init() {
	address := os.Getenv("AZALEAJS_PPROF")
	if address == "" {
		return
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		os.Stderr.WriteString("AZALEAJS_PPROF: " + err.Error() + "\n")
		return
	}
	runtime.SetMutexProfileFraction(20)
	runtime.SetBlockProfileRate(100_000)
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	go http.Serve(listener, mux)
}
