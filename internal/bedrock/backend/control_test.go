package backend

import (
	"os"
	"strings"
	"testing"
	"time"

	"azaleajs/internal/js/jsonv"
)

func TestInProcessEndpointAnswersWhileConnectingAndQuits(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	c, err := launch("127.0.0.1:9", "probe", "")
	if err != nil {
		t.Fatal(err)
	}
	exited := func(err error) bool {
		return err != nil && strings.HasPrefix(err.Error(), "Bedrock control: Bedrock exited: ")
	}
	state, err := c.call(jsonv.Obj("cmd", "state"))
	if err == nil && jsonv.Marshal(state) != `{"menu":{"screen":"Connecting"}}` || err != nil && !exited(err) {
		t.Fatalf("state %s %v", jsonv.Marshal(state), err)
	}
	if _, err := c.call(jsonv.Obj("cmd", "input")); err == nil ||
		err.Error() != `Bedrock control: Bedrock: "still connecting"` && !exited(err) {
		t.Fatalf("input %v", err)
	}
	if _, err := c.call(jsonv.Obj("cmd", "input", "hotbar", jsonv.Float(1.5))); err == nil {
		t.Fatal("a fractional hotbar was decoded")
	}
	c.close()
	select {
	case <-c.ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the player did not quit")
	}
	if _, err := os.Stat(c.profile); !os.IsNotExist(err) {
		t.Fatalf("profile left behind: %v", err)
	}
}
