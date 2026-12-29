package engine

import (
	"fmt"
	"math"

	"azaleajs/internal/core"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/pathfinder"
)

type JSONGoal interface {
	pathfinder.Goal
	isJSONGoal()
}

type BlockGoal struct{ pathfinder.BlockPosGoal }

type NearGoal struct{ pathfinder.RadiusGoal }

type NearXZGoal struct{ X, Z, Range float64 }

type XZGoal struct{ pathfinder.XZGoal }

type YGoal struct{ pathfinder.YGoal }

type InvertGoal struct{ Goal JSONGoal }

type AnyGoal struct{ Goals []JSONGoal }

type AllGoal struct{ Goals []JSONGoal }

func (BlockGoal) isJSONGoal()  {}
func (NearGoal) isJSONGoal()   {}
func (NearXZGoal) isJSONGoal() {}
func (XZGoal) isJSONGoal()     {}
func (YGoal) isJSONGoal()      {}
func (InvertGoal) isJSONGoal() {}
func (AnyGoal) isJSONGoal()    {}
func (AllGoal) isJSONGoal()    {}

// goalNumbers are the numbers a goal needs, in the order of keys; the first one missing is the error.
func goalNumbers(value jsonv.Value, keys ...string) ([]float64, error) {
	numbers := make([]float64, len(keys))
	for index, key := range keys {
		number, ok := jsonv.AsF64(jsonv.Get(value, key))
		if !ok {
			return nil, fmt.Errorf("goal needs a number `%s`: %s", key, jsonv.Display(value))
		}
		numbers[index] = number
	}
	return numbers, nil
}

func floorI32(value float64) int32 { return saturatingI32(math.Floor(value)) }

// saturatingI32 is Rust's `as i32` from a float: saturating, NaN to 0.
func saturatingI32(value float64) int32 {
	switch {
	case math.IsNaN(value):
		return 0
	case value >= math.MaxInt32:
		return math.MaxInt32
	case value <= math.MinInt32:
		return math.MinInt32
	}
	return int32(value)
}

func ParseGoal(value jsonv.Value) (JSONGoal, error) {
	kind, _ := jsonv.AsString(jsonv.Get(value, "type"))
	switch kind {
	case "block", "near":
		p, err := goalNumbers(value, "x", "y", "z")
		if err != nil {
			return nil, err
		}
		if kind == "block" {
			return BlockGoal{pathfinder.BlockPosGoal{Pos: core.BlockPos{X: floorI32(p[0]), Y: floorI32(p[1]), Z: floorI32(p[2])}}}, nil
		}
		center := core.Vec3{X: math.Floor(p[0]) + 0.5, Y: math.Floor(p[1]) + 0.5, Z: math.Floor(p[2]) + 0.5}
		radius := math.Max(f64Or(value, "range", 1), 0.5)
		return NearGoal{pathfinder.RadiusGoal{Pos: center, Radius: float32(radius)}}, nil
	case "nearXZ", "xz":
		p, err := goalNumbers(value, "x", "z")
		if err != nil {
			return nil, err
		}
		if kind == "xz" {
			return XZGoal{pathfinder.XZGoal{X: floorI32(p[0]), Z: floorI32(p[1])}}, nil
		}
		return NearXZGoal{X: math.Floor(p[0]) + 0.5, Z: math.Floor(p[1]) + 0.5, Range: math.Max(f64Or(value, "range", 1), 0.5)}, nil
	case "y":
		p, err := goalNumbers(value, "y")
		if err != nil {
			return nil, err
		}
		return YGoal{pathfinder.YGoal{Y: floorI32(p[0])}}, nil
	case "invert":
		inner := jsonv.Get(value, "goal")
		if _, ok := jsonField(value, "goal"); !ok {
			return nil, fmt.Errorf("invert goal needs `goal`")
		}
		goal, err := ParseGoal(inner)
		if err != nil {
			return nil, err
		}
		return InvertGoal{Goal: goal}, nil
	case "any", "all":
		list, ok := jsonv.AsArray(jsonv.Get(value, "goals"))
		if !ok {
			return nil, fmt.Errorf("%s goal needs `goals`", kind)
		}
		goals := make([]JSONGoal, 0, len(list))
		for _, item := range list {
			goal, err := ParseGoal(item)
			if err != nil {
				return nil, err
			}
			goals = append(goals, goal)
		}
		if kind == "any" {
			return AnyGoal{Goals: goals}, nil
		}
		return AllGoal{Goals: goals}, nil
	}
	return nil, fmt.Errorf("unknown goal type `%s`", kind)
}

