package js

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"azaleajs/internal/osthread"
)

// Each script runtime runs on a thread of its own named azaleajs-js-<index>, as the Rust build's, whose CPU time is
// what the progress line's cpu_max reads (on Linux, from /proc, as the Rust build does).
func TestEachRuntimeOwnsAThreadNamedAfterIt(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("thread names and CPU times come from /proc")
	}
	host := startTestHost(t, newFakeEngine(), 2, nil, "")
	mustEval(t, host, 1, "return 1;")
	tasks, err := os.ReadDir("/proc/self/task")
	if err != nil {
		t.Fatal(err)
	}
	var owned []string
	for _, task := range tasks {
		comm, err := os.ReadFile(filepath.Join("/proc/self/task", task.Name(), "comm"))
		if err != nil {
			continue
		}
		id, _ := strconv.Atoi(task.Name())
		name := strings.TrimSpace(string(comm))
		// A runtime of an earlier test's host may still be on its way out, named but no longer owned.
		if strings.HasPrefix(name, "azaleajs-js-") && osthread.Owned(id) {
			owned = append(owned, name)
		}
	}
	slices.Sort(owned)
	if !slices.Equal(owned, []string{"azaleajs-js-0", "azaleajs-js-1"}) {
		t.Error(owned)
	}
}
