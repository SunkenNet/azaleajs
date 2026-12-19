package nbt

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"azaleajs/internal/buf"
	"azaleajs/internal/nbt/jsonvalue"
)

type byteBuilder struct{ b []byte }

func (b *byteBuilder) u8(values ...byte) *byteBuilder { b.b = append(b.b, values...); return b }
func (b *byteBuilder) u16(v uint16) *byteBuilder {
	b.b = binary.BigEndian.AppendUint16(b.b, v)
	return b
}
func (b *byteBuilder) u32(v uint32) *byteBuilder {
	b.b = binary.BigEndian.AppendUint32(b.b, v)
	return b
}
func (b *byteBuilder) u64(v uint64) *byteBuilder {
	b.b = binary.BigEndian.AppendUint64(b.b, v)
	return b
}
func (b *byteBuilder) name(s string) *byteBuilder { return b.u16(uint16(len(s))).u8([]byte(s)...) }

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func decompressed(t *testing.T, data []byte) []byte {
	t.Helper()
	raw, err := decompress(data, DetectCompression(data))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestFixtures(t *testing.T) {
	tests := []struct {
		file        string
		compression Compression
		check       func(t *testing.T, n *Named)
	}{
		{"hello_world.nbt", Uncompressed, func(t *testing.T, n *Named) {
			if n.Name != "hello world" {
				t.Errorf("name = %q", n.Name)
			}
			if v, _ := Lookup[String](n.Compound, "name"); v != "Bananrama" {
				t.Errorf("name entry = %q", v)
			}
		}},
		{"simple_player.dat", Gzip, func(t *testing.T, n *Named) {
			if v, _ := Lookup[Int](n.Compound, "PersistentId"); v != 1946940766 {
				t.Errorf("PersistentId = %d", v)
			}
			rotation, _ := Lookup[List](n.Compound, "Rotation")
			if rotation.ElementID != FloatID || len(rotation.Elements) != 2 {
				t.Errorf("Rotation = %+v", rotation)
			}
		}},
		{"complex_player.dat", Gzip, func(t *testing.T, n *Named) {
			if v, _ := Lookup[Float](n.Compound, "foodExhaustionLevel"); uint32(v) != 2 {
				t.Errorf("foodExhaustionLevel = %v", v)
			}
			rotation, _ := Lookup[List](n.Compound, "Rotation")
			if rotation.ElementID != FloatID || len(rotation.Elements) != 2 {
				t.Errorf("Rotation = %+v", rotation)
			}
		}},
		{"hypixel.nbt", Uncompressed, func(t *testing.T, n *Named) {
			if len(n.Compound) == 0 {
				t.Error("empty root")
			}
		}},
		{"inttest1023.nbt", Uncompressed, func(t *testing.T, n *Named) {
			ints, _ := Lookup[List](n.Compound, "")
			if ints.ElementID != IntID || len(ints.Elements) != 1023 {
				t.Fatalf("list = id %d len %d", ints.ElementID, len(ints.Elements))
			}
			for i, e := range ints.Elements {
				if e != Int(i) {
					t.Fatalf("element %d = %v", i, e)
				}
			}
		}},
		{"bigtest.nbt", Gzip, checkBigTest},
		{"level.dat", Gzip, func(t *testing.T, n *Named) {
			data, ok := Lookup[Compound](n.Compound, "Data")
			if !ok || len(data) == 0 {
				t.Error("no Data compound")
			}
		}},
	}
	for _, test := range tests {
		t.Run(test.file, func(t *testing.T) {
			data := readFixture(t, test.file)
			named, compression, err := DecodeFile(data)
			if err != nil {
				t.Fatal(err)
			}
			if compression != test.compression {
				t.Errorf("compression = %v, want %v", compression, test.compression)
			}
			test.check(t, named)

			raw := decompressed(t, data)
			encoded, err := EncodeFile(named, Uncompressed)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(encoded, raw) {
				t.Errorf("re-encoding differs: %d bytes, want %d", len(encoded), len(raw))
			}

			for _, c := range []Compression{Uncompressed, Gzip, Zlib} {
				file, err := EncodeFile(named, c)
				if err != nil {
					t.Fatal(err)
				}
				again, detected, err := DecodeFile(file)
				if err != nil {
					t.Fatalf("%v: %v", c, err)
				}
				if detected != c {
					t.Errorf("%v detected as %v", c, detected)
				}
				if !reflect.DeepEqual(again, named) {
					t.Errorf("%v round trip differs", c)
				}
			}
		})
	}
}

func checkBigTest(t *testing.T, n *Named) {
	if n.Name != "Level" {
		t.Errorf("name = %q", n.Name)
	}
	c := n.Compound
	if v, _ := Lookup[Long](c, "longTest"); v != math.MaxInt64 {
		t.Errorf("longTest = %d", v)
	}
	if v, _ := Lookup[Short](c, "shortTest"); v != math.MaxInt16 {
		t.Errorf("shortTest = %d", v)
	}
	if v, _ := Lookup[Int](c, "intTest"); v != math.MaxInt32 {
		t.Errorf("intTest = %d", v)
	}
	if v, _ := Lookup[Byte](c, "byteTest"); v != 127 {
		t.Errorf("byteTest = %d", v)
	}
	if v, _ := Lookup[String](c, "stringTest"); v != "HELLO WORLD THIS IS A TEST STRING ÅÄÖ!" {
		t.Errorf("stringTest = %q", v)
	}
	if v, _ := Lookup[Float](c, "floatTest"); v != 0.49823147 {
		t.Errorf("floatTest = %v", v)
	}
	if v, _ := Lookup[Double](c, "doubleTest"); v != 0.4931287132182315 {
		t.Errorf("doubleTest = %v", v)
	}
	longs, _ := Lookup[List](c, "listTest (long)")
	if want := (List{LongID, []Tag{Long(11), Long(12), Long(13), Long(14), Long(15)}}); !reflect.DeepEqual(longs, want) {
		t.Errorf("listTest (long) = %v", longs)
	}
	compounds, _ := Lookup[List](c, "listTest (compound)")
	if compounds.ElementID != CompoundID || len(compounds.Elements) != 2 {
		t.Fatalf("listTest (compound) = %v", compounds)
	}
	second := compounds.Elements[1].(Compound)
	if v, _ := Lookup[String](second, "name"); v != "Compound tag #1" {
		t.Errorf("second name = %q", v)
	}
	if v, _ := Lookup[Long](second, "created-on"); v != 1264099775885 {
		t.Errorf("created-on = %d", v)
	}
	nested, _ := Lookup[Compound](c, "nested compound test")
	egg, _ := Lookup[Compound](nested, "egg")
	if v, _ := Lookup[Float](egg, "value"); v != 0.5 {
		t.Errorf("egg value = %v", v)
	}
	array, _ := Lookup[ByteArray](c, "byteArrayTest (the first 1000 values of (n*n*255+n*7)%100, starting with n=0 (0, 62, 34, 16, 8, ...))")
	if len(array) != 1000 {
		t.Fatalf("byte array length = %d", len(array))
	}
	for i, b := range array {
		if want := byte((i*i*255 + i*7) % 100); b != want {
			t.Fatalf("byte %d = %d, want %d", i, b, want)
		}
	}
}

func TestEveryTruncationFails(t *testing.T) {
	for _, file := range []string{"hello_world.nbt", "simple_player.dat", "complex_player.dat", "bigtest.nbt", "hypixel.nbt", "level.dat"} {
		t.Run(file, func(t *testing.T) {
			raw := decompressed(t, readFixture(t, file))
			step := 1
			if len(raw) > 4096 {
				step = 7
			}
			lengths := []int{}
			for n := 0; n < len(raw); n += step {
				lengths = append(lengths, n)
			}
			for n := max(0, len(raw)-64); n < len(raw); n++ {
				lengths = append(lengths, n)
			}
			for _, n := range lengths {
				r := buf.NewReader(raw[:n])
				if named := ReadNamed(r); r.Err() == nil {
					t.Fatalf("prefix of %d bytes read as %v", n, named)
				}
			}
		})
	}
}

func TestSimdnbtRegressions(t *testing.T) {
	t.Run("inttest1024 and 1021 and longtest1023", func(t *testing.T) {
		for _, test := range []struct {
			id    byte
			count int
		}{{IntID, 1024}, {IntID, 1021}, {LongID, 1023}} {
			b := (&byteBuilder{}).u8(CompoundID).name("").u8(ListID).name("").u8(test.id).u32(uint32(test.count))
			for i := range test.count {
				if test.id == IntID {
					b.u32(uint32(i))
				} else {
					b.u64(uint64(i))
				}
			}
			b.u8(EndID)
			r := buf.NewReader(b.b)
			root := ReadNamed(r)
			if r.Err() != nil {
				t.Fatal(r.Err())
			}
			list, _ := Lookup[List](root.Compound, "")
			if len(list.Elements) != test.count {
				t.Fatalf("length = %d", len(list.Elements))
			}
			for i, e := range list.Elements {
				want := Tag(Int(i))
				if test.id == LongID {
					want = Long(i)
				}
				if e != want {
					t.Fatalf("element %d = %v", i, e)
				}
			}
		}
	})
	t.Run("compound eof", func(t *testing.T) {
		r := buf.NewReader([]byte{CompoundID, 0, 0, CompoundID, 0, 0})
		ReadNamed(r)
		var eof *buf.EOFError
		if !errors.As(r.Err(), &eof) {
			t.Fatalf("err = %v", r.Err())
		}
	})
	t.Run("complex player as tag", func(t *testing.T) {
		raw := decompressed(t, readFixture(t, "complex_player.dat"))
		data := append(append([]byte{CompoundID}, raw...), EndID)
		tag, err := Decode(data)
		if err != nil {
			t.Fatal(err)
		}
		inner, _ := Lookup[Compound](tag.(Compound), "")
		if v, _ := Lookup[Float](inner, "foodExhaustionLevel"); uint32(v) != 2 {
			t.Errorf("foodExhaustionLevel = %v", v)
		}
	})
	t.Run("get byte array", func(t *testing.T) {
		r := buf.NewReader([]byte{10, 0, 0, 7, 0, 0, 0, 0, 0, 0, 0})
		root := ReadNamed(r)
		if r.Err() != nil {
			t.Fatal(r.Err())
		}
		want := Compound{{Name: "", Value: ByteArray{}}}
		if !reflect.DeepEqual(root.Compound, want) {
			t.Errorf("root = %#v", root.Compound)
		}
	})
	t.Run("list of empty lists", func(t *testing.T) {
		r := buf.NewReader([]byte{10, 0, 0, 9, 0, 0, 9, 0, 0, 0, 1, 0, 9, 0, 0, 0, 0})
		root := ReadNamed(r)
		if r.Err() != nil {
			t.Fatal(r.Err())
		}
		want := Compound{{Name: "", Value: List{ListID, []Tag{List{}}}}}
		if !reflect.DeepEqual(root.Compound, want) {
			t.Errorf("root = %#v", root.Compound)
		}
	})
	t.Run("convert tag to compound", func(t *testing.T) {
		tests := []struct {
			in   Tag
			want Compound
		}{
			{Int(1), Compound{{"", Int(1)}}},
			{Compound{{"key", Int(1)}}, Compound{{"key", Int(1)}}},
			{Compound{{"", Int(1)}}, Compound{{"", Compound{{"", Int(1)}}}}},
		}
		for _, test := range tests {
			if got := WrapInCompound(test.in); !reflect.DeepEqual(got, test.want) {
				t.Errorf("WrapInCompound(%v) = %v", test.in, got)
			}
		}
	})
}

func everyTag() Compound {
	return Compound{
		{"byte", Byte(-128)},
		{"short", Short(-2)},
		{"int", Int(math.MinInt32)},
		{"long", Long(math.MaxInt64)},
		{"float", Float(1.5)},
		{"double", Double(-0.25)},
		{"bytes", ByteArray{0, 255, 7}},
		{"string", String("héllo\x00😀")},
		{"ints", List{IntID, []Tag{Int(1), Int(2)}}},
		{"empty", List{}},
		{"strings", List{StringID, []Tag{String("a"), String("")}}},
		{"compounds", List{CompoundID, []Tag{Compound{}, Compound{{"x", Byte(1)}}}}},
		{"lists", List{ListID, []Tag{List{}, List{DoubleID, []Tag{Double(1)}}}}},
		{"nested", Compound{{"deeper", Compound{}}}},
		{"int array", IntArray{-1, 0, 1}},
		{"long array", LongArray{math.MinInt64}},
		{"byte", Byte(1)},
	}
}

func TestNetworkRoundTrip(t *testing.T) {
	root := everyTag()
	data, err := Encode(root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, root) {
		t.Errorf("round trip:\n got %#v\nwant %#v", got, root)
	}
	if v, _ := root.Get("byte"); v != Byte(-128) {
		t.Errorf("Get returns %v, want the first duplicate", v)
	}

	var w buf.Writer
	WriteRoot(&w, &root)
	WriteRoot(&w, nil)
	WriteOptionalTag(&w, nil)
	WriteOptionalTag(&w, String("x"))
	r := buf.NewReader(w.B)
	if c := ReadRoot(r); c == nil || !reflect.DeepEqual(*c, root) {
		t.Errorf("ReadRoot = %v", c)
	}
	if c := ReadRoot(r); c != nil {
		t.Errorf("ReadRoot of End = %v", c)
	}
	if v := ReadOptionalTag(r); v != nil {
		t.Errorf("ReadOptionalTag of End = %v", v)
	}
	if v := ReadOptionalTag(r); v != String("x") {
		t.Errorf("ReadOptionalTag = %v", v)
	}
	if err := r.Done(); err != nil {
		t.Error(err)
	}
}

func TestEncodeBytes(t *testing.T) {
	tests := []struct {
		name string
		tag  Tag
		want []byte
	}{
		{"byte", Byte(-1), []byte{1, 0xff}},
		{"compound", Compound{{"a", Byte(1)}}, []byte{10, 1, 0, 1, 'a', 1, 0}},
		{"empty list", List{}, []byte{9, 0, 0, 0, 0, 0}},
		{"nul string", String("\x00"), []byte{8, 0, 2, 0xc0, 0x80}},
		{"supplementary", String("😀"), []byte{8, 0, 6, 0xed, 0xa0, 0xbd, 0xed, 0xb8, 0x80}},
		{"int array", IntArray{1}, []byte{11, 0, 0, 0, 1, 0, 0, 0, 1}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := Encode(test.tag)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, test.want) {
				t.Errorf("Encode = % x, want % x", got, test.want)
			}
		})
	}
}

