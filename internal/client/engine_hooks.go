package client

import "azaleajs/internal/protocol/packetid"

func swarmTickSource(opts SwarmOptions) *tickSource {
	if opts.ManualTicks {
		return &tickSource{stop: make(chan struct{})}
	}
	return newTickSource(TickInterval)
}

// Tick gives every bot one game tick, for a swarm with ManualTicks.
func (s *Swarm) Tick() { s.TickGroups(func(bool) {}) }

// TickGroups is Tick with ticked called each time a group of bots has had
// its tick and its events were handled, from any goroutine. One call has
// last set: by then every bot has had it, though the call for an earlier
// group may still follow. A bot that another goroutine runs a frame of at
// that moment has its tick there, which may be later.
func (s *Swarm) TickGroups(ticked func(last bool)) { s.ticks.tick(ticked) }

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
	go func() {
		<-c.closing()
		c.stop()
	}()
	return c
}
