package osthread

import (
	"syscall"
	"unsafe"
)

const prSetName = 15

func currentID() int {
	return syscall.Gettid()
}

// setName names the calling thread; the kernel keeps the first 15 bytes.
func setName(name string) {
	text := append([]byte(name), 0)
	syscall.RawSyscall(syscall.SYS_PRCTL, prSetName, uintptr(unsafe.Pointer(&text[0])), 0)
}
