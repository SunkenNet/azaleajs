package core

import "azaleajs/internal/buf"

// ObjectiveCriteria is how a scoreboard objective renders its scores.
type ObjectiveCriteria int32

const (
	ObjectiveInteger ObjectiveCriteria = iota
	ObjectiveHearts
)

func (c ObjectiveCriteria) String() string {
	if c == ObjectiveHearts {
		return "hearts"
	}
	return "integer"
}

func ReadObjectiveCriteria(r *buf.Reader) ObjectiveCriteria {
	return readEnum[ObjectiveCriteria](r, 2)
}

func WriteObjectiveCriteria(w *buf.Writer, c ObjectiveCriteria) { writeEnum(w, c) }
