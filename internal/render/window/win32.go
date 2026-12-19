//go:build render

package window

import "encoding/binary"

const (
	vkTab    = 0x09
	vkShift  = 0x10
	vkEscape = 0x1b
	vkSpace  = 0x20
	vkLeft   = 0x25
	vkUp     = 0x26
	vkRight  = 0x27
	vkDown   = 0x28
	vkF1     = 0x70
	vkF2     = 0x71
	vkF3     = 0x72
	vkF4     = 0x73
	vkF5     = 0x74
	vkF10    = 0x79
	vkLShift = 0xa0
	vkRShift = 0xa1
)

const scancodeRightShift = 0x36

const (
	rimTypeMouse        = 0
	mouseMoveAbsolute   = 0x01
	mouseVirtualDesktop = 0x02
)

type rawMouse struct {
	flags uint16
	x, y  int32
}

func keyFromVirtualKey(vk, lParam uintptr) KeyCode {
	switch vk {
	case vkTab:
		return KeyTab
	case vkEscape:
		return KeyEscape
	case vkF1:
		return KeyF1
	case vkF2:
		return KeyF2
	case vkF3:
		return KeyF3
	case vkF4:
		return KeyF4
	case vkF5:
		return KeyF5
	case 'W':
		return KeyW
	case 'A':
		return KeyA
	case 'S':
		return KeyS
	case 'D':
		return KeyD
	case vkUp:
		return KeyUp
	case vkDown:
		return KeyDown
	case vkLeft:
		return KeyLeft
	case vkRight:
		return KeyRight
	case vkSpace:
		return KeySpace
	case vkLShift:
		return KeyShiftLeft
	case vkRShift:
		return KeyShiftRight
	case vkShift:
		if keyScancode(lParam) == scancodeRightShift {
			return KeyShiftRight
		}
		return KeyShiftLeft
	}
	return KeyUnknown
}

func keyScancode(lParam uintptr) uint32 {
	return uint32(lParam>>16) & 0xff
}

func keyWasDown(lParam uintptr) bool {
	return lParam&(1<<30) != 0
}

func lowWord(value uintptr) uint32 {
	return uint32(value) & 0xffff
}

func highWord(value uintptr) uint32 {
	return uint32(value>>16) & 0xffff
}

func wheelLines(wParam uintptr) float64 {
	return float64(int16(highWord(wParam))) / 120
}

func xButtonIndex(wParam uintptr) int {
	if highWord(wParam) == 2 {
		return 4
	}
	return 3
}

// RAWINPUT is a RAWINPUTHEADER (24 bytes on 64-bit, 16 on 32-bit) followed by RAWMOUSE:
// usFlags at 0, the button union at 4, ulRawButtons at 8, lLastX at 12, lLastY at 16.
func decodeRawMouse(buf []byte, headerSize int) (rawMouse, bool) {
	if len(buf) < headerSize+20 || binary.LittleEndian.Uint32(buf) != rimTypeMouse {
		return rawMouse{}, false
	}
	mouse := buf[headerSize:]
	return rawMouse{
		flags: binary.LittleEndian.Uint16(mouse),
		x:     int32(binary.LittleEndian.Uint32(mouse[12:])),
		y:     int32(binary.LittleEndian.Uint32(mouse[16:])),
	}, true
}

func absoluteToPixels(normalized int32, extent int32) float64 {
	return float64(normalized) / 65535 * float64(extent)
}
