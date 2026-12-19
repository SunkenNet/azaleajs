package conn

import (
	"crypto/aes"
	"crypto/cipher"
)

// The shift register slides along a longer buffer so that each byte costs one
// store instead of a 16-byte shift; it is copied back once per window.
const cfb8Window = 1024

type cfb8 struct {
	block   cipher.Block
	size    int
	reg     []byte
	pos     int
	out     []byte
	decrypt bool
}

// NewCFB8Encrypter is CFB mode with an 8-bit segment, as Minecraft uses with
// AES-128 and the shared secret as both key and IV.
func NewCFB8Encrypter(block cipher.Block, iv []byte) cipher.Stream {
	return newCFB8(block, iv, false)
}

func NewCFB8Decrypter(block cipher.Block, iv []byte) cipher.Stream {
	return newCFB8(block, iv, true)
}

func newCFB8(block cipher.Block, iv []byte, decrypt bool) *cfb8 {
	size := block.BlockSize()
	if len(iv) != size {
		panic("conn: CFB8 IV length must equal the block size")
	}
	reg := make([]byte, max(cfb8Window, 2*size))
	copy(reg, iv)
	return &cfb8{block: block, size: size, reg: reg, out: make([]byte, size), decrypt: decrypt}
}

func (x *cfb8) XORKeyStream(dst, src []byte) {
	if len(dst) < len(src) {
		panic("conn: CFB8 output smaller than input")
	}
	for i, in := range src {
		x.block.Encrypt(x.out, x.reg[x.pos:x.pos+x.size])
		c := in ^ x.out[0]
		dst[i] = c
		if x.decrypt {
			x.reg[x.pos+x.size] = in
		} else {
			x.reg[x.pos+x.size] = c
		}
		x.pos++
		if x.pos+x.size == len(x.reg) {
			copy(x.reg, x.reg[x.pos:])
			x.pos = 0
		}
	}
}

func newCiphers(key [16]byte) (enc, dec cipher.Stream) {
	block, err := aes.NewCipher(key[:])
	if err != nil {
		panic(err)
	}
	return NewCFB8Encrypter(block, key[:]), NewCFB8Decrypter(block, key[:])
}
