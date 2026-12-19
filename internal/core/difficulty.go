package core

import (
	"fmt"
	"slices"

	"azaleajs/internal/buf"
)

type Difficulty uint8

const (
	Peaceful Difficulty = iota
	Easy
	Normal
	Hard
)

var difficultyNames = [4]string{"peaceful", "easy", "normal", "hard"}

func (d Difficulty) Name() string   { return difficultyNames[d%4] }
func (d Difficulty) String() string { return d.Name() }
func (d Difficulty) ID() uint8      { return uint8(d) }

// DifficultyByID is Difficulty.byId, which wraps ids around.
func DifficultyByID(id uint8) Difficulty { return Difficulty(id % 4) }

type InvalidDifficultyError struct{ Name string }

func (e *InvalidDifficultyError) Error() string { return fmt.Sprintf("Invalid difficulty: %s", e.Name) }

func DifficultyFromName(name string) (Difficulty, error) {
	if i := slices.Index(difficultyNames[:], name); i >= 0 {
		return Difficulty(i), nil
	}
	return 0, &InvalidDifficultyError{Name: name}
}

func ReadDifficulty(r *buf.Reader) Difficulty { return DifficultyByID(r.U8()) }

func WriteDifficulty(w *buf.Writer, d Difficulty) { w.U8(d.ID()) }