func TestMalformed(t *testing.T) {
	var unknown *UnknownTagError
	var invalidRoot *InvalidRootError
	var eof *buf.EOFError
	tests := []struct {
		name  string
		read  func(*buf.Reader)
		data  []byte
		check func(error) bool
	}{
		{"tag End", func(r *buf.Reader) { ReadTag(r) }, []byte{0}, func(err error) bool { return errors.As(err, &unknown) && unknown.ID == 0 }},
		{"tag id 13", func(r *buf.Reader) { ReadTag(r) }, []byte{13}, func(err error) bool { return errors.As(err, &unknown) && unknown.ID == 13 }},
		{"entry id 200", func(r *buf.Reader) { ReadTag(r) }, []byte{10, 200, 0, 0}, func(err error) bool { return errors.As(err, &unknown) && unknown.ID == 200 }},
		{"list element id 13", func(r *buf.Reader) { ReadTag(r) }, []byte{9, 13, 0, 0, 0, 1}, func(err error) bool { return errors.As(err, &unknown) && unknown.ID == 13 }},
		{"root string", func(r *buf.Reader) { ReadRoot(r) }, []byte{8, 0, 0}, func(err error) bool { return errors.As(err, &invalidRoot) && invalidRoot.ID == 8 }},
		{"named root int", func(r *buf.Reader) { ReadNamed(r) }, []byte{3, 0, 0, 0, 0, 0, 0}, func(err error) bool { return errors.As(err, &invalidRoot) && invalidRoot.ID == 3 }},
		{"compound expected", func(r *buf.Reader) { ReadCompound(r) }, []byte{8, 0, 0}, func(err error) bool { return err != nil && strings.Contains(err.Error(), "expected compound") }},
		{"empty input", func(r *buf.Reader) { ReadTag(r) }, nil, func(err error) bool { return errors.As(err, &eof) }},
		{"end list short", func(r *buf.Reader) { ReadTag(r) }, []byte{9, 0, 0, 0}, func(err error) bool { return errors.As(err, &eof) }},
		{"string short", func(r *buf.Reader) { ReadTag(r) }, []byte{8, 0, 5, 'a'}, func(err error) bool { return errors.As(err, &eof) }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			r := buf.NewReader(test.data)
			test.read(r)
			if !test.check(r.Err()) {
				t.Errorf("err = %v", r.Err())
			}
		})
	}
}

