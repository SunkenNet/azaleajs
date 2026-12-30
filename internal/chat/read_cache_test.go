package chat

import (
	"bufio"
	"encoding/hex"
	"os"
	"reflect"
	"strings"
	"testing"

	"azaleajs/internal/buf"
)

func corpus(t testing.TB) [][]byte {
	t.Helper()
	file, err := os.Open("testdata/nbt_corpus.hex")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var out [][]byte
	lines := bufio.NewScanner(file)
	lines.Buffer(nil, 1<<22)
	for lines.Scan() {
		if b, err := hex.DecodeString(strings.TrimSpace(lines.Text())); err == nil {
			out = append(out, b)
		}
	}
	return out
}

func TestReadAgainGivesTheSameText(t *testing.T) {
	kept := 0
	for _, raw := range corpus(t) {
		// What follows is not part of it.
		for _, b := range [][]byte{raw, append(append([]byte{}, raw...), 1, 2, 3)} {
			plain, first, second := buf.NewReader(b), buf.NewReader(b), buf.NewReader(b)
			want := read(plain)
			for _, r := range []*buf.Reader{first, second} {
				got := Read(r)
				if (r.Err() == nil) != (plain.Err() == nil) || r.Offset() != plain.Offset() {
					t.Fatalf("%x: read %d bytes (%v), want %d (%v)", b, r.Offset(), r.Err(), plain.Offset(), plain.Err())
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("%x: read %v, want %v", b, got, want)
				}
			}
			if plain.Err() == nil {
				kept++
			}
		}
	}
	if kept < 20 {
		t.Fatalf("only %d of the corpus are texts", kept)
	}
}

func TestReadKeepsABoundedNumberOfTexts(t *testing.T) {
	var k readTexts
	long := make([]byte, 1000)
	for i := range 3 * keptTextBytes / len(long) {
		long[0], long[1], long[2] = byte(i), byte(i>>8), byte(i>>16)
		k.put(long, TextComponent{})
		if len(k.texts) > keptTexts || k.bytes > keptTextBytes {
			t.Fatalf("%d texts of %d bytes are kept", len(k.texts), k.bytes)
		}
	}
	if _, ok := k.get(long); !ok {
		t.Fatal("the last one is not kept")
	}
}

func BenchmarkReadKnown(b *testing.B) {
	texts := corpus(b)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		Read(buf.NewReader(texts[i%len(texts)]))
	}
}

func BenchmarkReadAnew(b *testing.B) {
	texts := corpus(b)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		read(buf.NewReader(texts[i%len(texts)]))
	}
}
