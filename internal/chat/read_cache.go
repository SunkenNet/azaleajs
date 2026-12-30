package chat

import (
	"sync"

	"azaleajs/internal/buf"
	"azaleajs/internal/nbt"
)

// Texts come again and again: in a crowd every tool that somebody holds says its name and its lore to everybody who sees
// them. A text never changes once it is read, so the bots of a process share those with the same bytes.
const (
	keptTexts     = 4096
	keptTextBytes = 4 << 20
	// A longer one is likelier a page of its own than a name.
	keptTextMax = 4096
)

type readTexts struct {
	mu    sync.RWMutex
	texts map[string]FormattedText
	bytes int
}

var known readTexts

func (k *readTexts) get(raw []byte) (FormattedText, bool) {
	k.mu.RLock()
	defer k.mu.RUnlock()
	t, ok := k.texts[string(raw)]
	return t, ok
}

func (k *readTexts) put(raw []byte, t FormattedText) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(k.texts) >= keptTexts || k.bytes+len(raw) > keptTextBytes {
		clear(k.texts)
		k.bytes = 0
	}
	if k.texts == nil {
		k.texts = map[string]FormattedText{}
	}
	if _, there := k.texts[string(raw)]; !there {
		k.bytes += len(raw)
	}
	k.texts[string(raw)] = t
}

// Read reads a component as azalea's AzBuf does: one unnamed NBT tag, read with simdnbt's borrowed reader (so nesting
// stops at 511 containers), then decoded. A bare End tag is empty text. A tag that is no component fails r.
//
// When the codec would write the component back differently, the tag read is kept with it for Write; see wireForm.
func Read(r *buf.Reader) FormattedText {
	ahead := *r
	start := r.Offset()
	nbt.SkipOptionalTagBorrowed(&ahead)
	if ahead.Err() != nil {
		return read(r)
	}
	raw := ahead.Since(start)
	if len(raw) > keptTextMax {
		return read(r)
	}
	if t, ok := known.get(raw); ok {
		*r = ahead
		return t
	}
	t := read(r)
	if r.Err() == nil {
		known.put(raw, t)
	}
	return t
}
