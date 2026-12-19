//go:build unix

package conn

import "syscall"

func setReceiveBuffer(rc syscall.RawConn, size int) error {
	var sockErr error
	err := rc.Control(func(fd uintptr) {
		sockErr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUF, size)
	})
	if err != nil {
		return err
	}
	return sockErr
}
