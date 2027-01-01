package bedrock

import (
	"encoding/binary"
	"fmt"
	"image"
)

const tgaHeader = 18

// Truecolor, grayscale and colour-mapped TGA, raw or run-length encoded.
func decodeTGA(data []byte) (*image.NRGBA, error) {
	if len(data) < tgaHeader {
		return nil, fmt.Errorf("tga: short header")
	}
	idLength, colorMap, kind := int(data[0]), data[1], data[2]
	mapFirst, mapLength, mapBits := int(binary.LittleEndian.Uint16(data[3:])), int(binary.LittleEndian.Uint16(data[5:])), int(data[7])
	w, h := int(binary.LittleEndian.Uint16(data[12:])), int(binary.LittleEndian.Uint16(data[14:]))
	bits, descriptor := int(data[16]), data[17]
	gray := kind == 3 || kind == 11
	mapped := kind == 1 || kind == 9
	rle := kind == 9 || kind == 10 || kind == 11
	switch {
	case kind != 1 && kind != 2 && kind != 3 && kind != 9 && kind != 10 && kind != 11:
		return nil, fmt.Errorf("tga: image type %d is unsupported", kind)
	case gray && bits != 8 && bits != 16, mapped && bits != 8 && bits != 16, !gray && !mapped && bits != 24 && bits != 32:
		return nil, fmt.Errorf("tga: %d-bit image type %d is unsupported", bits, kind)
	case mapped && (colorMap != 1 || mapLength == 0 || mapBits != 15 && mapBits != 16 && mapBits != 24 && mapBits != 32):
		return nil, fmt.Errorf("tga: bad colour map")
	}
	if w == 0 || h == 0 || w > maxTextureSide || h > maxTextureSide {
		return nil, fmt.Errorf("tga: size %dx%d out of range", w, h)
	}
	size := bits / 8
	src := data[min(len(data), tgaHeader+idLength):]
	var palette [][4]byte
	if colorMap == 1 {
		entry := (mapBits + 7) / 8
		if len(src) < mapLength*entry {
			return nil, fmt.Errorf("tga: truncated colour map")
		}
		for i := range mapLength {
			palette = append(palette, tgaColor(src[i*entry:], mapBits))
		}
		src = src[mapLength*entry:]
	}
	pixels := make([]byte, 0, w*h*size)
	if !rle {
		if len(src) < w*h*size {
			return nil, fmt.Errorf("tga: truncated pixels")
		}
		pixels = src[:w*h*size]
	} else {
		for len(pixels) < w*h*size {
			if len(src) < 1 {
				return nil, fmt.Errorf("tga: truncated run")
			}
			header := src[0]
			count := int(header&0x7f) + 1
			src = src[1:]
			if len(pixels)+count*size > w*h*size {
				return nil, fmt.Errorf("tga: run past the image")
			}
			if header&0x80 != 0 {
				if len(src) < size {
					return nil, fmt.Errorf("tga: truncated run")
				}
				for range count {
					pixels = append(pixels, src[:size]...)
				}
				src = src[size:]
			} else {
				if len(src) < count*size {
					return nil, fmt.Errorf("tga: truncated run")
				}
				pixels = append(pixels, src[:count*size]...)
				src = src[count*size:]
			}
		}
	}
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	topDown, rightToLeft := descriptor&0x20 != 0, descriptor&0x10 != 0
	for y := range h {
		row := y
		if !topDown {
			row = h - 1 - y
		}
		for x := range w {
			col := x
			if rightToLeft {
				col = w - 1 - x
			}
			p := pixels[(y*w+x)*size:]
			o := im.PixOffset(col, row)
			switch {
			case mapped:
				index := int(p[0])
				if size == 2 {
					index = int(binary.LittleEndian.Uint16(p))
				}
				index -= mapFirst
				if index < 0 || index >= len(palette) {
					return nil, fmt.Errorf("tga: colour index out of range")
				}
				c := palette[index]
				copy(im.Pix[o:o+4], c[:])
			case gray:
				im.Pix[o], im.Pix[o+1], im.Pix[o+2], im.Pix[o+3] = p[0], p[0], p[0], 255
				if size == 2 {
					im.Pix[o+3] = p[1]
				}
			default:
				im.Pix[o], im.Pix[o+1], im.Pix[o+2], im.Pix[o+3] = p[2], p[1], p[0], 255
				if size == 4 {
					im.Pix[o+3] = p[3]
				}
			}
		}
	}
	return im, nil
}

// A colour-map entry in BGR(A) order; 15 and 16-bit entries are 5-5-5.
func tgaColor(p []byte, bits int) [4]byte {
	switch bits {
	case 15, 16:
		v := binary.LittleEndian.Uint16(p)
		scale := func(c uint16) byte { return byte(c * 255 / 31) }
		return [4]byte{scale(v >> 10 & 31), scale(v >> 5 & 31), scale(v & 31), 255}
	case 24:
		return [4]byte{p[2], p[1], p[0], 255}
	}
	return [4]byte{p[2], p[1], p[0], p[3]}
}
