package client

import "azaleajs/internal/core"

// StartMiningBlock is StartMiningBlockEvent: force mines the block even
// when it isn't the one looked at.
func (c *Client) StartMiningBlock(pos core.BlockPos, force bool) {
	c.message(func(m *frameMessages) {
		m.startMining = append(m.startMining, startMiningRequest{pos: pos, force: force})
	})
}

// HasTicksConnected reports the TicksConnected counter present: from the
// login packet until disconnecting.
func (c *Client) HasTicksConnected() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hasTicks
}
