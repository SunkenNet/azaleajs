// Command capture is an offline-mode TCP proxy that records Java Edition
// sessions for parity testing. It listens for clients, connects each to the
// target server and records every packet in both directions, decrypted and
// decompressed, to one capture file per connection (the format is described
// in internal/protocol/capture).
//
// It follows the protocol state from the raw packets: the handshake's next
// state, login compression (switched on both sides at the packet), login
// finished and acknowledged to configuration, finish_configuration to play,
// and start_configuration and its acknowledgement back to configuration.
// Each direction changes state at the packet its receiver changes at. An
// encryption request ends the session with an error: only offline-mode
// servers can be captured.
//
//	capture -listen 127.0.0.1:25566 -target 127.0.0.1:25565 -out captures -sessions 1
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"azaleajs/internal/protocol/capture"
)

type config struct {
	target   string
	dir      string
	sessions int
}

func main() {
	listen := flag.String("listen", "127.0.0.1:25566", "address to accept clients on")
	target := flag.String("target", "127.0.0.1:25565", "server to forward to")
	dir := flag.String("out", "captures", "directory for capture files, one per connection")
	sessions := flag.Int("sessions", 0, "accept this many connections, then exit once they end (0: run until interrupted)")
	flag.Parse()

	logger := log.New(os.Stderr, "capture: ", log.LstdFlags|log.Lmicroseconds)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		logger.Fatal(err)
	}
	logger.Printf("listening on %s, forwarding to %s, writing to %s", ln.Addr(), *target, *dir)
	if err := serve(ctx, ln, config{target: *target, dir: *dir, sessions: *sessions}, logger); err != nil {
		logger.Print(err)
		os.Exit(1)
	}
}

// serve proxies every connection ln accepts until ctx ends or cfg.sessions
// connections have been accepted and ended, and returns the sessions' errors.
func serve(ctx context.Context, ln net.Listener, cfg config, logger *log.Logger) error {
	defer ln.Close()
	if err := os.MkdirAll(cfg.dir, 0o755); err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { ln.Close() })
	defer stop()
	stamp := time.Now().Format("20060102T150405")

	var wg sync.WaitGroup
	var mu sync.Mutex
	var errs []error
	var acceptErr error
	for seq := 1; cfg.sessions == 0 || seq <= cfg.sessions; seq++ {
		nc, err := ln.Accept()
		if err != nil {
			if ctx.Err() == nil {
				acceptErr = err
			}
			break
		}
		path := filepath.Join(cfg.dir, fmt.Sprintf("%s-%04d.azcap", stamp, seq))
		wg.Go(func() {
			if err := record(ctx, nc, path, cfg.target, logger); err != nil {
				logger.Printf("%s: %v", filepath.Base(path), err)
				mu.Lock()
				errs = append(errs, fmt.Errorf("%s: %w", filepath.Base(path), err))
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return errors.Join(append(errs, acceptErr)...)
}

func record(ctx context.Context, nc net.Conn, path, target string, logger *log.Logger) error {
	out, err := capture.Create(path)
	if err != nil {
		nc.Close()
		return err
	}
	logger.Printf("%s: %s connected", filepath.Base(path), nc.RemoteAddr())
	err = runSession(ctx, nc, target, out)
	err = errors.Join(err, out.Close())
	logger.Printf("%s: ended", filepath.Base(path))
	return err
}