func nestedCompounds(n int, innermost []byte) []byte {
	b := &byteBuilder{}
	b.u8(CompoundID)
	for range n - 1 {
		b.u8(CompoundID).name("")
	}
	b.u8(innermost...)
	for range n {
		b.u8(EndID)
	}
	return b.b
}

func nestedLists(n int) []byte {
	b := &byteBuilder{}
	b.u8(ListID)
	for range n - 1 {
		b.u8(ListID).u32(1)
	}
	return b.u8(EndID).u32(0).b
}

func TestDepthLimits(t *testing.T) {
	intList := (&byteBuilder{}).u8(ListID).name("").u8(IntID).u32(1).u32(7).b
	compoundList := (&byteBuilder{}).u8(ListID).name("").u8(CompoundID).u32(1).u8(EndID).b
	tests := []struct {
		name string
		read func(*buf.Reader)
		data []byte
		ok   bool
	}{
		{"tag 512 compounds", func(r *buf.Reader) { ReadTag(r) }, nestedCompounds(512, nil), true},
		{"tag 513 compounds", func(r *buf.Reader) { ReadTag(r) }, nestedCompounds(513, nil), false},
		{"tag 512 lists", func(r *buf.Reader) { ReadTag(r) }, nestedLists(512), true},
		{"tag 513 lists", func(r *buf.Reader) { ReadTag(r) }, nestedLists(513), false},
		{"root 513 compounds", func(r *buf.Reader) { ReadRoot(r) }, nestedCompounds(513, nil), true},
		{"root 514 compounds", func(r *buf.Reader) { ReadRoot(r) }, nestedCompounds(514, nil), false},
		{"borrowed 511 compounds", func(r *buf.Reader) { ReadOptionalTagBorrowed(r) }, nestedCompounds(511, nil), true},
		{"borrowed 512 compounds", func(r *buf.Reader) { ReadOptionalTagBorrowed(r) }, nestedCompounds(512, nil), false},
		{"borrowed int list below 511 compounds", func(r *buf.Reader) { ReadOptionalTagBorrowed(r) }, nestedCompounds(511, intList), true},
		{"borrowed compound list below 511 compounds", func(r *buf.Reader) { ReadOptionalTagBorrowed(r) }, nestedCompounds(511, compoundList), false},
		{"borrowed 512 lists, the innermost empty", func(r *buf.Reader) { ReadOptionalTagBorrowed(r) }, nestedLists(512), true},
		{"borrowed 513 lists, the innermost empty", func(r *buf.Reader) { ReadOptionalTagBorrowed(r) }, nestedLists(513), false},
		{"tag bomb", func(r *buf.Reader) { ReadTag(r) }, nestedCompounds(200000, nil), false},
		{"borrowed list bomb", func(r *buf.Reader) { ReadOptionalTagBorrowed(r) }, nestedLists(200000), false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			r := buf.NewReader(test.data)
			test.read(r)
			if test.ok {
				if err := r.Done(); err != nil {
					t.Errorf("err = %v", err)
				}
			} else if !errors.Is(r.Err(), ErrMaxDepth) {
				t.Errorf("err = %v, want ErrMaxDepth", r.Err())
			}
		})
	}
}

