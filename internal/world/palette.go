package world

import (
	"fmt"
	"math/bits"
	"slices"

	"azaleajs/internal/block"
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
)

type PaletteKind uint8

const (
	SingleValue PaletteKind = iota
	Linear
	Hashmap
	Global
)

var paletteKindNames = [...]string{"SingleValue", "Linear", "Hashmap", "Global"}

func (k PaletteKind) String() string {
	if int(k) < len(paletteKindNames) {
		return paletteKindNames[k]
	}
	return fmt.Sprintf("PaletteKind(%d)", uint8(k))
}

type Strategy struct {
	sizeBits     uint8
	biomes       bool
	globalBits   uint8
	registrySize uint32
}

// BlockStateStrategy is 16x16x16 block states. Linear palettes are always
// stored at 4 bits, hashmap palettes at 5 to 8, and the global palette at
// ceil(log2(block state count)) bits, as the 26.3 client sizes them.
var BlockStateStrategy = Strategy{
	sizeBits:     4,
	globalBits:   uint8(core.CeilLog2(block.StateCount)),
	registrySize: block.StateCount,
}

// BiomeStrategy is 16x16x16 biomes over a biome registry of registrySize
// entries. Linear palettes take 1 to 4 bits, hashmap palettes 5 to 8; the global palette takes
// ceil(log2(registrySize)) bits. A registrySize of 0 is a registry this side
// does not know, whose global palette takes the bits the server sends.
func BiomeStrategy(registrySize int) Strategy {
	s := Strategy{sizeBits: 4, biomes: true, registrySize: uint32(max(registrySize, 0))}
	if registrySize > 0 {
		s.globalBits = uint8(core.CeilLog2(uint32(registrySize)))
	}
	return s
}

func (s Strategy) Entries() int { return 1 << (3 * s.sizeBits) }

func (s Strategy) configuration(bits uint8) (PaletteKind, uint8) {
	if s.biomes {
		switch {
		case bits == 0:
			return SingleValue, 0
		case bits <= 4:
			return Linear, bits
		case bits <= 8:
			return Hashmap, bits
		}
	} else {
		switch {
		case bits == 0:
			return SingleValue, 0
		case bits <= 4:
			return Linear, 4
		case bits <= 8:
			return Hashmap, bits
		}
	}
	if s.globalBits != 0 {
		return Global, s.globalBits
	}
	return Global, bits
}

type PalettedContainer[T ~uint32] struct {
	values   []T
	storage  BitStorage
	strategy Strategy
	kind     PaletteKind
}

func NewPalettedContainer[T ~uint32](strategy Strategy) PalettedContainer[T] {
	return NewSingleValueContainer[T](strategy, 0)
}

func NewSingleValueContainer[T ~uint32](strategy Strategy, value T) PalettedContainer[T] {
	return PalettedContainer[T]{
		values:   []T{value},
		storage:  BitStorage{size: strategy.Entries()},
		strategy: strategy,
		kind:     SingleValue,
	}
}

// ReadPalettedContainer reads the 26.3 wire form: a byte of bits per entry,
// the palette, then the packed longs with no length prefix, as many as the
// in-memory bits need.
func ReadPalettedContainer[T ~uint32](r *buf.Reader, strategy Strategy) PalettedContainer[T] {
	wireBits := r.U8()
	kind, memBits := strategy.configuration(wireBits)
	c := PalettedContainer[T]{strategy: strategy, kind: kind}
	switch kind {
	case SingleValue:
		c.values = []T{T(r.VarU32())}
	case Linear, Hashmap:
		limit := 1 << memBits
		if kind == Hashmap {
			limit = strategy.Entries()
		}
		n := r.LimitedLength(limit)
		if r.Err() != nil {
			return PalettedContainer[T]{}
		}
		c.values = make([]T, n)
		for i := range c.values {
			c.values[i] = T(r.VarU32())
		}
	}
	if r.Err() != nil {
		return PalettedContainer[T]{}
	}
	if err := c.checkPalette(); err != nil {
		r.Fail(err)
		return PalettedContainer[T]{}
	}
	longs := BitStorageLength(int(memBits), strategy.Entries())
	if r.Len() < longs*8 {
		r.Fail(&buf.EOFError{Attempted: longs * 8, Available: r.Len()})
		return PalettedContainer[T]{}
	}
	var data []uint64
	if longs > 0 {
		data = make([]uint64, longs)
		r.U64s(data)
	}
	storage, err := NewBitStorage(int(memBits), strategy.Entries(), data)
	if err != nil {
		r.Fail(err)
		return PalettedContainer[T]{}
	}
	c.storage = storage
	if kind == Global && !strategy.biomes {
		for i := range storage.size {
			if v := storage.Get(i); v >= uint64(strategy.registrySize) {
				r.Failf("Invalid block state %d (index %d) found in section.", v, i)
				return PalettedContainer[T]{}
			}
		}
	}
	return c
}

// checkPalette rejects block state palette entries past the registry, as
// vanilla's byIdOrThrow does; biome ids are not checked, as in azalea.
func (c *PalettedContainer[T]) checkPalette() error {
	if c.strategy.biomes {
		return nil
	}
	for _, v := range c.values {
		if uint32(v) >= c.strategy.registrySize {
			return fmt.Errorf("Invalid block state %d found in section palette.", v)
		}
	}
	return nil
}

