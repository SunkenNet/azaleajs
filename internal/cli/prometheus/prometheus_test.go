package prometheus

import (
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"azaleajs/internal/engine"
)

func TestPathsAndResponses(t *testing.T) {
	if path, _ := RequestPath("GET /metrics HTTP/1.1\r\nHost: x\r\n\r\n"); path != "/metrics" {
		t.Fatal(path)
	}
	if path, _ := RequestPath("GET /metrics?x=1 HTTP/1.1\r\n\r\n"); path != "/metrics" {
		t.Fatal(path)
	}
	if _, ok := RequestPath(""); ok {
		t.Fatal("an empty head has no path")
	}
	stats := engine.NewStats()
	stats.Online.Store(2)
	metrics := string(Response("/metrics", stats))
	head, body, _ := strings.Cut(metrics, "\r\n\r\n")
	if !strings.HasPrefix(head, "HTTP/1.1 200 OK\r\n") || !strings.Contains(head, "Content-Type: "+ContentType) ||
		!strings.Contains(head, fmt.Sprintf("Content-Length: %d", len(body))) {
		t.Fatal(head)
	}
	steady := func(text string) []string {
		var out []string
		for _, line := range strings.Split(text, "\n") {
			if !strings.HasPrefix(line, "azaleajs_cpu_percent ") && !strings.HasPrefix(line, "azaleajs_rss_mb ") {
				out = append(out, line)
			}
		}
		return out
	}
	if fmt.Sprint(steady(body)) != fmt.Sprint(steady(engine.MetricsOf(stats).Prometheus())) {
		t.Fatal("the body is not the metrics")
	}
	if !strings.Contains(body, "\nazaleajs_in_play 2\n") {
		t.Fatal(body)
	}
	if index := string(Response("/", stats)); !strings.HasSuffix(index, "\r\n\r\nazaleajs; metrics at /metrics") {
		t.Fatal(index)
	}
}

func TestItServesMetricsOverHTTP(t *testing.T) {
	stats := engine.NewStats()
	stats.ConnectAttempts.Store(3)
	exporter, err := Start(0, stats)
	if err != nil {
		t.Fatal(err)
	}
	address := fmt.Sprintf("127.0.0.1:%d", exporter.Port)
	conn, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = conn.Write([]byte("GET /metrics HTTP/1.1\r\nHost: localhost\r\nAccept: */*\r\n\r\n"))
	reply, _ := io.ReadAll(conn)
	conn.Close()
	text := string(reply)
	if !strings.HasPrefix(text, "HTTP/1.1 200 OK\r\n") ||
		!strings.Contains(text, "# TYPE azaleajs_connect_attempts_total counter\nazaleajs_connect_attempts_total 3\n") {
		t.Fatal(text)
	}
	exporter.Stop()
	if conn, err := net.DialTimeout("tcp", address, 200*time.Millisecond); err == nil {
		conn.Close()
		t.Fatal("still listening")
	}
}
