package conn

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"math/rand/v2"
	"testing"
)

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// NIST SP 800-38A, F.3.7 and F.3.8 (CFB8-AES128).
func TestCFB8NISTVectors(t *testing.T) {
	key := unhex(t, "2b7e151628aed2a6abf7158809cf4f3c")
	iv := unhex(t, "000102030405060708090a0b0c0d0e0f")
	plain := unhex(t, "6bc1bee22e409f96e93d7e117393172aae2d")
	want := unhex(t, "3b79424c9c0dd436bace9e0ed4586a4f32b9")
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(plain))
	NewCFB8Encrypter(block, iv).XORKeyStream(got, plain)
	if !bytes.Equal(got, want) {
		t.Fatalf("encrypt: %x, want %x", got, want)
	}
	back := bytes.Clone(want)
	NewCFB8Decrypter(block, iv).XORKeyStream(back, back)
	if !bytes.Equal(back, plain) {
		t.Fatalf("decrypt: %x, want %x", back, plain)
	}
}

func TestCFB8ChunkingDoesNotMatter(t *testing.T) {
	var key [16]byte
	for i := range key {
		key[i] = byte(i * 7)
	}
	rng := rand.New(rand.NewPCG(1, 2))
	plain := make([]byte, 5*cfb8Window+37)
	for i := range plain {
		plain[i] = byte(rng.Uint32())
	}
	whole := make([]byte, len(plain))
	enc, _ := newCiphers(key)
	enc.XORKeyStream(whole, plain)

	enc, dec := newCiphers(key)
	pieces := make([]byte, 0, len(plain))
	back := make([]byte, 0, len(plain))
	for rest := plain; len(rest) > 0; {
		n := min(len(rest), 1+rng.IntN(300))
		chunk := bytes.Clone(rest[:n])
		enc.XORKeyStream(chunk, chunk)
		pieces = append(pieces, chunk...)
		dec.XORKeyStream(chunk, chunk)
		back = append(back, chunk...)
		rest = rest[n:]
	}
	if !bytes.Equal(pieces, whole) {
		t.Fatal("chunked encryption differs from one call")
	}
	if !bytes.Equal(back, plain) {
		t.Fatal("chunked decryption does not invert encryption")
	}
}

// azalea-crypto's vector: bytes 0..255 under the key "1234567890123456".
var azaleaCiphertext = []byte{
	117, 151, 183, 45, 229, 232, 43, 181, 121, 16, 185, 223, 129, 153, 173, 140, 133,
	239, 59, 168, 148, 39, 97, 19, 22, 219, 78, 70, 116, 143, 21, 223, 155, 99, 201,
	62, 133, 77, 244, 152, 254, 36, 135, 147, 45, 25, 66, 236, 2, 12, 101, 39, 140, 62,
	7, 57, 19, 101, 217, 91, 142, 243, 0, 3, 100, 142, 160, 21, 219, 145, 151, 37, 11,
	30, 190, 176, 26, 90, 143, 63, 255, 188, 254, 40, 41, 92, 163, 197, 8, 8, 111, 175,
	49, 234, 82, 34, 5, 96, 162, 7, 217, 42, 77, 38, 127, 213, 207, 251, 34, 173, 34,
	132, 23, 12, 118, 59, 51, 216, 173, 199, 137, 95, 132, 222, 243, 195, 81, 60, 205,
	52, 65, 209, 125, 137, 5, 52, 219, 165, 248, 35, 173, 57, 200, 182, 162, 148, 70,
	62, 102, 21, 220, 158, 71, 98, 47, 231, 196, 58, 8, 70, 160, 177, 159, 50, 20, 187,
	31, 249, 68, 26, 142, 171, 239, 193, 10, 174, 14, 80, 238, 114, 124, 185, 253, 246,
	47, 67, 37, 69, 70, 9, 69, 135, 13, 195, 253, 8, 241, 175, 170, 75, 231, 7, 92, 18,
	38, 132, 65, 146, 202, 130, 238, 224, 30, 113, 168, 241, 159, 131, 238, 67, 1, 244,
	74, 172, 86, 95, 192, 236, 198, 188, 81, 67, 49, 230, 166, 52, 224, 238, 11, 252,
	0, 179, 56, 209, 231, 62, 146, 106, 18, 217, 138, 89, 110, 240, 255, 192,
}

func TestCFB8AzaleaVector(t *testing.T) {
	enc, dec := newCiphers([16]byte([]byte("1234567890123456")))
	data := make([]byte, 256)
	for i := range data {
		data[i] = byte(i)
	}
	enc.XORKeyStream(data[:10], data[:10])
	enc.XORKeyStream(data[10:], data[10:])
	if !bytes.Equal(data, azaleaCiphertext) {
		t.Fatalf("got %v", data)
	}
	dec.XORKeyStream(data, data)
	for i, b := range data {
		if b != byte(i) {
			t.Fatalf("decrypted byte %d is %d", i, b)
		}
	}
}

func TestCFB8PanicsOnShortOutput(t *testing.T) {
	enc, _ := newCiphers([16]byte{})
	defer func() {
		if recover() == nil {
			t.Fatal("expected a panic")
		}
	}()
	enc.XORKeyStream(make([]byte, 1), make([]byte, 2))
}

// newCiphers is both directions of a stream with its key as the IV.
func newCiphers(key [16]byte) (enc, dec cipher.Stream) {
	return NewCFB8Encrypter(newBlock(key), key[:]), NewCFB8Decrypter(newBlock(key), key[:])
}
