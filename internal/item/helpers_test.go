package item

import (
	"reflect"

	"azaleajs/internal/buf"
)

func newWriter() *buf.Writer { return &buf.Writer{} }

func newReader(b []byte) *buf.Reader { return buf.NewReader(b) }

func valuesEqualAny(a, b any) bool { return valuesEqual(reflect.ValueOf(a), reflect.ValueOf(b)) }
