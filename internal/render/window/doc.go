// Package window opens the native window the Vulkan renderer draws into, without cgo.
//
// On Linux (amd64, arm64) it speaks X11 through libX11.so.6, loaded at run time with purego; Wayland
// sessions are served through XWayland, and a native Wayland backend is out of scope. On Windows it uses
// Win32 through the syscall package. Every other system, macOS included, gets an error from Open: run
// the renderer headless there with AZALEAJS_RENDER_HEADLESS=1.
//
// The package is only built with the render build tag; without it the package is empty.
//
// Threading: Open and every method of the Window it returns must run on one goroutine that has called
// runtime.LockOSThread beforehand. Win32 delivers a window's messages only to the thread that created
// it, and the Xlib display connection is not shared with other goroutines.
//
// Events: MouseButton.Button is 0 left, 1 right, 2 middle, 3 back, 4 forward. MouseWheel.Lines is
// positive when the wheel turns away from the user. MouseMotion carries relative motion and is reported
// only while the cursor is grabbed with SetCursorGrab. Losing focus releases every held key, so a
// renderer never sees a key stuck down.
package window