func TestHugeLengthsDoNotAllocate(t *testing.T) {
	tests := []struct {
		name string
		data []byte
	}{
		{"byte array", (&byteBuilder{}).u8(ByteArrayID).u32(math.MaxUint32).u8(1, 2, 3).b},
		{"int array", (&byteBuilder{}).u8(IntArrayID).u32(math.MaxUint32).u8(1, 2, 3).b},
		{"long array", (&byteBuilder{}).u8(LongArrayID).u32(math.MaxUint32).u8(1, 2, 3).b},
		{"long list", (&byteBuilder{}).u8(ListID, LongID).u32(math.MaxUint32).u8(1, 2, 3).b},
		{"string list", (&byteBuilder{}).u8(ListID, StringID).u32(math.MaxUint32).u8(0, 0).b},
		{"compound list", (&byteBuilder{}).u8(ListID, CompoundID).u32(math.MaxUint32).u8(0, 0).b},
		{"string", (&byteBuilder{}).u8(StringID).u16(math.MaxUint16).u8('a').b},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			r := buf.NewReader(test.data)
			ReadTag(r)
			runtime.ReadMemStats(&after)
			var eof *buf.EOFError
			if !errors.As(r.Err(), &eof) {
				t.Errorf("err = %v, want EOF", r.Err())
			}
			if grown := after.TotalAlloc - before.TotalAlloc; grown > 1<<20 {
				t.Errorf("allocated %d bytes", grown)
			}
		})
	}
}

