package mcp

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"azaleajs/internal/assets"
	"azaleajs/internal/cli/common"
	"azaleajs/internal/js"
)

// TCPServer is the MCP over TCP for `run --mcp-port`: newline-delimited JSON-RPC on Port of every interface, a client
// per connection, every tool, with the live run as run 1. Stop ends it.
type TCPServer struct {
	Port     int
	listener net.Listener
	stopped  atomic.Bool
	done     chan struct{}
	once     sync.Once
}

func (t *TCPServer) Stop() {
	t.once.Do(func() {
		t.stopped.Store(true)
		_ = t.listener.Close()
		<-t.done
	})
}

// ServeTCP serves the tools for host (the live run) on port.
func ServeTCP(port uint16, host *js.Host, connect common.ConnectArgs, scripts string, description string) (*TCPServer, error) {
	listener, err := net.Listen("tcp4", net.JoinHostPort("0.0.0.0", strconv.Itoa(int(port))))
	if err != nil {
		return nil, assets.IOError(err)
	}
	s := newServer(connect, scripts, 1)
	s.runs[1] = &runHandle{host: host, begun: time.Now(), description: description}
	s.nextRun = 2
	locked := &lockedServer{server: s}
	t := &TCPServer{Port: listener.Addr().(*net.TCPAddr).Port, listener: listener, done: make(chan struct{})}
	go func() {
		defer close(t.done)
		for !t.stopped.Load() {
			conn, err := listener.Accept()
			if err != nil {
				if t.stopped.Load() || errors.Is(err, net.ErrClosed) {
					return
				}
				time.Sleep(100 * time.Millisecond)
				continue
			}
			if tcp, ok := conn.(*net.TCPConn); ok {
				_ = tcp.SetNoDelay(true)
			}
			go func() {
				defer conn.Close()
				_ = serveLines(locked, conn, conn)
			}()
		}
	}()
	return t, nil
}

// BridgeCommand is `azaleajs mcp-bridge`: stdin's lines to a run's MCP port and its lines to stdout, until stdin ends
// (then the socket is closed). A port that cannot be reached is an error.
func BridgeCommand(args common.McpBridgeArgs) (int, error) {
	if err := bridge(args.Host, args.Port, os.Stdin, os.Stdout); err != nil {
		return 0, err
	}
	return 0, nil
}

func connectError(err error) error {
	var dns *net.DNSError
	if errors.As(err, &dns) {
		if dns.IsNotFound {
			return errors.New("failed to lookup address information: Name or service not known")
		}
		return errors.New("failed to lookup address information: Temporary failure in name resolution")
	}
	return assets.IOError(err)
}

func bridge(host string, port uint16, input io.Reader, output io.Writer) error {
	conn, err := net.Dial("tcp", net.JoinHostPort(host, strconv.Itoa(int(port))))
	if err != nil {
		return fmt.Errorf("cannot reach %s:%d: %w", host, port, connectError(err))
	}
	defer conn.Close()
	if tcp, ok := conn.(*net.TCPConn); ok {
		_ = tcp.SetNoDelay(true)
	}
	received := make(chan struct{})
	go func() {
		defer close(received)
		lines := bufio.NewReader(conn)
		for {
			line, err := readLine(lines)
			if err != nil {
				return
			}
			if _, err := io.WriteString(output, line+"\n"); err != nil {
				return
			}
		}
	}()
	lines := bufio.NewReader(input)
	for {
		line, err := readLine(lines)
		if err != nil {
			break
		}
		// A run that went away does not stop the reading: what is written after goes nowhere.
		_, _ = io.WriteString(conn, line+"\n")
	}
	if tcp, ok := conn.(*net.TCPConn); ok {
		_ = tcp.CloseWrite()
		_ = tcp.CloseRead()
	} else {
		_ = conn.Close()
	}
	<-received
	return nil
}
