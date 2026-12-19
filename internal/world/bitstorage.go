package world

import (
	"fmt"
	"iter"
)

// divideMagic replaces the division by values-per-long in cellIndex with a
// multiply and shifts. The table is vanilla's SimpleBitStorage.MAGIC, one row
// per values-per-long from 1 to 64.
var divideMagic = [64]struct {
	mul, add uint32
	shift    uint8
}{
	{0xFFFFFFFF, 0xFFFFFFFF, 0},
	{0x80000000, 0x00000000, 0},
	{0x55555555, 0x55555555, 0},
	{0x80000000, 0x00000000, 1},
	{0x33333333, 0x33333333, 0},
	{0x2AAAAAAA, 0x2AAAAAAA, 0},
	{0x24924924, 0x24924924, 0},
	{0x80000000, 0x00000000, 2},
	{0x1C71C71C, 0x1C71C71C, 0},
	{0x19999999, 0x19999999, 0},
	{0x1745D174, 0x1745D174, 0},
	{0x15555555, 0x15555555, 0},
	{0x13B13B13, 0x13B13B13, 0},
	{0x12492492, 0x12492492, 0},
	{0x11111111, 0x11111111, 0},
	{0x80000000, 0x00000000, 3},
	{0x0F0F0F0F, 0x0F0F0F0F, 0},
	{0x0E38E38E, 0x0E38E38E, 0},
	{0x0D79435E, 0x0D79435E, 0},
	{0x0CCCCCCC, 0x0CCCCCCC, 0},
	{0x0C30C30C, 0x0C30C30C, 0},
	{0x0BA2E8BA, 0x0BA2E8BA, 0},
	{0x0B21642C, 0x0B21642C, 0},
	{0x0AAAAAAA, 0x0AAAAAAA, 0},
	{0x0A3D70A3, 0x0A3D70A3, 0},
	{0x09D89D89, 0x09D89D89, 0},
	{0x097B425E, 0x097B425E, 0},
	{0x09249249, 0x09249249, 0},
	{0x08D3DCB0, 0x08D3DCB0, 0},
	{0x08888888, 0x08888888, 0},
	{0x08421084, 0x08421084, 0},
	{0x80000000, 0x00000000, 4},
	{0x07C1F07C, 0x07C1F07C, 0},
	{0x07878787, 0x07878787, 0},
	{0x07507507, 0x07507507, 0},
	{0x071C71C7, 0x071C71C7, 0},
	{0x06EB3E45, 0x06EB3E45, 0},
	{0x06BCA1AF, 0x06BCA1AF, 0},
	{0x06906906, 0x06906906, 0},
	{0x06666666, 0x06666666, 0},
	{0x063E7063, 0x063E7063, 0},
	{0x06186186, 0x06186186, 0},
	{0x05F417D0, 0x05F417D0, 0},
	{0x05D1745D, 0x05D1745D, 0},
	{0x05B05B05, 0x05B05B05, 0},
	{0x0590B216, 0x0590B216, 0},
	{0x0572620A, 0x0572620A, 0},
	{0x05555555, 0x05555555, 0},
	{0x05397829, 0x05397829, 0},
	{0x051EB851, 0x051EB851, 0},
	{0x05050505, 0x05050505, 0},
	{0x04EC4EC4, 0x04EC4EC4, 0},
	{0x04D4873E, 0x04D4873E, 0},
	{0x04BDA12F, 0x04BDA12F, 0},
	{0x04A7904A, 0x04A7904A, 0},
	{0x04924924, 0x04924924, 0},
	{0x047DC11F, 0x047DC11F, 0},
	{0x0469EE58, 0x0469EE58, 0},
	{0x0456C797, 0x0456C797, 0},
	{0x04444444, 0x04444444, 0},
	{0x04325C53, 0x04325C53, 0},
	{0x04210842, 0x04210842, 0},
	{0x04104104, 0x04104104, 0},
	{0x80000000, 0x00000000, 5},
}

