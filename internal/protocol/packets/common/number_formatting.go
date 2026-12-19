package common

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/nbt"
	"azaleajs/internal/registry"
)

type NumberFormat interface{ isNumberFormat() }

type NumberFormatBlank struct{}

type NumberFormatStyled struct {
	Style *nbt.Compound
}

type NumberFormatFixed struct {
	Value chat.FormattedText
}

func (NumberFormatBlank) isNumberFormat()  {}
func (NumberFormatStyled) isNumberFormat() {}
func (NumberFormatFixed) isNumberFormat()  {}

func ReadNumberFormat(r *buf.Reader) NumberFormat {
	switch registry.Read[registry.NumberFormatKind](r) {
	case registry.NumberFormatKindStyled:
		return NumberFormatStyled{Style: nbt.ReadRoot(r)}
	case registry.NumberFormatKindFixed:
		return NumberFormatFixed{Value: chat.Read(r)}
	}
	return NumberFormatBlank{}
}

// WriteNumberFormat writes a styled format's NBT unnamed. azalea reads it as a
// named root but writes it unnamed; vanilla sends it unnamed, so both
// directions here use the unnamed form.
func WriteNumberFormat(w *buf.Writer, v NumberFormat) {
	switch v := v.(type) {
	case NumberFormatBlank:
		registry.Write(w, registry.NumberFormatKindBlank)
	case NumberFormatStyled:
		registry.Write(w, registry.NumberFormatKindStyled)
		nbt.WriteRoot(w, v.Style)
	case NumberFormatFixed:
		registry.Write(w, registry.NumberFormatKindFixed)
		chat.Write(w, v.Value)
	default:
		w.Failf("unknown NumberFormat variant %T", v)
	}
}
