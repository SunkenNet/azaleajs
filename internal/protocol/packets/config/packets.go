// Package config holds the packets of the configuration state, between login and play, ported from
// azalea-protocol's packets/config.
package config

import (
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundPacket interface {
	common.Packet
	clientboundPacket()
}

type ServerboundPacket interface {
	common.Packet
	serverboundPacket()
}

var clientbound = []func() ClientboundPacket{
	packetid.ConfigurationClientboundClearDialog:           func() ClientboundPacket { return new(ClientboundClearDialog) },
	packetid.ConfigurationClientboundCommands:              func() ClientboundPacket { return new(ClientboundCommands) },
	packetid.ConfigurationClientboundCodeOfConduct:         func() ClientboundPacket { return new(ClientboundCodeOfConduct) },
	packetid.ConfigurationClientboundCookieRequest:         func() ClientboundPacket { return new(ClientboundCookieRequest) },
	packetid.ConfigurationClientboundCustomPayload:         func() ClientboundPacket { return new(ClientboundCustomPayload) },
	packetid.ConfigurationClientboundCustomReportDetails:   func() ClientboundPacket { return new(ClientboundCustomReportDetails) },
	packetid.ConfigurationClientboundDisconnect:            func() ClientboundPacket { return new(ClientboundDisconnect) },
	packetid.ConfigurationClientboundFinishConfiguration:   func() ClientboundPacket { return new(ClientboundFinishConfiguration) },
	packetid.ConfigurationClientboundKeepAlive:             func() ClientboundPacket { return new(ClientboundKeepAlive) },
	packetid.ConfigurationClientboundPing:                  func() ClientboundPacket { return new(ClientboundPing) },
	packetid.ConfigurationClientboundPostEffects:           func() ClientboundPacket { return new(ClientboundPostEffects) },
	packetid.ConfigurationClientboundRegistryData:          func() ClientboundPacket { return new(ClientboundRegistryData) },
	packetid.ConfigurationClientboundResetChat:             func() ClientboundPacket { return new(ClientboundResetChat) },
	packetid.ConfigurationClientboundResourcePackPop:       func() ClientboundPacket { return new(ClientboundResourcePackPop) },
	packetid.ConfigurationClientboundResourcePackPush:      func() ClientboundPacket { return new(ClientboundResourcePackPush) },
	packetid.ConfigurationClientboundSelectKnownPacks:      func() ClientboundPacket { return new(ClientboundSelectKnownPacks) },
	packetid.ConfigurationClientboundServerLinks:           func() ClientboundPacket { return new(ClientboundServerLinks) },
	packetid.ConfigurationClientboundShowDialog:            func() ClientboundPacket { return new(ClientboundShowDialog) },
	packetid.ConfigurationClientboundStoreCookie:           func() ClientboundPacket { return new(ClientboundStoreCookie) },
	packetid.ConfigurationClientboundTransfer:              func() ClientboundPacket { return new(ClientboundTransfer) },
	packetid.ConfigurationClientboundUpdateEnabledFeatures: func() ClientboundPacket { return new(ClientboundUpdateEnabledFeatures) },
	packetid.ConfigurationClientboundUpdateTags:            func() ClientboundPacket { return new(ClientboundUpdateTags) },
}

var serverbound = []func() ServerboundPacket{
	packetid.ConfigurationServerboundAcceptCodeOfConduct: func() ServerboundPacket { return new(ServerboundAcceptCodeOfConduct) },
	packetid.ConfigurationServerboundClientInformation:   func() ServerboundPacket { return new(ServerboundClientInformation) },
	packetid.ConfigurationServerboundCookieResponse:      func() ServerboundPacket { return new(ServerboundCookieResponse) },
	packetid.ConfigurationServerboundCustomClickAction:   func() ServerboundPacket { return new(ServerboundCustomClickAction) },
	packetid.ConfigurationServerboundCustomPayload:       func() ServerboundPacket { return new(ServerboundCustomPayload) },
	packetid.ConfigurationServerboundFinishConfiguration: func() ServerboundPacket { return new(ServerboundFinishConfiguration) },
	packetid.ConfigurationServerboundKeepAlive:           func() ServerboundPacket { return new(ServerboundKeepAlive) },
	packetid.ConfigurationServerboundPong:                func() ServerboundPacket { return new(ServerboundPong) },
	packetid.ConfigurationServerboundResourcePack:        func() ServerboundPacket { return new(ServerboundResourcePack) },
	packetid.ConfigurationServerboundSelectKnownPacks:    func() ServerboundPacket { return new(ServerboundSelectKnownPacks) },
}

func DecodeClientbound(id int32, payload []byte) (ClientboundPacket, error) {
	return common.Decode(packetid.Configuration, packetid.Clientbound, clientbound, id, payload)
}

func DecodeServerbound(id int32, payload []byte) (ServerboundPacket, error) {
	return common.Decode(packetid.Configuration, packetid.Serverbound, serverbound, id, payload)
}

func NewClientbound(id int32) (ClientboundPacket, bool) { return common.New(clientbound, id) }

func NewServerbound(id int32) (ServerboundPacket, bool) { return common.New(serverbound, id) }
