package client

import "azaleajs/internal/protocol/packetid"

func swarmTickSource(opts SwarmOptions) *tickSource {
	if opts.ManualTicks {
		return &tickSource{subs: map[*Client]struct{}{}, stop: make(chan struct{})}
	}
	return newTickSource(TickInterval)
}

// Tick runs a game tick for every bot of a swarm made with ManualTicks.
func (s *Swarm) Tick() { s.ticks.tick() }

// AddSimulated adds a bot with no connection, in the configuration state
// and ticked with the swarm: clientbound packets are injected with
// InjectPacket, and what it sends only reaches Options.OnSend. Close stops
// it.
func (s *Swarm) AddSimulated(opts Options) *Client {
	s.share(&opts)
	if opts.Logger == nil {
		opts.Logger = s.opts.Logger
	}
	c := newClient(opts)
	c.session = 1
	c.state = packetid.Configuration
	c.inConfig = true
	c.actions = append(c.actions, c.sendBrandAndInformation)
	if !s.track(c) {
		return nil
	}
	c.ticks.add(c)
	go c.run()
	go func() {
		<-c.closing()
		c.stop()
	}()
	return c
}
