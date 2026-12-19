package osthread

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestAnOwnedThreadIsNamedAndListedWhileItsGoroutineLives(t *testing.T) {
	type sighting struct {
		id   int
		comm string
	}
	seen := make(chan sighting)
	finish := make(chan struct{})
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		defer Own("azaleajs-test-thread")()
		id := currentID()
		comm, _ := os.ReadFile("/proc/self/task/" + strconv.Itoa(id) + "/comm")
		seen <- sighting{id: id, comm: strings.TrimSpace(string(comm))}
		<-finish
	}()
	got := <-seen
	if runtime.GOOS != "linux" {
		if got.id != 0 || Owned(got.id) {
			t.Error("no thread ids outside Linux:", got)
		}
		close(finish)
		<-gone
		return
	}
	if got.comm != "azaleajs-test-t" {
		t.Errorf("the name, as the kernel keeps 15 bytes: %q", got.comm)
	}
	if !Owned(got.id) || Owned(os.Getpid()) {
		t.Error("only the owned thread is listed:", got.id)
	}
	close(finish)
	<-gone
	if Owned(got.id) {
		t.Error("forgotten once its goroutine returned")
	}
}
