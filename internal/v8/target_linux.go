package v8

import (
	"fmt"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

// placeLibrary puts the library into a file in memory: it needs no folder that can be written, and goes with the process.
func placeLibrary(packed io.ReadSeeker) (path string, release func(), err error) {
	fd, err := unix.MemfdCreate("azaleajs-v8", unix.MFD_CLOEXEC)
	if err != nil {
		return "", nil, err
	}
	file := os.NewFile(uintptr(fd), "azaleajs-v8")
	if err := unpack(packed, file); err != nil {
		file.Close()
		return "", nil, err
	}
	return fmt.Sprintf("/proc/self/fd/%d", fd), func() { file.Close() }, nil
}
