package shell

import (
	"bytes"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type keyCode uint8

const (
	keyNone keyCode = iota
	keyChar
	keyEnter
	keyTab
	keyBackTab
	keyBackspace
	keyDelete
	keyInsert
	keyLeft
	keyRight
	keyUp
	keyDown
	keyHome
	keyEnd
	keyPageUp
	keyPageDown
	keyEsc
)

type key struct {
	code  keyCode
	char  rune
	ctrl  bool
	alt   bool
	shift bool
}

type inputEvent struct {
	key     key
	paste   string
	isPaste bool
}

// escWait is how long a lone ESC waits for the rest of a sequence before it is the Esc key.
const escWait = 50 * time.Millisecond

var (
	pasteStart = []byte("\x1b[200~")
	pasteEnd   = []byte("\x1b[201~")
)

type parseStatus uint8

const (
	parsed parseStatus = iota
	incomplete
	skipped
)

// decode reads as many whole events from data as it can and returns what is left: a sequence cut short, unless
// flush says no more of it is coming.
func decode(data []byte, flush bool) ([]inputEvent, []byte) {
	var events []inputEvent
	for len(data) > 0 {
		event, size, status := parseEvent(data)
		switch status {
		case incomplete:
			if !flush || bytes.HasPrefix(data, pasteStart) {
				return events, data
			}
			if data[0] == 0x1b {
				events = append(events, inputEvent{key: key{code: keyEsc}})
			}
			data = data[1:]
		case skipped:
			data = data[size:]
		case parsed:
			events = append(events, event)
			data = data[size:]
		}
	}
	return events, nil
}

func keyEvent(k key) inputEvent {
	return inputEvent{key: k}
}

func parseEvent(data []byte) (inputEvent, int, parseStatus) {
	if data[0] != 0x1b {
		k, size, status := parsePlain(data)
		return keyEvent(k), size, status
	}
	if len(data) == 1 {
		return inputEvent{}, 0, incomplete
	}
	switch data[1] {
	case '[':
		return parseCSI(data)
	case 'O':
		if len(data) < 3 {
			return inputEvent{}, 0, incomplete
		}
		code := finalKeys[data[2]]
		if code == keyNone {
			return inputEvent{}, 3, skipped
		}
		return keyEvent(key{code: code}), 3, parsed
	case 0x1b:
		return keyEvent(key{code: keyEsc}), 1, parsed
	}
	k, size, status := parsePlain(data[1:])
	if status != parsed {
		return inputEvent{}, size + 1, status
	}
	k.alt = true
	return keyEvent(k), size + 1, parsed
}

func parsePlain(data []byte) (key, int, parseStatus) {
	b := data[0]
	switch {
	case b == '\r' || b == '\n':
		return key{code: keyEnter}, 1, parsed
	case b == '\t':
		return key{code: keyTab}, 1, parsed
	case b == 0x7f || b == 0x08:
		return key{code: keyBackspace}, 1, parsed
	case b == 0:
		return key{code: keyChar, char: ' ', ctrl: true}, 1, parsed
	case b >= 0x01 && b <= 0x1a:
		return key{code: keyChar, char: rune('a' + b - 1), ctrl: true}, 1, parsed
	case b >= 0x1c && b <= 0x1f:
		return key{code: keyChar, char: rune('4' + b - 0x1c), ctrl: true}, 1, parsed
	case b == 0x1b:
		return key{code: keyEsc}, 1, parsed
	}
	if !utf8.FullRune(data) {
		return key{}, 0, incomplete
	}
	r, size := utf8.DecodeRune(data)
	if r == utf8.RuneError && size == 1 {
		return key{}, 1, skipped
	}
	return key{code: keyChar, char: r, shift: r >= 'A' && r <= 'Z'}, size, parsed
}

// finalKeys are the keys of CSI and SS3 sequences by their final byte, tildeKeys those of CSI <number> ~.
var (
	finalKeys = map[byte]keyCode{'A': keyUp, 'B': keyDown, 'C': keyRight, 'D': keyLeft, 'H': keyHome, 'F': keyEnd}
	tildeKeys = map[int]keyCode{1: keyHome, 7: keyHome, 2: keyInsert, 3: keyDelete, 4: keyEnd, 8: keyEnd, 5: keyPageUp,
		6: keyPageDown}
)

func parseCSI(data []byte) (inputEvent, int, parseStatus) {
	if bytes.HasPrefix(data, pasteStart) {
		end := bytes.Index(data[len(pasteStart):], pasteEnd)
		if end < 0 {
			return inputEvent{}, 0, incomplete
		}
		text := string(data[len(pasteStart) : len(pasteStart)+end])
		return inputEvent{paste: text, isPaste: true}, len(pasteStart) + end + len(pasteEnd), parsed
	}
	at := 2
	for at < len(data) && (data[at] < 0x40 || data[at] > 0x7e) {
		at++
	}
	if at >= len(data) {
		return inputEvent{}, 0, incomplete
	}
	size := at + 1
	final := data[at]
	params := strings.Split(string(data[2:at]), ";")
	number := func(index, fallback int) int {
		if index >= len(params) || params[index] == "" {
			return fallback
		}
		value, err := strconv.Atoi(params[index])
		if err != nil {
			return fallback
		}
		return value
	}
	var code keyCode
	switch final {
	case 'Z':
		return keyEvent(key{code: keyBackTab, shift: true}), size, parsed
	case '~':
		code = tildeKeys[number(0, 0)]
	default:
		code = finalKeys[final]
	}
	if code == keyNone {
		return inputEvent{}, size, skipped
	}
	bits := number(1, 1) - 1
	return keyEvent(key{code: code, shift: bits&1 != 0, alt: bits&2 != 0, ctrl: bits&4 != 0}), size, parsed
}

// readInput turns the terminal's bytes into events until the reader ends or done closes.
func readInput(reader io.Reader, events chan<- inputEvent, done <-chan struct{}) {
	chunks := make(chan []byte)
	go func() {
		defer close(chunks)
		buffer := make([]byte, 4096)
		for {
			n, err := reader.Read(buffer)
			if n > 0 {
				select {
				case chunks <- append([]byte(nil), buffer[:n]...):
				case <-done:
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	send := func(list []inputEvent) bool {
		for _, event := range list {
			select {
			case events <- event:
			case <-done:
				return false
			}
		}
		return true
	}
	var pending []byte
	for {
		var chunk []byte
		var ok bool
		if len(pending) > 0 {
			timer := time.NewTimer(escWait)
			select {
			case chunk, ok = <-chunks:
				timer.Stop()
			case <-timer.C:
				var list []inputEvent
				list, pending = decode(pending, true)
				if !send(list) {
					return
				}
				continue
			case <-done:
				timer.Stop()
				return
			}
		} else {
			select {
			case chunk, ok = <-chunks:
			case <-done:
				return
			}
		}
		if !ok {
			return
		}
		pending = append(pending, chunk...)
		var list []inputEvent
		list, pending = decode(pending, false)
		if !send(list) {
			return
		}
	}
}
