package v8

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// libraryTarget is a file in memory: it needs no folder that can be written, and goes with the process.
func libraryTarget() (*os.File, string, error) {
	fd, err := unix.MemfdCreate("azaleajs-v8", unix.MFD_CLOEXEC)
	if err != nil {
		return nil, "", err
	}
	return os.NewFile(uintptr(fd), "azaleajs-v8"), fmt.Sprintf("/proc/self/fd/%d", fd), nil
}
