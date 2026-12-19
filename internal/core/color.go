package core

import "azaleajs/internal/buf"

// RgbColor is a color packed as 0xRRGGBB.
type RgbColor uint32

func NewRgbColor(r, g, b uint8) RgbColor { return RgbColor(uint32(r)<<16 | uint32(g)<<8 | uint32(b)) }

// RgbColorFromFloats takes components in 0..1, truncating each times 255.
func RgbColorFromFloats(r, g, b float32) RgbColor {
	return NewRgbColor(saturateUint8(float64(r*255)), saturateUint8(float64(g*255)), saturateUint8(float64(b*255)))
}

func (c RgbColor) Red() uint8   { return uint8(c >> 16) }
func (c RgbColor) Green() uint8 { return uint8(c >> 8) }
func (c RgbColor) Blue() uint8  { return uint8(c) }

func ReadRgbColor(r *buf.Reader) RgbColor { return RgbColor(r.U32()) }

func WriteRgbColor(w *buf.Writer, c RgbColor) { w.U32(uint32(c)) }

// ArgbColor is a color packed as 0xAARRGGBB.
type ArgbColor uint32

func NewArgbColor(a, r, g, b uint8) ArgbColor {
	return ArgbColor(uint32(a)<<24 | uint32(r)<<16 | uint32(g)<<8 | uint32(b))
}

func (c ArgbColor) Alpha() uint8 { return uint8(c >> 24) }

func ReadArgbColor(r *buf.Reader) ArgbColor { return ArgbColor(r.U32()) }

func WriteArgbColor(w *buf.Writer, c ArgbColor) { w.U32(uint32(c)) }
