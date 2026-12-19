package nbt

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"errors"
	"fmt"
	"io"

	"azaleajs/internal/buf"
)

type Compression uint8

const (
	Uncompressed Compression = iota
	Gzip
	Zlib
)

var compressionNames = [...]string{Uncompressed: "uncompressed", Gzip: "gzip", Zlib: "zlib"}

func (c Compression) String() string {
	if int(c) < len(compressionNames) {
		return compressionNames[c]
	}
	return fmt.Sprintf("Compression(%d)", uint8(c))
}

// MaxFileSize bounds the decompressed size of a file DecodeFile accepts, so a
// small compressed file cannot expand without limit.
const MaxFileSize = 64 << 20

var ErrFileTooLarge = fmt.Errorf("NBT file is larger than %d bytes decompressed", MaxFileSize)

// DetectCompression looks at the first bytes of a file: the gzip magic, a
// valid zlib header, or else plain NBT.
func DetectCompression(data []byte) Compression {
	switch {
	case len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b:
		return Gzip
	case len(data) >= 2 && data[0]&0x0f == 8 && data[0]>>4 <= 7 && (uint16(data[0])<<8|uint16(data[1]))%31 == 0:
		return Zlib
	}
	return Uncompressed
}

// DecodeFile reads a file's named root, decompressing it first when it is
// gzip or zlib. A file that is a lone End id has no root (nil). Bytes after
// the root are ignored, as simdnbt ignores them.
func DecodeFile(data []byte) (*Named, Compression, error) {
	compression := DetectCompression(data)
	raw, err := decompress(data, compression)
	if err != nil {
		return nil, compression, err
	}
	r := buf.NewReader(raw)
	named := ReadNamed(r)
	if r.Err() != nil {
		return nil, compression, r.Err()
	}
	return named, compression, nil
}

func decompress(data []byte, compression Compression) ([]byte, error) {
	var stream io.ReadCloser
	var err error
	switch compression {
	case Uncompressed:
		if len(data) > MaxFileSize {
			return nil, ErrFileTooLarge
		}
		return data, nil
	case Gzip:
		stream, err = gzip.NewReader(bytes.NewReader(data))
	case Zlib:
		stream, err = zlib.NewReader(bytes.NewReader(data))
	default:
		return nil, fmt.Errorf("unknown compression %v", compression)
	}
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	raw, err := io.ReadAll(io.LimitReader(stream, MaxFileSize+1))
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(raw) > MaxFileSize {
		return nil, ErrFileTooLarge
	}
	return raw, nil
}

// EncodeFile writes a named root (nil writes a lone End id) and compresses it.
func EncodeFile(n *Named, compression Compression) ([]byte, error) {
	var w buf.Writer
	WriteNamed(&w, n)
	if w.Err() != nil {
		return nil, w.Err()
	}
	var out bytes.Buffer
	var stream io.WriteCloser
	switch compression {
	case Uncompressed:
		return w.B, nil
	case Gzip:
		stream = gzip.NewWriter(&out)
	case Zlib:
		stream = zlib.NewWriter(&out)
	default:
		return nil, fmt.Errorf("unknown compression %v", compression)
	}
	if _, err := stream.Write(w.B); err != nil {
		return nil, err
	}
	if err := stream.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// Decode reads one network tag that must take all of data.
func Decode(data []byte) (Tag, error) {
	r := buf.NewReader(data)
	t := ReadTag(r)
	if err := r.Done(); err != nil {
		return nil, err
	}
	return t, nil
}
