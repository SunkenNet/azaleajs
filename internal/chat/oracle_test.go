package chat

import (
	"bufio"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"azaleajs/internal/buf"
)

// testdata/oracle.tsv is what the retired Rust build (azalea-chat)
// gives for each line of testdata/corpus.jsonl: ERR when the line is no
// component, else OK, the JSON written back (serde_json::to_value), the bytes
// of azalea_write, the JSON of reading those bytes back, the Display text and
// the ANSI text, the last two with ESC, newline and tab spelled \e, \n, \t.
func TestOracle(t *testing.T) {
	corpus := readLines(t, "corpus.jsonl")
	oracle := readLines(t, "oracle.tsv")
	if len(corpus) != len(oracle) {
		t.Fatalf("%d corpus lines, %d oracle lines", len(corpus), len(oracle))
	}
	for i, input := range corpus {
		want := strings.Split(oracle[i], "\t")
		c, err := ParseJSON([]byte(input))
		if want[0] == "ERR" {
			if err == nil {
				t.Errorf("line %d %s: read, want an error", i+1, input)
			}
			continue
		}
		if err != nil {
			t.Errorf("line %d %s: %v", i+1, input, err)
			continue
		}
		if len(want) != 6 {
			t.Fatalf("line %d of oracle.tsv has %d fields", i+1, len(want))
		}
		jsonText, err := MarshalJSON(c)
		if err != nil {
			t.Fatal(err)
		}
		var w buf.Writer
		Write(&w, c)
		r := buf.NewReader(w.B)
		back := Read(r)
		if err := r.Done(); err != nil {
			t.Errorf("line %d %s: reading back: %v", i+1, input, err)
		}
		backText, _ := MarshalJSON(back)
		got := []string{"OK", string(jsonText), hex.EncodeToString(w.B), string(backText), escapeControl(Plain(c)), escapeControl(ANSI(c))}
		for field, name := range []string{"status", "json", "nbt", "nbt read back", "plain", "ansi"} {
			if got[field] != want[field] {
				t.Errorf("line %d %s: %s\n got %s\nwant %s", i+1, input, name, got[field], want[field])
			}
		}
	}
}

var controlEscaper = strings.NewReplacer("\x1b", `\e`, "\n", `\n`, "\t", `\t`)

func escapeControl(s string) string { return controlEscaper.Replace(s) }

func readLines(t *testing.T, name string) []string {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var lines []string
	scanner := bufio.NewScanner(f)
	scanner.Buffer(nil, 1<<20)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return lines
}

// vanillaNBTOracle replaces the lines of nbt_oracle.tsv where the Rust build
// rejects what vanilla writes: an Int shadow_color is ARGB bits, negative
// from alpha 0x80 on.
var vanillaNBTOracle = map[int]string{
	14: "OK\t31\t{\"text\":\"a\",\"shadow_color\":4294967295}\ta",
}

// testdata/nbt_oracle.tsv is what the Rust build's azalea_read gives for each
// line of testdata/nbt_corpus.hex: ERR, or OK, the bytes read, the JSON and
// the Display text.
func TestNBTOracle(t *testing.T) {
	corpus := readLines(t, "nbt_corpus.hex")
	oracle := readLines(t, "nbt_oracle.tsv")
	if len(corpus) != len(oracle) {
		t.Fatalf("%d corpus lines, %d oracle lines", len(corpus), len(oracle))
	}
	for i, line := range corpus {
		data, err := hex.DecodeString(line)
		if err != nil {
			t.Fatalf("line %d: %v", i+1, err)
		}
		want := strings.Split(oracle[i], "\t")
		if override, ok := vanillaNBTOracle[i+1]; ok {
			want = strings.Split(override, "\t")
		}
		r := buf.NewReader(data)
		c := Read(r)
		if want[0] == "ERR" {
			if r.Err() == nil {
				t.Errorf("line %d %s: read, want an error", i+1, line)
			}
			continue
		}
		if r.Err() != nil {
			t.Errorf("line %d %s: %v", i+1, line, r.Err())
			continue
		}
		jsonText, _ := MarshalJSON(c)
		got := []string{"OK", strconv.Itoa(r.Offset()), string(jsonText), escapeControl(Plain(c))}
		for field, name := range []string{"status", "bytes read", "json", "plain"} {
			if got[field] != want[field] {
				t.Errorf("line %d %s: %s\n got %s\nwant %s", i+1, line, name, got[field], want[field])
			}
		}
	}
}