func (c *PalettedContainer[T]) Write(w *buf.Writer) {
	w.U8(c.storage.bits)
	switch c.kind {
	case SingleValue:
		w.VarU32(uint32(c.values[0]))
	case Linear, Hashmap:
		w.Length(len(c.values))
		for _, v := range c.values {
			w.VarU32(uint32(v))
		}
	}
	for _, word := range c.storage.data {
		w.U64(word)
	}
}

func (c *PalettedContainer[T]) Kind() PaletteKind { return c.kind }

func (c *PalettedContainer[T]) BitsPerEntry() int { return int(c.storage.bits) }

// Palette is the palette's entries in id order, shared with the container;
// nil for the global palette.
func (c *PalettedContainer[T]) Palette() []T { return c.values }

func (c *PalettedContainer[T]) Storage() *BitStorage { return &c.storage }

func (c *PalettedContainer[T]) Strategy() Strategy { return c.strategy }

func (c *PalettedContainer[T]) MaybeHas(match func(T) bool) bool {
	if c.kind == Global {
		return true
	}
	return slices.ContainsFunc(c.values, match)
}

func (c *PalettedContainer[T]) IndexFromPos(x, y, z int) int {
	sb := c.strategy.sizeBits
	return (y<<sb|z)<<sb | x
}

func (c *PalettedContainer[T]) PosFromIndex(index int) (x, y, z int) {
	sb := c.strategy.sizeBits
	mask := 1<<sb - 1
	return index & mask, index >> sb >> sb & mask, index >> sb & mask
}

// Get is the value at index; it panics when index is out of bounds. An id the
// palette does not have reads as 0, as in azalea.
func (c *PalettedContainer[T]) Get(index int) T { return c.valueFor(c.storage.Get(index)) }

// GetRun is Get for the len(dst) entries from index on. It takes them out of
// their words in order, where Get works out each entry's word again.
func (c *PalettedContainer[T]) GetRun(index int, dst []T) {
	s := &c.storage
	if index < 0 || index+len(dst) > s.size {
		panic(fmt.Sprintf("Entries %d to %d out of bounds (must be less than %d)", index, index+len(dst), s.size))
	}
	if len(dst) == 0 {
		return
	}
	if len(s.data) == 0 {
		value := c.valueFor(0)
		for i := range dst {
			dst[i] = value
		}
		return
	}
	cell := s.cellIndex(index)
	left := s.valuesPerLong - (index - cell*s.valuesPerLong)
	word := s.data[cell] >> (uint(s.valuesPerLong-left) * uint(s.bits))
	for i := range dst {
		if left == 0 {
			cell++
			left = s.valuesPerLong
			word = s.data[cell]
		}
		dst[i] = c.valueFor(word & s.mask)
		word >>= s.bits
		left--
	}
}

func (c *PalettedContainer[T]) valueFor(id uint64) T {
	if c.kind == Global {
		return T(id)
	}
	if id < uint64(len(c.values)) {
		return c.values[id]
	}
	return 0
}

func (c *PalettedContainer[T]) Set(index int, value T) {
	id := c.idFor(value)
	c.storage.Set(index, uint64(id))
}

func (c *PalettedContainer[T]) GetAndSet(index int, value T) T {
	id := c.idFor(value)
	return c.valueFor(c.storage.GetAndSet(index, uint64(id)))
}

func (c *PalettedContainer[T]) idFor(value T) int {
	switch c.kind {
	case SingleValue:
		if c.values[0] == value {
			return 0
		}
		return c.onResize(1, value)
	case Linear, Hashmap:
		if i := slices.Index(c.values, value); i >= 0 {
			return i
		}
		if len(c.values) < 1<<c.storage.bits {
			c.values = append(c.values, value)
			return len(c.values) - 1
		}
		return c.onResize(c.storage.bits+1, value)
	}
	return int(value)
}

func (c *PalettedContainer[T]) onResize(wireBits uint8, value T) int {
	kind, memBits := c.strategy.configuration(wireBits)
	if kind == Global && c.strategy.globalBits == 0 {
		widest := uint32(value)
		for _, v := range c.values {
			widest = max(widest, uint32(v))
		}
		memBits = max(memBits, uint8(bits.Len32(widest)))
	}
	storage, _ := NewBitStorage(int(memBits), c.strategy.Entries(), nil)
	next := PalettedContainer[T]{storage: storage, strategy: c.strategy, kind: kind}
	if kind == Linear || kind == Hashmap {
		next.values = make([]T, 0, 1<<memBits)
	}
	if c.kind == SingleValue {
		next.storage.fillWith(uint64(next.idFor(c.values[0])))
	} else {
		for i := range c.storage.size {
			next.storage.Set(i, uint64(next.idFor(c.valueFor(c.storage.Get(i)))))
		}
	}
	*c = next
	return c.idFor(value)
}

func (s *BitStorage) fillWith(value uint64) {
	if value == 0 {
		return
	}
	for i := range s.size {
		s.Set(i, value)
	}
}

func (c PalettedContainer[T]) Clone() PalettedContainer[T] {
	c.values = slices.Clone(c.values)
	c.storage = c.storage.Clone()
	return c
}
