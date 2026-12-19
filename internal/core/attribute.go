package core

import "azaleajs/internal/buf"

// AttributeModifierOperation is how an attribute modifier combines with the
// base value.
type AttributeModifierOperation int32

const (
	AddValue AttributeModifierOperation = iota
	AddMultipliedBase
	AddMultipliedTotal
	attributeModifierOperationCount
)

var attributeModifierOperationNames = [attributeModifierOperationCount]string{
	"add_value", "add_multiplied_base", "add_multiplied_total",
}

func (o AttributeModifierOperation) String() string {
	return enumName(attributeModifierOperationNames[:], "AttributeModifierOperation", o)
}

func ParseAttributeModifierOperation(name string) (AttributeModifierOperation, bool) {
	return parseEnum[AttributeModifierOperation](attributeModifierOperationNames[:], name)
}

func ReadAttributeModifierOperation(r *buf.Reader) AttributeModifierOperation {
	return readEnum[AttributeModifierOperation](r, int32(attributeModifierOperationCount))
}

func WriteAttributeModifierOperation(w *buf.Writer, o AttributeModifierOperation) { writeEnum(w, o) }