func TestMUTF8(t *testing.T) {
	tests := []struct {
		text    string
		encoded []byte
	}{
		{"", nil},
		{"hello", []byte("hello")},
		{"\x00", []byte{0xc0, 0x80}},
		{"é", []byte{0xc3, 0xa9}},
		{"€", []byte{0xe2, 0x82, 0xac}},
		{"😀", []byte{0xed, 0xa0, 0xbd, 0xed, 0xb8, 0x80}},
		{"a\x00😀b", []byte{'a', 0xc0, 0x80, 0xed, 0xa0, 0xbd, 0xed, 0xb8, 0x80, 'b'}},
	}
	for _, test := range tests {
		got := AppendMUTF8(nil, test.text)
		if !bytes.Equal(got, test.encoded) {
			t.Errorf("AppendMUTF8(%q) = % x, want % x", test.text, got, test.encoded)
		}
		if back := DecodeMUTF8(test.encoded); back != test.text {
			t.Errorf("DecodeMUTF8(% x) = %q", test.encoded, back)
		}
	}

	decodes := []struct {
		name    string
		encoded []byte
		want    string
	}{
		{"plain UTF-8 supplementary", []byte{0xf0, 0x9f, 0x98, 0x80}, "😀"},
		{"raw NUL is valid UTF-8", []byte{'a', 0, 'b'}, "a\x00b"},
		{"lone high surrogate", []byte{0xed, 0xa0, 0x80}, ""},
		{"lone low surrogate", []byte{0xed, 0xb0, 0x80}, ""},
		{"invalid byte", []byte{'a', 0xff}, ""},
		{"overlong", []byte{0xc1, 0x81}, ""},
		{"truncated pair", []byte{0xed, 0xa0, 0xbd, 0xed}, ""},
	}
	for _, test := range decodes {
		if got := DecodeMUTF8(test.encoded); got != test.want {
			t.Errorf("%s: DecodeMUTF8 = %q, want %q", test.name, got, test.want)
		}
	}
}