// GoalTarget is where the goal is (Y NaN for a column), for the goals that have a point.
func GoalTarget(goal JSONGoal) (core.Vec3, bool) {
	switch goal := goal.(type) {
	case BlockGoal:
		return goal.Pos.Center(), true
	case NearGoal:
		return goal.Pos, true
	case NearXZGoal:
		return core.Vec3{X: goal.X, Y: math.NaN(), Z: goal.Z}, true
	case XZGoal:
		return core.Vec3{X: float64(goal.X) + 0.5, Y: math.NaN(), Z: float64(goal.Z) + 0.5}, true
	}
	return core.Vec3{}, false
}

// GoalReached is the pathfinder's test on the block a player standing at position is in.
func GoalReached(goal JSONGoal, position core.Vec3) bool {
	block := core.BlockPos{X: floorI32(position.X), Y: floorI32(position.Y + 0.1), Z: floorI32(position.Z)}
	return goal.Success(block)
}

func (g NearXZGoal) Heuristic(n core.BlockPos) float32 {
	return pathfinder.XZGoal{X: floorI32(g.X), Z: floorI32(g.Z)}.Heuristic(n)
}

func (g NearXZGoal) Success(n core.BlockPos) bool {
	center := n.Center()
	dx := center.X - g.X
	dz := center.Z - g.Z
	return dx*dx+dz*dz <= g.Range*g.Range
}

func (g NearXZGoal) Within(h float32) pathfinder.Box {
	return pathfinder.XZGoal{X: floorI32(g.X), Z: floorI32(g.Z)}.Within(max(h, float32(g.Range)*pathfinder.CostHeuristic))
}

func (g NearXZGoal) Floor(n core.BlockPos) float32 { return g.Heuristic(n) }

func (g InvertGoal) Heuristic(n core.BlockPos) float32 { return -g.Goal.Heuristic(n) }

func (g InvertGoal) Success(n core.BlockPos) bool { return !g.Goal.Success(n) }

func (g AnyGoal) Heuristic(n core.BlockPos) float32 {
	best := float32(math.Inf(1))
	for _, goal := range g.Goals {
		best = rustMinF32(best, goal.Heuristic(n))
	}
	return best
}

func (g AnyGoal) Success(n core.BlockPos) bool {
	for _, goal := range g.Goals {
		if goal.Success(n) {
			return true
		}
	}
	return false
}

func (g AllGoal) Heuristic(n core.BlockPos) float32 {
	var best float32
	for _, goal := range g.Goals {
		best = rustMaxF32(best, goal.Heuristic(n))
	}
	return best
}

func (g AllGoal) Success(n core.BlockPos) bool {
	for _, goal := range g.Goals {
		if !goal.Success(n) {
			return false
		}
	}
	return true
}

// rustMinF32 and rustMaxF32 are f32::min and f32::max: a NaN operand gives the other one.
func rustMinF32(a, b float32) float32 {
	switch {
	case a != a:
		return b
	case b != b:
		return a
	case b < a:
		return b
	}
	return a
}

func rustMaxF32(a, b float32) float32 {
	switch {
	case a != a:
		return b
	case b != b:
		return a
	case b > a:
		return b
	}
	return a
}
