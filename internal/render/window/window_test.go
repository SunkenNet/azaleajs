//go:build render

package window

import (
	"encoding/binary"
	"testing"
)

func TestOpenRejectsEmptySize(t *testing.T) {
	if _, err := Open("empty", 0, 240); err == nil {
		t.Fatal("Open accepted a zero width")
	}
}

func TestKeyFromKeysym(t *testing.T) {
	cases := map[uint64]KeyCode{
		0xff09: KeyTab, 0xff1b: KeyEscape,
		0xffbe: KeyF1, 0xffbf: KeyF2, 0xffc0: KeyF3, 0xffc1: KeyF4, 0xffc2: KeyF5,
		'w': KeyW, 'W': KeyW, 'a': KeyA, 'A': KeyA, 's': KeyS, 'S': KeyS, 'd': KeyD, 'D': KeyD,
		0xff52: KeyUp, 0xff54: KeyDown, 0xff51: KeyLeft, 0xff53: KeyRight,
		' ': KeySpace, 0xffe1: KeyShiftLeft, 0xffe2: KeyShiftRight,
		'q': KeyUnknown, 0xffc3: KeyUnknown, 0: KeyUnknown,
	}
	for keysym, want := range cases {
		if got := keyFromKeysym(keysym); got != want {
			t.Errorf("keyFromKeysym(%#x) = %v, want %v", keysym, got, want)
		}
	}
}

func TestKeyFromVirtualKey(t *testing.T) {
	leftShift := uintptr(0x2a) << 16
	rightShift := uintptr(scancodeRightShift) << 16
	cases := []struct {
		vk, lParam uintptr
		want       KeyCode
	}{
		{vkTab, 0, KeyTab}, {vkEscape, 0, KeyEscape},
		{vkF1, 0, KeyF1}, {vkF2, 0, KeyF2}, {vkF3, 0, KeyF3}, {vkF4, 0, KeyF4}, {vkF5, 0, KeyF5},
		{'W', 0, KeyW}, {'A', 0, KeyA}, {'S', 0, KeyS}, {'D', 0, KeyD},
		{vkUp, 0, KeyUp}, {vkDown, 0, KeyDown}, {vkLeft, 0, KeyLeft}, {vkRight, 0, KeyRight},
		{vkSpace, 0, KeySpace},
		{vkShift, leftShift, KeyShiftLeft}, {vkShift, rightShift, KeyShiftRight},
		{vkLShift, 0, KeyShiftLeft}, {vkRShift, 0, KeyShiftRight},
		{vkF10, 0, KeyUnknown}, {'Q', 0, KeyUnknown},
	}
	for _, c := range cases {
		if got := keyFromVirtualKey(c.vk, c.lParam); got != c.want {
			t.Errorf("keyFromVirtualKey(%#x, %#x) = %v, want %v", c.vk, c.lParam, got, c.want)
		}
	}
}

func TestWin32MessageFields(t *testing.T) {
	if !keyWasDown(1<<30 | 1) {
		t.Error("bit 30 of lParam marks a repeat")
	}
	if keyWasDown(1) {
		t.Error("a first press is not a repeat")
	}
	if got := wheelLines(uintptr(120) << 16); got != 1 {
		t.Errorf("wheel away = %v, want 1", got)
	}
	if got := wheelLines(uintptr(0xffff-240+1) << 16); got != -2 {
		t.Errorf("wheel towards = %v, want -2", got)
	}
	if got := xButtonIndex(2 << 16); got != 4 {
		t.Errorf("XBUTTON2 = %d, want 4", got)
	}
	if got := xButtonIndex(1 << 16); got != 3 {
		t.Errorf("XBUTTON1 = %d, want 3", got)
	}
	if w, h := lowWord(0x00f0_0140), highWord(0x00f0_0140); w != 320 || h != 240 {
		t.Errorf("WM_SIZE lParam = %dx%d, want 320x240", w, h)
	}
}

func TestDecodeRawMouse(t *testing.T) {
	for _, headerSize := range []int{16, 24} {
		buf := make([]byte, headerSize+24)
		binary.LittleEndian.PutUint32(buf, rimTypeMouse)
		binary.LittleEndian.PutUint16(buf[headerSize:], mouseMoveAbsolute)
		binary.LittleEndian.PutUint32(buf[headerSize+12:], uint32(0xfffffffd))
		binary.LittleEndian.PutUint32(buf[headerSize+16:], 7)
		got, ok := decodeRawMouse(buf, headerSize)
		if !ok || got != (rawMouse{flags: mouseMoveAbsolute, x: -3, y: 7}) {
			t.Errorf("header %d: decodeRawMouse = %+v, %v", headerSize, got, ok)
		}
		binary.LittleEndian.PutUint32(buf, 1)
		if _, ok := decodeRawMouse(buf, headerSize); ok {
			t.Errorf("header %d: a keyboard record decoded as a mouse", headerSize)
		}
	}
	if _, ok := decodeRawMouse(make([]byte, 30), 24); ok {
		t.Error("a short buffer decoded")
	}
	if got := absoluteToPixels(65535, 1920); got != 1920 {
		t.Errorf("absoluteToPixels(65535, 1920) = %v", got)
	}
}

