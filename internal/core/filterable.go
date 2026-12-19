package core

import "azaleajs/internal/buf"

// Filterable is a book's text: the raw value and, when the server's chat
// filter changed it, the filtered one.
type Filterable[T any] struct {
	Raw      T
	Filtered *T
}

func ReadFilterable[T any](r *buf.Reader, read func(*buf.Reader) T) Filterable[T] {
	return Filterable[T]{Raw: read(r), Filtered: buf.Option(r, read)}
}

func WriteFilterable[T any](w *buf.Writer, f Filterable[T], write func(*buf.Writer, T)) {
	write(w, f.Raw)
	buf.WriteOption(w, f.Filtered, write)
}