func TestWriteFailures(t *testing.T) {
	tests := []struct {
		name string
		tag  Tag
		ok   bool
	}{
		{"longest string", String(strings.Repeat("a", MaxStringBytes)), true},
		{"string too long", String(strings.Repeat("a", MaxStringBytes+1)), false},
		{"string too long once encoded", String(strings.Repeat("\x00", MaxStringBytes/2+1)), false},
		{"name too long", Compound{{strings.Repeat("a", MaxStringBytes+1), Byte(0)}}, false},
		{"mixed list", List{IntID, []Tag{Int(1), Byte(1)}}, false},
		{"End list with elements", List{EndID, []Tag{Byte(1)}}, false},
		{"nil list element", List{IntID, []Tag{nil}}, false},
		{"nil entry", Compound{{"a", nil}}, false},
		{"nil tag", nil, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := Encode(test.tag)
			if (err == nil) != test.ok {
				t.Errorf("err = %v", err)
			}
		})
	}
}

func TestDetectCompression(t *testing.T) {
	var zlibbed bytes.Buffer
	zw := zlib.NewWriter(&zlibbed)
	zw.Write([]byte{0})
	zw.Close()
	tests := []struct {
		data []byte
		want Compression
	}{
		{nil, Uncompressed},
		{[]byte{10, 0, 0, 0}, Uncompressed},
		{[]byte{0x1f, 0x8b, 8}, Gzip},
		{zlibbed.Bytes(), Zlib},
		{[]byte{0x78, 0x01}, Zlib},
		{[]byte{0x78, 0x02}, Uncompressed},
	}
	for _, test := range tests {
		if got := DetectCompression(test.data); got != test.want {
			t.Errorf("DetectCompression(% x) = %v, want %v", test.data, got, test.want)
		}
	}
}

