// Command capcheck checks the packet layer against capture files that
// cmd/capture recorded: it decodes every packet with its state and
// direction's decoder, re-encodes it and requires the very bytes captured. It
// prints the packets seen per state and direction against the protocol's
// total, then the failures grouped by packet with a hex diff of the first
// examples, and exits 1 when any packet failed.
//
//	capcheck [-examples 2] [-missing] [-extract dir] capture.azcap|dir...
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"azaleajs/internal/protocol/conn"
)

func main() {
	examples := flag.Int("examples", 2, "failures to show per packet")
	missing := flag.Bool("missing", false, "list the packets never seen")
	extract := flag.String("extract", "", "write each failing packet's first example (id and payload) to this directory")
	flag.Parse()
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: capcheck [-examples n] [-missing] [-extract dir] capture.azcap|dir...")
		os.Exit(2)
	}
	files, err := captureFiles(flag.Args())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	r := newReport()
	for _, file := range files {
		if err := r.addFile(file); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
	r.writeCoverage(os.Stdout, *missing)
	r.writeFailures(os.Stdout, *examples)
	if *extract != "" {
		if err := r.extract(*extract); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
	if r.failed() > 0 {
		os.Exit(1)
	}
}

func (r *report) extract(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, k := range sortedKeys(r.failures) {
		f := r.failures[k][0]
		if f.want == nil {
			continue
		}
		name := fmt.Sprintf("%s_%s_%d.bin", k.state, k.direction, k.id)
		raw := conn.Packet{ID: k.id, Payload: f.want}.AppendRaw(nil)
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0o644); err != nil {
			return err
		}
	}
	return nil
}
