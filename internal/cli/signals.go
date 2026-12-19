package cli

import (
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	"azaleajs/internal/js"
)

func installSignals(shared *js.Shared) func() {
	signals := make(chan os.Signal, 2)
	done := make(chan struct{})
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	go func() {
		select {
		case <-signals:
		case <-done:
			return
		}
		if runtime.GOOS != "windows" {
			signal.Reset(os.Interrupt, syscall.SIGTERM)
		}
		shared.Stopping.Store(true)
		fmt.Fprintln(os.Stderr, "stopping the bots (again to quit at once)")
		select {
		case <-signals:
			os.Exit(130)
		case <-done:
		}
	}()
	return func() {
		close(done)
	}
}