func TestFileLimitsAndErrors(t *testing.T) {
	t.Run("lone End", func(t *testing.T) {
		named, _, err := DecodeFile([]byte{0})
		if err != nil || named != nil {
			t.Errorf("DecodeFile = %v, %v", named, err)
		}
	})
	t.Run("trailing bytes ignored", func(t *testing.T) {
		named, _, err := DecodeFile([]byte{10, 0, 1, 'x', 0, 99, 99})
		if err != nil || named == nil || named.Name != "x" {
			t.Errorf("DecodeFile = %v, %v", named, err)
		}
	})
	t.Run("corrupt gzip", func(t *testing.T) {
		if _, _, err := DecodeFile([]byte{0x1f, 0x8b, 8, 0, 1, 2}); err == nil {
			t.Error("no error")
		}
	})
	t.Run("decompression bomb", func(t *testing.T) {
		var compressed bytes.Buffer
		gw := gzip.NewWriter(&compressed)
		zeros := make([]byte, 1<<20)
		for range MaxFileSize>>20 + 1 {
			gw.Write(zeros)
		}
		gw.Close()
		if _, _, err := DecodeFile(compressed.Bytes()); !errors.Is(err, ErrFileTooLarge) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("nil root", func(t *testing.T) {
		data, err := EncodeFile(nil, Uncompressed)
		if err != nil || !bytes.Equal(data, []byte{0}) {
			t.Errorf("EncodeFile(nil) = % x, %v", data, err)
		}
	})
	t.Run("Decode rejects trailing bytes", func(t *testing.T) {
		if _, err := Decode([]byte{1, 5, 0}); err == nil {
			t.Error("no error")
		}
	})
}

func TestSNBT(t *testing.T) {
	tests := []struct {
		tag  Tag
		want string
	}{
		{Byte(-1), "-1b"},
		{Short(3), "3s"},
		{Int(7), "7"},
		{Long(5), "5L"},
		{Float(0.5), "0.5f"},
		{Float(0.1), "0.1f"},
		{Float(1e-4), "1.0E-4f"},
		{Double(1e10), "1.0E10d"},
		{Double(123.0), "123.0d"},
		{Double(math.Inf(-1)), "-Infinity" + "d"},
		{ByteArray{255, 1}, "[B;-1B,1B]"},
		{IntArray{1, -2}, "[I;1,-2]"},
		{LongArray{1}, "[L;1L]"},
		{LongArray{}, "[L;]"},
		{List{IntID, []Tag{Int(1), Int(2)}}, "[1,2]"},
		{String("plain"), `"plain"`},
		{String(`say "hi"`), `'say "hi"'`},
		{String(`it's`), `"it's"`},
		{String(`it's "x"`), `"it's \"x\""`},
		{String("a\\b\n\x01"), `"a\\b\n\x01"`},
		{Compound{{"a", Byte(1)}, {"b c", String("x")}, {"", Int(0)}, {"k.-_+9", Int(1)}}, `{a:1b,"b c":"x","":0,k.-_+9:1}`},
	}
	for _, test := range tests {
		if got := SNBT(test.tag); got != test.want {
			t.Errorf("SNBT(%#v) = %s, want %s", test.tag, got, test.want)
		}
	}
}

func TestHomogenize(t *testing.T) {
	tests := []struct {
		name string
		in   []Tag
		want List
	}{
		{"none", nil, List{CompoundID, []Tag{}}},
		{"same", []Tag{Int(1), Int(2)}, List{IntID, []Tag{Int(1), Int(2)}}},
		{"mixed", []Tag{Int(1), String("a"), Compound{{"k", Byte(1)}}, Compound{{"", Byte(2)}}}, List{CompoundID, []Tag{
			Compound{{"", Int(1)}},
			Compound{{"", String("a")}},
			Compound{{"k", Byte(1)}},
			Compound{{"", Compound{{"", Byte(2)}}}},
		}}},
	}
	for _, test := range tests {
		if got := Homogenize(test.in); !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s: Homogenize = %#v", test.name, got)
		}
	}
}

func mustMarshal(t *testing.T, v any) string {
	t.Helper()
	data, err := jsonvalue.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestToJSON(t *testing.T) {
	root := Compound{
		{"b", Byte(-1)},
		{"f", Float(0.1)},
		{"nan", Double(math.NaN())},
		{"d", Double(2)},
		{"ba", ByteArray{255, 0}},
		{"s", String("x")},
		{"l", List{CompoundID, []Tag{Compound{{"", Int(1)}}}}},
		{"empty", List{}},
		{"ia", IntArray{1}},
		{"la", LongArray{-1}},
		{"b", Byte(2)},
	}
	want := `{"b":2,"f":0.10000000149011612,"nan":null,"d":2.0,"ba":[255,0],"s":"x","l":[{"":1}],"empty":[],"ia":[1],"la":[-1]}`
	if got := mustMarshal(t, RootToJSON(&root)); got != want {
		t.Errorf("RootToJSON =\n %s\nwant\n %s", got, want)
	}
	if got := RootToJSON(nil); got != nil {
		t.Errorf("RootToJSON(nil) = %v", got)
	}
}

func TestFromJSON(t *testing.T) {
	tests := []struct {
		json string
		want Tag
	}{
		{`null`, Byte(0)},
		{`true`, Byte(1)},
		{`false`, Byte(0)},
		{`7`, Int(7)},
		{`-2147483648`, Int(math.MinInt32)},
		{`2147483648`, Float(2147483648)},
		{`18446744073709551615`, Float(18446744073709551615)},
		{`1.5`, Float(1.5)},
		{`"s"`, String("s")},
		{`[1,"a",{"k":[true]},null]`, List{StringID, []Tag{String("1"), String(`"a"`), String(`{"k":[true]}`), String("null")}}},
		{`[]`, List{StringID, []Tag{}}},
		{`{"$nbt":"byte","value":300}`, Byte(127)},
		{`{"$nbt":"byte","value":-1.9}`, Byte(-1)},
		{`{"$nbt":"short","value":-1e9}`, Short(math.MinInt16)},
		{`{"$nbt":"int","value":"5"}`, Int(0)},
		{`{"$nbt":"long","value":1e30}`, Long(math.MaxInt64)},
		{`{"$nbt":"float","value":0.1}`, Float(0.1)},
		{`{"$nbt":"double","value":0.1}`, Double(0.1)},
		{`{"$nbt":"uuid","value":"text"}`, String("text")},
		{`{"$nbt":"uuid","value":[1]}`, String("[1]")},
		{`{"$nbt":"uuid"}`, String("null")},
		{`{"a":1,"b":{"c":"d"}}`, Compound{{"a", Int(1)}, {"b", Compound{{"c", String("d")}}}}},
	}
	for _, test := range tests {
		v, err := jsonvalue.Unmarshal([]byte(test.json))
		if err != nil {
			t.Fatal(err)
		}
		if got := FromJSON(v); !reflect.DeepEqual(got, test.want) {
			t.Errorf("FromJSON(%s) = %#v, want %#v", test.json, got, test.want)
		}
	}

	roots := []struct {
		json string
		want *Compound
	}{
		{`{"a":1}`, &Compound{{"a", Int(1)}}},
		{`{}`, &Compound{}},
		{`{"$nbt":"int","value":1}`, nil},
		{`[1]`, nil},
		{`null`, nil},
	}
	for _, test := range roots {
		v, _ := jsonvalue.Unmarshal([]byte(test.json))
		if got := RootFromJSON(v); !reflect.DeepEqual(got, test.want) {
			t.Errorf("RootFromJSON(%s) = %v", test.json, got)
		}
	}
}
