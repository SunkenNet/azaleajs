package registry

import "sync"

// DataSerializer is the type id of an entity data (metadata) value on the wire.
type DataSerializer uint8

func (s DataSerializer) String() string {
	if s >= dataSerializerCount {
		return "unknown"
	}
	return dataSerializerNames[s]
}

func (s DataSerializer) Valid() bool { return s < dataSerializerCount }

type MobCategory uint8

func (c MobCategory) String() string {
	if c >= mobCategoryCount {
		return "unknown"
	}
	return mobCategoryNames[c]
}

type EntityDimensions struct {
	Width     float32
	Height    float32
	EyeHeight float32
	Fixed     bool
}

type entityInfo struct {
	width          float32
	height         float32
	eyeHeight      float32
	fixed          bool
	category       MobCategory
	fireImmune     bool
	trackingRange  int32
	updateInterval int32
	class          uint16
}

type entityClass struct {
	name       string
	parent     int16
	firstField uint16
	fieldCount uint8
}

type entityField struct {
	serializer DataSerializer
	name       string
}

// MetadataField is one synched data slot of an entity. Name is the Java
// accessor field, such as DATA_HEALTH_ID, and Class the class declaring it.
// Default is the game's initial value as text, when HasDefault is set.
type MetadataField struct {
	Index      uint8
	Serializer DataSerializer
	Name       string
	Class      string
	Default    string
	HasDefault bool
}

func (k EntityKind) info() *entityInfo {
	if !k.Valid() {
		return &entityInfo{}
	}
	return &entityInfos[k]
}

func (k EntityKind) Dimensions() EntityDimensions {
	i := k.info()
	return EntityDimensions{Width: i.width, Height: i.height, EyeHeight: i.eyeHeight, Fixed: i.fixed}
}

func (k EntityKind) Category() MobCategory { return k.info().category }

func (k EntityKind) FireImmune() bool { return k.info().fireImmune }

// ClientTrackingRange is in chunks.
func (k EntityKind) ClientTrackingRange() int { return int(k.info().trackingRange) }

// UpdateInterval is in ticks.
func (k EntityKind) UpdateInterval() int { return int(k.info().updateInterval) }

// Class is the simple name of the entity's Java class, such as "Zombie".
func (k EntityKind) Class() string {
	if !k.Valid() {
		return ""
	}
	return entityClasses[k.info().class].name
}

// ClassChain lists the entity's Java classes from its own up to Entity.
func (k EntityKind) ClassChain() []string {
	if !k.Valid() {
		return nil
	}
	var chain []string
	for c := int(k.info().class); c >= 0; c = int(entityClasses[c].parent) {
		chain = append(chain, entityClasses[c].name)
	}
	return chain
}

var metadataLayouts = sync.OnceValue(func() *[NumEntityKind][]MetadataField {
	var layouts [NumEntityKind][]MetadataField
	for k := range EntityKind(NumEntityKind) {
		var chain []int
		for c := int(entityInfos[k].class); c >= 0; c = int(entityClasses[c].parent) {
			chain = append(chain, c)
		}
		var fields []MetadataField
		for i := len(chain) - 1; i >= 0; i-- {
			c := &entityClasses[chain[i]]
			for f := c.firstField; f < c.firstField+uint16(c.fieldCount); f++ {
				fields = append(fields, MetadataField{
					Index:      uint8(len(fields)),
					Serializer: entityFields[f].serializer,
					Name:       entityFields[f].name,
					Class:      c.name,
				})
			}
		}
		if d := entityDefaults[k]; d != nil {
			for i := range fields {
				fields[i].Default = entityDefaultValues[d[i]]
				fields[i].HasDefault = true
			}
		}
		layouts[k] = fields
	}
	return &layouts
})

// Metadata lists the entity's synched data slots by index. Do not modify it.
func (k EntityKind) Metadata() []MetadataField {
	if !k.Valid() {
		return nil
	}
	return metadataLayouts()[k]
}
