package core

import (
	"fmt"
	"strings"

	"azaleajs/internal/buf"
)

const DefaultNamespace = "minecraft"

// Identifier is a namespaced id such as minecraft:stone, once called a
// resource location. The zero value is minecraft: with an empty path, as
// azalea's default. Identifiers compare equal when their namespace and path
// do, so minecraft:stone and stone are the same map key.
type Identifier struct {
	// ns is empty for the minecraft namespace.
	ns   string
	path string
}

// NewIdentifier splits text the way azalea's Identifier::new does, without
// validating it: no colon means the minecraft namespace, a leading colon is
// dropped, and everything after the first colon is the path.
func NewIdentifier(text string) Identifier {
	i := strings.IndexByte(text, ':')
	switch {
	case i < 0:
		return Identifier{path: text}
	case i == 0:
		return Identifier{path: text[1:]}
	}
	return IdentifierFromParts(text[:i], text[i+1:])
}

func IdentifierFromParts(namespace, path string) Identifier {
	if namespace == DefaultNamespace {
		namespace = ""
	}
	return Identifier{ns: namespace, path: path}
}

// MinecraftID is minecraft:path.
func MinecraftID(path string) Identifier { return Identifier{path: path} }

func (id Identifier) Namespace() string {
	if id.ns == "" {
		return DefaultNamespace
	}
	return id.ns
}

func (id Identifier) Path() string { return id.path }

func (id Identifier) String() string { return id.Namespace() + ":" + id.path }

// Is reports whether id is minecraft:path.
func (id Identifier) Is(path string) bool { return id.ns == "" && id.path == path }

func (id Identifier) MarshalText() ([]byte, error) { return []byte(id.String()), nil }

func (id *Identifier) UnmarshalText(text []byte) error {
	*id = NewIdentifier(string(text))
	return nil
}

// InvalidIdentifierError is vanilla's ResourceLocationException.
type InvalidIdentifierError struct {
	Text   string
	Reason string
}

func (e *InvalidIdentifierError) Error() string {
	return fmt.Sprintf("%s: %s", e.Reason, e.Text)
}

// ParseIdentifier is vanilla's Identifier.parse: it splits like
// NewIdentifier and rejects a namespace outside [a-z0-9_.-] or a path outside
// [a-z0-9_.-/].
func ParseIdentifier(text string) (Identifier, error) {
	namespace, path := DefaultNamespace, text
	if i := strings.IndexByte(text, ':'); i >= 0 {
		path = text[i+1:]
		if i >= 1 {
			namespace = text[:i]
		}
	}
	if !IsValidNamespace(namespace) {
		return Identifier{}, &InvalidIdentifierError{Text: text, Reason: "Non [a-z0-9_.-] character in namespace of location"}
	}
	if !IsValidPath(path) {
		return Identifier{}, &InvalidIdentifierError{Text: text, Reason: "Non [a-z0-9/._-] character in path of location"}
	}
	return IdentifierFromParts(namespace, path), nil
}

func IsValidNamespace(namespace string) bool {
	for i := range len(namespace) {
		if !validNamespaceChar(namespace[i]) {
			return false
		}
	}
	return true
}

func IsValidPath(path string) bool {
	for i := range len(path) {
		if c := path[i]; c != '/' && !validNamespaceChar(c) {
			return false
		}
	}
	return true
}

func validNamespaceChar(c byte) bool {
	return c == '_' || c == '-' || c == '.' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9'
}

func ReadIdentifier(r *buf.Reader) Identifier { return NewIdentifier(r.Text()) }

func WriteIdentifier(w *buf.Writer, id Identifier) { w.Text(id.String()) }
