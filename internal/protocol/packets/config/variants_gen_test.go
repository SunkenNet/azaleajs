package config_test

import (
	"azaleajs/internal/protocol/packets/config"
	"azaleajs/internal/protocol/packets/packettest"
)

func init() {
	packettest.RegisterEnum(config.ResourcePackActionSuccessfullyLoaded, config.ResourcePackActionDeclined, config.ResourcePackActionFailedDownload, config.ResourcePackActionAccepted, config.ResourcePackActionInvalidUrl, config.ResourcePackActionFailedReload, config.ResourcePackActionDiscarded)
}
