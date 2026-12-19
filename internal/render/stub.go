//go:build !render

package render

import "errors"

// Available reports whether this build has the renderer (built with -tags render).
const Available = false

// ErrNoRenderer is Run's error in a build without the renderer.
var ErrNoRenderer = errors.New("this build has no renderer: rebuild with `go build -tags render`")

// Run fails in a build without the renderer; see the render-tagged Run.
func Run(h *Handle) error {
	h.closed.Store(true)
	return ErrNoRenderer
}
