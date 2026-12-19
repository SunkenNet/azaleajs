package buf

import (
	"bytes"
	"errors"
	"math"
	"strings"
	"testing"
)

func TestVarIntVectors(t *testing.T) {
	cases := []struct {
		v    int32
		wire []byte
	}{
		{0, []byte{0}}, {1, []byte{1}}, {2, []byte{2}}, {127, []byte{127}}, {128, []byte{128, 1}},
		{255, []byte{255, 1}}, {25565, []byte{221, 199, 1}}, {2097151, []byte{255, 255, 127}},
		{2147483647, []byte{255, 255, 255, 255, 7}}, {-1, []byte{255, 255, 255, 255, 15}},
		{-2147483648, []byte{128, 128, 128, 128, 8}},
	}
	for _, c := range cases {
		var w Writer
		w.VarInt(c.v)
		if !bytes.Equal(w.B, c.wire) || VarIntSize(c.v) != len(c.wire) {
			t.Fatalf("write %d: %v", c.v, w.B)
		}
		r := NewReader(c.wire)
		if got := r.VarInt(); got != c.v || r.Done() != nil {
			t.Fatalf("read %v: %d %v", c.wire, got, r.Err())
		}
	}
	// The fifth byte ends a VarInt even with its continuation bit set.
	r := NewReader([]byte{255, 255, 255, 255, 255, 1})
	r.VarInt()
	if r.Len() != 1 || r.Err() != nil {
		t.Fatal("five byte limit", r.Len(), r.Err())
	}
}

func TestVarLongRoundTrip(t *testing.T) {
	for _, v := range []int64{0, 1, -1, 1 << 35, math.MaxInt64, math.MinInt64} {
		var w Writer
		w.VarLong(v)
		r := NewReader(w.B)
		if got := r.VarLong(); got != v || r.Done() != nil {
			t.Fatal(v, got, r.Err())
		}
	}
}

func TestPrimitivesAndStickyErrors(t *testing.T) {
	var w Writer
	w.Bool(true)
	w.I8(-2)
	w.U16(0xbeef)
	w.I32(-5)
	w.I64(-6)
	w.F32(1.5)
	w.F64(-2.25)
	w.Text("héllo")
	w.ByteArray([]byte{1, 2, 3})
	WriteList(&w, []int32{7, 8}, (*Writer).VarInt)
	WriteOption(&w, nil, (*Writer).Text)
	s := "x"
	WriteOption(&w, &s, (*Writer).Text)
	r := NewReader(w.B)
	if !r.Bool() || r.I8() != -2 || r.U16() != 0xbeef || r.I32() != -5 || r.I64() != -6 || r.F32() != 1.5 || r.F64() != -2.25 {
		t.Fatal("primitives")
	}
	if r.Text() != "héllo" || !bytes.Equal(r.ByteArray(), []byte{1, 2, 3}) {
		t.Fatal("string or bytes")
	}
	if l := List(r, (*Reader).VarInt); len(l) != 2 || l[1] != 8 {
		t.Fatal("list", l)
	}
	if o := Option(r, (*Reader).Text); o != nil {
		t.Fatal("absent option", *o)
	}
	if o := Option(r, (*Reader).Text); o == nil || *o != "x" || r.Done() != nil {
		t.Fatal("present option", o, r.Err())
	}
	// Past the end: one error, kept, and zero values after it.
	r.I32()
	var eof *EOFError
	if !errors.As(r.Err(), &eof) || eof.Attempted != 4 || r.U8() != 0 {
		t.Fatal("sticky EOF", r.Err())
	}
}

func TestLimitsAndMalformedInput(t *testing.T) {
	var w Writer
	w.LimitedText("abcdef", 5)
	if w.Err() == nil {
		t.Fatal("write over the limit")
	}
	var ok Writer
	ok.LimitedText("abcde", 5)
	if r := NewReader(ok.B); r.LimitedText(1) != "" || !strings.Contains(r.Err().Error(), "maximum allowed (5 > 4)") {
		t.Fatal("read over the limit", r.Err())
	}
	bad := []struct {
		name string
		wire []byte
		read func(*Reader)
	}{
		{"invalid utf-8", []byte{2, 0xff, 0xfe}, func(r *Reader) { r.Text() }},
		{"negative length", []byte{255, 255, 255, 255, 15}, func(r *Reader) { r.ByteArray() }},
		{"truncated bytes", []byte{4, 1, 2}, func(r *Reader) { r.ByteArray() }},
		{"list over limit", []byte{3, 1, 2, 3}, func(r *Reader) { LimitedList(r, 2, (*Reader).U8) }},
		{"truncated varint", []byte{0x80}, func(r *Reader) { r.VarInt() }},
		{"left over", []byte{1, 2}, func(r *Reader) { r.U8(); r.Done() }},
	}
	for _, c := range bad {
		r := NewReader(c.wire)
		c.read(r)
		if r.Err() == nil {
			t.Fatal(c.name)
		}
	}
	// A huge length prefix must not allocate before the data runs out.
	r := NewReader([]byte{255, 255, 255, 255, 7})
	if List(r, (*Reader).U8) != nil || r.Err() == nil {
		t.Fatal("huge list")
	}
}

func TestDepthLimit(t *testing.T) {
	r := NewReader(nil)
	for range MaxDepth {
		if !r.Enter() {
			t.Fatal("entered too early")
		}
	}
	if r.Enter() || !errors.Is(r.Err(), ErrDepth) {
		t.Fatal("depth limit")
	}
}

func TestByteListMatchesList(t *testing.T) {
	inputs := [][]byte{{}, {0}, {3, 1, 2, 3}, {3, 1, 2}, {5, 9, 8, 7, 6, 5, 4}, {0x80}, {0xff, 0xff, 0xff, 0xff, 0x0f, 1}}
	for _, input := range inputs {
		listReader, byteReader := NewReader(input), NewReader(input)
		want := List(listReader, (*Reader).U8)
		got := ByteList(byteReader)
		if !bytes.Equal(got, want) || (got == nil) != (want == nil) {
			t.Errorf("%v: ByteList %v, List %v", input, got, want)
		}
		if listReader.Offset() != byteReader.Offset() {
			t.Errorf("%v: ByteList read to %d, List to %d", input, byteReader.Offset(), listReader.Offset())
		}
		if (listReader.Err() == nil) != (byteReader.Err() == nil) ||
			(listReader.Err() != nil && listReader.Err().Error() != byteReader.Err().Error()) {
			t.Errorf("%v: ByteList error %v, List error %v", input, byteReader.Err(), listReader.Err())
		}
	}
}
