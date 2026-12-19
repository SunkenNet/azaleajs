package engine

import (
	"testing"

	"azaleajs/internal/core"
	"azaleajs/internal/js/jsonv"
)

func parseGoalText(t *testing.T, text string) JSONGoal {
	t.Helper()
	goal, err := ParseGoal(jsonv.ParseOrNull(text))
	if err != nil {
		t.Fatal(err)
	}
	return goal
}

func TestNearAndComposites(t *testing.T) {
	near := parseGoalText(t, `{"type":"near","x":10,"y":64,"z":10,"range":2}`)
	if !near.Success(core.BlockPos{X: 11, Y: 64, Z: 10}) {
		t.Error("near: 11 64 10 is within 2")
	}
	if near.Success(core.BlockPos{X: 14, Y: 64, Z: 10}) {
		t.Error("near: 14 64 10 is not within 2")
	}
	anyGoal := parseGoalText(t, `{"type":"any","goals":[{"type":"block","x":0,"y":0,"z":0},{"type":"y","y":70}]}`)
	if !anyGoal.Success(core.BlockPos{X: 5, Y: 70, Z: 5}) {
		t.Error("any: y 70")
	}
	invert := parseGoalText(t, `{"type":"invert","goal":{"type":"nearXZ","x":0,"z":0,"range":4}}`)
	if invert.Success(core.BlockPos{X: 1, Z: 1}) {
		t.Error("invert: 1 0 1 is near")
	}
	if !invert.Success(core.BlockPos{X: 10, Z: 1}) {
		t.Error("invert: 10 0 1 is not near")
	}
}

func TestGoalErrors(t *testing.T) {
	for text, want := range map[string]string{
		`{"type":"block","x":1}`:      "goal needs a number `y`: {\"type\":\"block\",\"x\":1}",
		`{"type":"what"}`:             "unknown goal type `what`",
		`{"type":"any"}`:              "any goal needs `goals`",
		`{"type":"invert"}`:           "invert goal needs `goal`",
		`{"type":"invert","goal":{}}`: "unknown goal type ``",
	} {
		_, err := ParseGoal(jsonv.ParseOrNull(text))
		if err == nil || err.Error() != want {
			t.Errorf("%s: got %v, want %s", text, err, want)
		}
	}
}