// BitStorage is vanilla's SimpleBitStorage: size entries of bits bits each,
// packed into longs from the least significant bit, with no entry spanning
// two longs. A storage with no longs holds only zeros, as ZeroBitStorage.
type BitStorage struct {
	data          []uint64
	mask          uint64
	divideMul     uint64
	divideAdd     uint64
	size          int
	valuesPerLong int
	bits          uint8
	divideShift   uint8
}

type InvalidLengthError struct{ Got, Expected int }

func (e *InvalidLengthError) Error() string {
	return fmt.Sprintf("Invalid length given for storage, got: %d, but expected: %d", e.Got, e.Expected)
}

func BitStorageLength(bits, size int) int {
	if bits == 0 {
		return 0
	}
	valuesPerLong := 64 / bits
	return (size + valuesPerLong - 1) / valuesPerLong
}

// NewBitStorage makes a storage of size entries. A nil data starts it zeroed;
// otherwise data is used in place and must have BitStorageLength longs,
// except that an empty data makes a zero-bit storage whatever bits is.
func NewBitStorage(bits, size int, data []uint64) (BitStorage, error) {
	if bits == 0 || (data != nil && len(data) == 0) {
		return BitStorage{bits: uint8(bits), size: size}, nil
	}
	if bits < 0 || bits > 32 {
		return BitStorage{}, fmt.Errorf("bits per entry must be between 1 and 32, got %d", bits)
	}
	valuesPerLong := 64 / bits
	expected := (size + valuesPerLong - 1) / valuesPerLong
	if data == nil {
		data = make([]uint64, expected)
	} else if len(data) != expected {
		return BitStorage{}, &InvalidLengthError{Got: len(data), Expected: expected}
	}
	magic := divideMagic[valuesPerLong-1]
	return BitStorage{
		data:          data,
		mask:          1<<bits - 1,
		divideMul:     uint64(magic.mul),
		divideAdd:     uint64(magic.add),
		size:          size,
		valuesPerLong: valuesPerLong,
		bits:          uint8(bits),
		divideShift:   magic.shift,
	}, nil
}

func (s *BitStorage) cellIndex(index int) int {
	return int((uint64(index)*s.divideMul + s.divideAdd) >> 32 >> s.divideShift)
}

func (s *BitStorage) Get(index int) uint64 {
	if uint(index) >= uint(s.size) {
		panic(fmt.Sprintf("Index %d out of bounds (must be less than %d)", index, s.size))
	}
	if len(s.data) == 0 {
		return 0
	}
	cell := s.cellIndex(index)
	bit := uint(index-cell*s.valuesPerLong) * uint(s.bits)
	return s.data[cell] >> bit & s.mask
}

func (s *BitStorage) GetAndSet(index int, value uint64) uint64 {
	if len(s.data) == 0 {
		return 0
	}
	cell := s.cellIndex(index)
	bit := uint(index-cell*s.valuesPerLong) * uint(s.bits)
	word := s.data[cell]
	s.data[cell] = word&^(s.mask<<bit) | (value&s.mask)<<bit
	return word >> bit & s.mask
}

func (s *BitStorage) Set(index int, value uint64) {
	if len(s.data) == 0 {
		return
	}
	cell := s.cellIndex(index)
	bit := uint(index-cell*s.valuesPerLong) * uint(s.bits)
	s.data[cell] = s.data[cell]&^(s.mask<<bit) | (value&s.mask)<<bit
}

func (s *BitStorage) Size() int { return s.size }

func (s *BitStorage) Bits() int { return int(s.bits) }

func (s *BitStorage) Data() []uint64 { return s.data }

func (s *BitStorage) All() iter.Seq2[int, uint64] {
	return func(yield func(int, uint64) bool) {
		for i := range s.size {
			if !yield(i, s.Get(i)) {
				return
			}
		}
	}
}

func (s BitStorage) Clone() BitStorage {
	if s.data != nil {
		s.data = append([]uint64(nil), s.data...)
	}
	return s
}
