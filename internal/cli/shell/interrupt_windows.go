//go:build windows

package shell

import (
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// prepareChild starts the child in a process group of its own, so that interrupt() reaches it alone.
func prepareChild(child *exec.Cmd) {
	child.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
}

// interrupt asks a child to stop as Ctrl-C would: its run's first signal, so the bots leave and the report is written.
// Ctrl-Break, because a process started in a group of its own ignores Ctrl-C events.
func interrupt(child *exec.Cmd) {
	if child.Process != nil {
		_ = windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(child.Process.Pid))
	}
}

// enableVirtualTerminal lets the console read the escape sequences the screen writes, and gives back the mode it had.
func enableVirtualTerminal(file *os.File) func() {
	handle := windows.Handle(file.Fd())
	var mode uint32
	if windows.GetConsoleMode(handle, &mode) != nil {
		return func() {}
	}
	_ = windows.SetConsoleMode(handle, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING|windows.ENABLE_PROCESSED_OUTPUT)
	return func() { _ = windows.SetConsoleMode(handle, mode) }
}
