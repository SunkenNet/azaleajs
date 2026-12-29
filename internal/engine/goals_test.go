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

// TestNearXZForTheDeadEnd checks what the pathfinder's proof that a goal is
// out of reach takes for granted about it.
func TestNearXZForTheDeadEnd(t *testing.T) {
	for _, text := range []string{
		`{"type":"nearXZ","x":-3,"z":8,"range":0}`, `{"type":"nearXZ","x":4.7,"z":-2.2,"range":3}`, `{"type":"nearXZ","x":0,"z":0,"range":6.5}`,
	} {
		goal := parseGoalText(t, text).(NearXZGoal)
		for _, h := range []float32{0, 5, 17, 30} {
			box := goal.Within(h)
			for x := int32(-20); x <= 20; x++ {
				for z := int32(-20); z <= 20; z++ {
					n := core.BlockPos{X: x, Y: 64, Z: z}
					inside := x >= box.Lo.X && x <= box.Hi.X && z >= box.Lo.Z && z <= box.Hi.Z && box.Lo.Y <= 64 && box.Hi.Y >= 64
					if !inside && (goal.Success(n) || goal.Heuristic(n) < h) {
						t.Fatalf("%s within %v is %+v, which leaves out %v", text, h, box, n)
					}
					if goal.Floor(n) > goal.Heuristic(n) {
						t.Fatalf("%s: the floor of %v is above its heuristic", text, n)
					}
				}
			}
		}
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
