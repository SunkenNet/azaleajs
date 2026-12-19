// Package prometheus is the exporter of `run --prometheus-port`: an HTTP server on every address at that port,
// answering one request at a time, `/metrics` with the run's metrics in Prometheus' text format and anything else with
// a line saying where they are.
package prometheus

import (
	"bytes"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"azaleajs/internal/engine"
)

const ContentType = "text/plain; version=0.0.4; charset=utf-8"

const Index = "azaleajs; metrics at /metrics"

const (
	headMax       = 16 * 1024
	clientTimeout = 5 * time.Second
)

type Exporter struct {
	Port     int
	listener net.Listener
	done     chan struct{}
	once     sync.Once
}

func Start(port uint16, stats *engine.Stats) (*Exporter, error) {
	listener, err := net.Listen("tcp4", fmt.Sprintf("0.0.0.0:%d", port))
	if err != nil {
		return nil, err
	}
	exporter := &Exporter{Port: listener.Addr().(*net.TCPAddr).Port, listener: listener, done: make(chan struct{})}
	go func() {
		defer close(exporter.done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				if ne, ok := err.(net.Error); ok && ne.Timeout() {
					continue
				}
				return
			}
			answer(conn, stats)
		}
	}()
	return exporter, nil
}

func (e *Exporter) Stop() {
	if e == nil {
		return
	}
	e.once.Do(func() { _ = e.listener.Close() })
	<-e.done
}

func RequestPath(head string) (string, bool) {
	first, _, _ := strings.Cut(head, "\n")
	first = strings.TrimSuffix(first, "\r")
	fields := strings.Fields(first)
	if len(fields) < 2 {
		return "", false
	}
	target := fields[1]
	if index := strings.IndexAny(target, "?#"); index >= 0 {
		target = target[:index]
	}
	return target, true
}

func Response(path string, stats *engine.Stats) []byte {
	contentType, body := "text/plain; charset=utf-8", Index
	if strings.HasPrefix(path, "/metrics") {
		contentType, body = ContentType, engine.MetricsOf(stats).Prometheus()
	}
	return []byte(fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Type: %s\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		contentType, len(body), body))
}

func answer(conn net.Conn, stats *engine.Stats) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(clientTimeout))
	var head []byte
	buffer := make([]byte, 2048)
	for !bytes.Contains(head, []byte("\r\n\r\n")) && len(head) < headMax {
		read, err := conn.Read(buffer)
		head = append(head, buffer[:read]...)
		if err != nil || read == 0 {
			if err != nil && len(head) == 0 {
				return
			}
			break
		}
	}
	path, ok := RequestPath(strings.ToValidUTF8(string(head), "\uFFFD"))
	if !ok {
		path = "/"
	}
	_, _ = conn.Write(Response(path, stats))
}
