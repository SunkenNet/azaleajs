package packettest

import (
	"reflect"

	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/registry"
)

var debugValueTypes = map[registry.DebugSubscription]reflect.Type{
	registry.DebugSubscriptionBees:                     reflect.TypeFor[common.DebugBeeInfo](),
	registry.DebugSubscriptionBrains:                   reflect.TypeFor[common.DebugBrainDump](),
	registry.DebugSubscriptionBreezes:                  reflect.TypeFor[common.DebugBreezeInfo](),
	registry.DebugSubscriptionGoalSelectors:            reflect.TypeFor[common.DebugGoalInfo](),
	registry.DebugSubscriptionEntityPaths:              reflect.TypeFor[common.DebugPathInfo](),
	registry.DebugSubscriptionEntityBlockIntersections: reflect.TypeFor[common.DebugEntityBlockIntersection](),
	registry.DebugSubscriptionBeeHives:                 reflect.TypeFor[common.DebugHiveInfo](),
	registry.DebugSubscriptionPois:                     reflect.TypeFor[common.DebugPoiInfo](),
	registry.DebugSubscriptionRedstoneWireOrientations: reflect.TypeFor[common.DebugRedstoneOrientation](),
	registry.DebugSubscriptionRaids:                    reflect.TypeFor[common.DebugRaids](),
	registry.DebugSubscriptionStructures:               reflect.TypeFor[common.DebugStructures](),
	registry.DebugSubscriptionGameEventListeners:       reflect.TypeFor[common.DebugGameEventListenerInfo](),
	registry.DebugSubscriptionNeighborUpdates:          reflect.TypeFor[common.DebugNeighborUpdate](),
	registry.DebugSubscriptionGameEvents:               reflect.TypeFor[common.DebugGameEventInfo](),
}

// debugValue is a value of the type kind carries.
func debugValue(kind registry.DebugSubscription, seed int) common.DebugValue {
	t, ok := debugValueTypes[kind]
	if !ok {
		return common.DebugEmpty{}
	}
	v := reflect.New(t).Elem()
	fill(v, seed, 1)
	return v.Interface().(common.DebugValue)
}

func init() {
	RegisterHook(func(seed int) core.Difficulty { return core.Difficulty(seed % 4) })
	RegisterHook(func(seed int) core.GameMode { return core.GameMode(seed % 4) })
	RegisterHook(func(seed int) core.OptionalGameMode {
		if seed%5 == 4 {
			return core.OptionalGameMode{}
		}
		return core.SomeGameMode(core.GameMode(seed % 4))
	})
	RegisterHook(func(seed int) core.HeightmapKind { return core.HeightmapKind(seed % 6) })
	RegisterHook(func(seed int) core.ObjectiveCriteria { return core.ObjectiveCriteria(seed % 2) })
	RegisterHook(func(seed int) core.FixedBitSet {
		set := core.NewFixedBitSet(20)
		for i := range 20 {
			set.SetTo(i, (i+seed)%3 == 0)
		}
		return set
	})
	RegisterHook(func(seed int) common.DebugSubscriptionEvent {
		kind := registry.DebugSubscription(seed % registry.NumDebugSubscription)
		return common.DebugSubscriptionEvent{Kind: kind, Value: debugValue(kind, seed)}
	})
	RegisterHook(func(seed int) common.DebugSubscriptionUpdate {
		kind := registry.DebugSubscription(seed % registry.NumDebugSubscription)
		if seed%5 == 4 {
			return common.DebugSubscriptionUpdate{Kind: kind}
		}
		return common.DebugSubscriptionUpdate{Kind: kind, Value: debugValue(kind, seed)}
	})
}
