package rustcompat

import "testing"

func TestLossy(t *testing.T) {
	if got := Lossy([]byte("a\xff\xffb\xe2\x82c")); got != "a\uFFFD\uFFFDb\uFFFDc" {
		t.Errorf("%q", got)
	}
}

func TestUTF8Error(t *testing.T) {
	cases := map[string]string{
		"aa11  name\n":   "",
		"ab\xffc":        "invalid utf-8 sequence of 1 bytes from index 2",
		"a\xe2\x82":      "incomplete utf-8 byte sequence from index 1",
		"\xe2\x82(":      "invalid utf-8 sequence of 2 bytes from index 0",
		"\xed\xa0\x80":   "invalid utf-8 sequence of 1 bytes from index 0",
		"é\xf0\x9f\x98x": "invalid utf-8 sequence of 3 bytes from index 2",
	}
	for text, want := range cases {
		err := UTF8Error([]byte(text))
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}
