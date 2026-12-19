package physics

// GameTick split at the points where azalea-client schedules its own
// systems between the physics ones: LoadedStage, then MovementStage, then
// PoseStage run in that order are exactly GameTick.

// GameTick is azalea's GameTick schedule for one entity, in its system
// order. It returns the packets the tick sends, in order.
func GameTick(env Env, b *Body) []Packet {
	return poseStage(env, b, movementStage(env, b, loadedStage(env, b, nil)))
}

// LoadedStage is update_in_loaded_chunk and player_loaded_packet.
func LoadedStage(env Env, b *Body) []Packet { return loadedStage(env, b, nil) }

func loadedStage(env Env, b *Body, out []Packet) []Packet {
	b.InLoadedChunk = env.World.Chunks.Get(b.Position.ChunkPos()) != nil
	if b.Player != nil && !b.ClientLoaded && b.InLoadedChunk {
		b.ClientLoaded = true
		out = append(out, PlayerLoadedPacket{})
	}
	return out
}

// MovementStage is PhysicsSystems: input, fluids, ai step, travel and
// block effects.
func MovementStage(env Env, b *Body) []Packet { return movementStage(env, b, nil) }

func movementStage(env Env, b *Body, out []Packet) []Packet {
	p := b.Player
	if p != nil {
		tickControls(p)
		if b.ClientLoaded {
			localPlayerAiStep(env, b)
			out = processFallFlyingActivation(b, out)
		}
		out = sendPlayerInput(b, out)
	}
	if b.ClientLoaded {
		updateInWaterStateAndDoFluidPushing(b, env.World)
	}
	b.Physics.OldPosition = b.Position
	if b.ClientLoaded {
		if p != nil {
			aiStep(env, b)
		}
		travel(env, b)
		applyEffectsFromBlocks(env.World, b)
	}
	return out
}

// PoseStage is update_pose, the geometry update, send_sprinting_if_needed
// and send_position.
func PoseStage(env Env, b *Body) []Packet { return poseStage(env, b, nil) }

func poseStage(env Env, b *Body, out []Packet) []Packet {
	p := b.Player
	if p == nil {
		return out
	}
	updatePose(env, b)
	b.Dimensions = CalculateDimensions(b.Kind, p.Pose)
	b.Physics.BoundingBox = b.Dimensions.BoundingBox(b.Position)
	out = sendSprintingIfNeeded(p, out)
	if b.ClientLoaded && p.LastSentLook != nil {
		out = sendPosition(b, out)
	}
	return out
}