func xEventBuffer(kind int32) []byte {
	raw := make([]byte, xEventSize)
	binary.NativeEndian.PutUint32(raw[xOffType:], uint32(kind))
	binary.NativeEndian.PutUint64(raw[xOffSerial:], 77)
	binary.NativeEndian.PutUint64(raw[xOffWindow:], 0x400001)
	return raw
}

func TestDecodeXKeyAndPointerEvents(t *testing.T) {
	raw := xEventBuffer(xMotionNotify)
	binary.NativeEndian.PutUint64(raw[xOffPointerTime:], 123456)
	binary.NativeEndian.PutUint32(raw[xOffPointerX:], uint32(0xfffffff6))
	binary.NativeEndian.PutUint32(raw[xOffPointerY:], 25)
	binary.NativeEndian.PutUint32(raw[xOffPointerDetail:], 38)
	got := decodeXEvent(raw)
	want := xEventFields{kind: xMotionNotify, serial: 77, window: 0x400001, time: 123456, x: -10, y: 25, detail: 38}
	if got != want {
		t.Errorf("decodeXEvent = %+v, want %+v", got, want)
	}
}

func TestDecodeXConfigureAndClientMessage(t *testing.T) {
	raw := xEventBuffer(xConfigureNotify)
	binary.NativeEndian.PutUint64(raw[xOffConfigureWindow:], 0x400002)
	binary.NativeEndian.PutUint32(raw[xOffConfigureWidth:], 640)
	binary.NativeEndian.PutUint32(raw[xOffConfigureHeight:], 480)
	configure := decodeXEvent(raw)
	if configure.window != 0x400002 || configure.width != 640 || configure.height != 480 {
		t.Errorf("ConfigureNotify = %+v", configure)
	}

	raw = xEventBuffer(xClientMessage)
	binary.NativeEndian.PutUint64(raw[xOffMessageType:], 301)
	binary.NativeEndian.PutUint32(raw[48:], 32)
	binary.NativeEndian.PutUint64(raw[xOffMessageData:], 302)
	message := decodeXEvent(raw)
	if message.messageType != 301 || message.messageData0 != 302 {
		t.Errorf("ClientMessage = %+v", message)
	}

	raw = xEventBuffer(xFocusOut)
	binary.NativeEndian.PutUint32(raw[xOffFocusMode:], xNotifyGrab)
	if focus := decodeXEvent(raw); !isGrabFocusChange(focus.focusMode) {
		t.Errorf("FocusOut from a grab = %+v", focus)
	}
}

func TestXButtonEvent(t *testing.T) {
	cases := []struct {
		button  uint32
		pressed bool
		want    Event
		ok      bool
	}{
		{1, true, MouseButton{Button: 0, Pressed: true}, true},
		{2, false, MouseButton{Button: 2, Pressed: false}, true},
		{3, true, MouseButton{Button: 1, Pressed: true}, true},
		{4, true, MouseWheel{Lines: 1}, true},
		{5, true, MouseWheel{Lines: -1}, true},
		{4, false, MouseWheel{Lines: 1}, false},
		{8, true, MouseButton{Button: 3, Pressed: true}, true},
		{9, false, MouseButton{Button: 4, Pressed: false}, true},
		{6, true, nil, false},
	}
	for _, c := range cases {
		got, ok := xButtonEvent(c.button, c.pressed)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("xButtonEvent(%d, %v) = %#v, %v; want %#v, %v", c.button, c.pressed, got, ok, c.want, c.ok)
		}
	}
}

func TestIsAutoRepeatPair(t *testing.T) {
	release := xEventFields{kind: xKeyRelease, window: 9, detail: 25, time: 1000}
	repeat := xEventFields{kind: xKeyPress, window: 9, detail: 25, time: 1001}
	if !isAutoRepeatPair(release, repeat) {
		t.Error("a press of the same key right after its release is a repeat")
	}
	for name, next := range map[string]xEventFields{
		"other key":   {kind: xKeyPress, window: 9, detail: 38, time: 1000},
		"later":       {kind: xKeyPress, window: 9, detail: 25, time: 1100},
		"earlier":     {kind: xKeyPress, window: 9, detail: 25, time: 999},
		"not a press": {kind: xKeyRelease, window: 9, detail: 25, time: 1000},
	} {
		if isAutoRepeatPair(release, next) {
			t.Errorf("%s counted as a repeat", name)
		}
	}
}

func TestAppendKeyDropsUnknownKeys(t *testing.T) {
	events := appendKey(nil, KeyUnknown, true, false)
	events = appendKey(events, KeyW, true, true)
	if len(events) != 1 || events[0] != (Key{Code: KeyW, Pressed: true, Repeat: true}) {
		t.Errorf("appendKey = %#v", events)
	}
}
