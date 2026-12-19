//go:build !unix && !windows

package conn

import (
	"errors"
	"syscall"
)

func setReceiveBuffer(syscall.RawConn, int) error {
	return errors.New("setting the receive buffer is not supported on this platform")
}
