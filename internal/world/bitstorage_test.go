package world

import (
	"errors"
	"strconv"
	"testing"
)

func TestProtocolWikiExample(t *testing.T) {
	data := []uint64{1, 2, 2, 3, 4, 4, 5, 6, 6, 4, 8, 0, 7, 4, 3, 13, 15, 16, 9, 14, 10, 12, 0, 2}
	compact := []uint64{0x0020863148418841, 0x01018A7260F68C87}
	storage, err := NewBitStorage(5, len(data), compact)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range data {
		if got := storage.Get(i); got != want {
			t.Errorf("Get(%d) = %d, want %d", i, got, want)
		}
	}
}

func TestBitStorageVanillaVectors(t *testing.T) {
	var fx bitStorageFixture
	readJSON(t, "bitstorage_26.4.1.json", &fx)
	if len(fx.Magic) != 3*len(divideMagic) {
		t.Fatalf("vanilla MAGIC has %d ints, the port %d rows", len(fx.Magic), len(divideMagic))
	}
	for i, row := range divideMagic {
		if row.mul != uint32(fx.Magic[3*i]) || row.add != uint32(fx.Magic[3*i+1]) || int32(row.shift) != fx.Magic[3*i+2] {
			t.Errorf("MAGIC row %d = %+v, vanilla %v", i, row, fx.Magic[3*i:3*i+3])
		}
	}
	if len(fx.Vectors) != 32 {
		t.Fatalf("%d vectors", len(fx.Vectors))
	}
	for _, v := range fx.Vectors {
		raw := make([]uint64, len(v.Raw))
		for i, word := range v.Raw {
			n, err := strconv.ParseUint(word, 16, 64)
			if err != nil {
				t.Fatal(err)
			}
			raw[i] = n
		}
		packed, err := NewBitStorage(v.Bits, v.Size, nil)
		if err != nil {
			t.Fatal(err)
		}
		for i, value := range v.Values {
			packed.Set(i, value)
		}
		for i := range raw {
			if packed.Data()[i] != raw[i] {
				t.Fatalf("bits %d: long %d = %x, vanilla %x", v.Bits, i, packed.Data()[i], raw[i])
			}
		}
		unpacked, err := NewBitStorage(v.Bits, v.Size, raw)
		if err != nil {
			t.Fatal(err)
		}
		for i, want := range v.Values {
			if got := unpacked.Get(i); got != want {
				t.Fatalf("bits %d: Get(%d) = %d, want %d", v.Bits, i, got, want)
			}
		}
	}
}

func TestMagicDividesExactly(t *testing.T) {
	for bits := 1; bits <= 32; bits++ {
		s, err := NewBitStorage(bits, 1<<16, nil)
		if err != nil {
			t.Fatal(err)
		}
		for i := range 1 << 16 {
			if got, want := s.cellIndex(i), i/s.valuesPerLong; got != want {
				t.Fatalf("bits %d: cellIndex(%d) = %d, want %d", bits, i, got, want)
			}
		}
	}
}

func TestBitStorageLengthAndZeroBits(t *testing.T) {
	_, err := NewBitStorage(4, 4096, make([]uint64, 255))
	var lengthErr *InvalidLengthError
	if !errors.As(err, &lengthErr) || lengthErr.Got != 255 || lengthErr.Expected != 256 {
		t.Fatalf("err = %v", err)
	}
	if got := BitStorageLength(5, 4096); got != 342 {
		t.Errorf("BitStorageLength(5, 4096) = %d", got)
	}
	zero, err := NewBitStorage(0, 4096, nil)
	if err != nil {
		t.Fatal(err)
	}
	zero.Set(7, 3)
	if zero.Get(7) != 0 || zero.GetAndSet(7, 1) != 0 || len(zero.Data()) != 0 {
		t.Error("a zero-bit storage holds only zeros")
	}
	empty, err := NewBitStorage(9, 4096, []uint64{})
	if err != nil || len(empty.Data()) != 0 {
		t.Errorf("empty data is a zero-bit storage: %v", err)
	}
	s, _ := NewBitStorage(3, 100, nil)
	s.Set(10, 5)
	if old := s.GetAndSet(10, 6); old != 5 || s.Get(10) != 6 {
		t.Error("GetAndSet")
	}
	s.Set(11, 0xff)
	if s.Get(11) != 7 || s.Get(10) != 6 || s.Get(12) != 0 {
		t.Error("Set drops the bits past the entry and leaves neighbours")
	}
	defer func() {
		if recover() == nil {
			t.Error("Get past the size panics")
		}
	}()
	s.Get(100)
}
