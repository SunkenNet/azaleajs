//go:build render

package window

import "encoding/binary"

const (
	xKeyPress        = 2
	xKeyRelease      = 3
	xButtonPress     = 4
	xButtonRelease   = 5
	xMotionNotify    = 6
	xFocusIn         = 9
	xFocusOut        = 10
	xConfigureNotify = 22
	xClientMessage   = 33
)

const (
	xNotifyGrab   = 1
	xNotifyUngrab = 2
)

// Offsets into the 192-byte XEvent union for LP64 (amd64, arm64). Every member starts with
// int type, unsigned long serial, Bool send_event, Display *display, Window window, so each
// 8-byte field after a leading int is padded to an 8-byte boundary.
const (
	xEventSize          = 192
	xOffType            = 0
	xOffSerial          = 8
	xOffWindow          = 32
	xOffPointerTime     = 56
	xOffPointerX        = 64
	xOffPointerY        = 68
	xOffPointerDetail   = 84
	xOffFocusMode       = 40
	xOffConfigureWindow = 40
	xOffConfigureWidth  = 56
	xOffConfigureHeight = 60
	xOffMessageType     = 40
	xOffMessageData     = 56
)

const xAutoRepeatSlackMillis = 20

type xEventFields struct {
	kind         int32
	serial       uint64
	window       uint64
	time         uint64
	x, y         int32
	detail       uint32
	focusMode    int32
	width        uint32
	height       uint32
	messageType  uint64
	messageData0 uint64
}

func decodeXEvent(raw []byte) xEventFields {
	order := binary.NativeEndian
	fields := xEventFields{
		kind:   int32(order.Uint32(raw[xOffType:])),
		serial: order.Uint64(raw[xOffSerial:]),
		window: order.Uint64(raw[xOffWindow:]),
	}
	switch fields.kind {
	case xKeyPress, xKeyRelease, xButtonPress, xButtonRelease, xMotionNotify:
		fields.time = order.Uint64(raw[xOffPointerTime:])
		fields.x = int32(order.Uint32(raw[xOffPointerX:]))
		fields.y = int32(order.Uint32(raw[xOffPointerY:]))
		fields.detail = order.Uint32(raw[xOffPointerDetail:])
	case xFocusIn, xFocusOut:
		fields.focusMode = int32(order.Uint32(raw[xOffFocusMode:]))
	case xConfigureNotify:
		fields.window = order.Uint64(raw[xOffConfigureWindow:])
		fields.width = uint32(max(int32(order.Uint32(raw[xOffConfigureWidth:])), 0))
		fields.height = uint32(max(int32(order.Uint32(raw[xOffConfigureHeight:])), 0))
	case xClientMessage:
		fields.messageType = order.Uint64(raw[xOffMessageType:])
		fields.messageData0 = order.Uint64(raw[xOffMessageData:])
	}
	return fields
}

func keyFromKeysym(keysym uint64) KeyCode {
	switch keysym {
	case 0xff09:
		return KeyTab
	case 0xff1b:
		return KeyEscape
	case 0xffbe:
		return KeyF1
	case 0xffbf:
		return KeyF2
	case 0xffc0:
		return KeyF3
	case 0xffc1:
		return KeyF4
	case 0xffc2:
		return KeyF5
	case 'w', 'W':
		return KeyW
	case 'a', 'A':
		return KeyA
	case 's', 'S':
		return KeyS
	case 'd', 'D':
		return KeyD
	case 0xff52:
		return KeyUp
	case 0xff54:
		return KeyDown
	case 0xff51:
		return KeyLeft
	case 0xff53:
		return KeyRight
	case ' ':
		return KeySpace
	case 0xffe1:
		return KeyShiftLeft
	case 0xffe2:
		return KeyShiftRight
	}
	return KeyUnknown
}

func xButtonEvent(button uint32, pressed bool) (Event, bool) {
	switch button {
	case 1:
		return MouseButton{Button: 0, Pressed: pressed}, true
	case 2:
		return MouseButton{Button: 2, Pressed: pressed}, true
	case 3:
		return MouseButton{Button: 1, Pressed: pressed}, true
	case 4:
		return MouseWheel{Lines: 1}, pressed
	case 5:
		return MouseWheel{Lines: -1}, pressed
	case 8:
		return MouseButton{Button: 3, Pressed: pressed}, true
	case 9:
		return MouseButton{Button: 4, Pressed: pressed}, true
	}
	return nil, false
}

// Without detectable auto-repeat the server sends a release and a press with (nearly) the same
// timestamp for every repeat; GLFW uses the same 20 ms slack because the timestamps can differ.
func isAutoRepeatPair(release, next xEventFields) bool {
	return next.kind == xKeyPress &&
		next.window == release.window &&
		next.detail == release.detail &&
		next.time-release.time < xAutoRepeatSlackMillis
}

func isGrabFocusChange(mode int32) bool {
	return mode == xNotifyGrab || mode == xNotifyUngrab
}
