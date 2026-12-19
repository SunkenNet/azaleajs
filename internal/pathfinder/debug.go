package pathfinder

import "azaleajs/internal/core"

// debugRenderPathWithParticles draws the path with /particle commands every
// third tick: green for the current move, red where blocks are mined, cyan
// otherwise. The bot needs operator permissions and a ChatSender.
func (p *Pathfinder) debugRenderPathWithParticles(bot Bot) {
	chat, ok := bot.(ChatSender)
	if !ok {
		return
	}
	if p.debugTicks >= 2 {
		p.debugTicks = 0
	} else {
		p.debugTicks++
		return
	}
	e := p.executing
	if e == nil || len(e.Path) == 0 {
		return
	}
	w := bot.World()

	start := e.LastReachedNode
	for i, edge := range e.Path {
		end := edge.Target
		startVec, endVec := start.Center(), end.Center()
		steps := int(startVec.DistanceTo(endVec) * 4)

		target, _ := w.GetBlockState(end)
		above, _ := w.GetBlockState(end.Up(1))
		// not every mined block, but good enough for debugging
		mining := ShouldMineBlockState(target) || ShouldMineBlockState(above)

		color := "0,1,1"
		switch {
		case i == 0:
			color = "0,1,0"
		case mining:
			color = "1,0,0"
		}

		for step := range steps {
			percent := float64(step) / float64(steps)
			pos := core.Vec3{
				X: startVec.X + float64((endVec.X-startVec.X)*percent),
				Y: startVec.Y + float64((endVec.Y-startVec.Y)*percent),
				Z: startVec.Z + float64((endVec.Z-startVec.Z)*percent),
			}
			chat.SendChat("/particle dust{color:[" + color + "],scale:1} " + pos.String() + " 0 0 0 0 1")
		}
		start = end
	}
}
