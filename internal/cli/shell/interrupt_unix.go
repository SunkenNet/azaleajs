//go:build !windows

package shell

import (
	"os"
	"os/exec"
)

func prepareChild(*exec.Cmd) {}

// interrupt asks a child to stop as Ctrl-C would: its run's first signal, so the bots leave and the report is written.
func interrupt(child *exec.Cmd) {
	if child.Process != nil {
		_ = child.Process.Signal(os.Interrupt)
	}
}

func enableVirtualTerminal(*os.File) func() {
	return func() {}
}
