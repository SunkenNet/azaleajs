//go:build linux

package conn

import (
	"context"
	"net"
	"syscall"
	"testing"
	"time"
)

func TestDialSetsReceiveBuffer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		if nc, err := ln.Accept(); err == nil {
			defer nc.Close()
			time.Sleep(100 * time.Millisecond)
		}
	}()

	const size = 96 * 1024
	ReceiveBuffer.Store(size)
	defer ReceiveBuffer.Store(0)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := Dial(ctx, ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	rc, err := c.NetConn().(*net.TCPConn).SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var got int
	var sockErr error
	if err := rc.Control(func(fd uintptr) {
		got, sockErr = syscall.GetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUF)
	}); err != nil || sockErr != nil {
		t.Fatal(err, sockErr)
	}
	// Linux doubles the requested size for its bookkeeping.
	if got != 2*size {
		t.Fatalf("SO_RCVBUF is %d, want %d", got, 2*size)
	}
}
