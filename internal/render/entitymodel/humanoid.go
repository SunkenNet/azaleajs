package entitymodel

type arm uint8

const (
	armRight arm = iota
	armLeft
)

type armPose uint8

const (
	armPoseEmpty armPose = iota
	armPoseItem
	armPoseBlock
	armPoseBowAndArrow
	armPoseThrowSpear
	armPoseCrossbowHold
	armPoseSpyglass
	armPoseTootHorn
	armPoseBrush
)

func (p armPose) twoHanded() bool {
	return p == armPoseBowAndArrow || p == armPoseCrossbowHold
}

// bipedState is the part of vanilla's BipedEntityRenderState (and its
// ancestors) that HumanoidModel.setAngles reads.
type bipedState struct {
	pitch                float32
	relativeHeadYaw      float32
	limbSwing            float32
	limbAmplitude        float32
	limbAmplitudeInverse float32
	leaningPitch         float32
	handSwingProgress    float32
	ageScale             float32
	gliding              bool
	hasVehicle           bool
	usingItem            bool
	sneaking             bool
	mainArm              arm
	preferredArm         arm
	leftArmPose          armPose
	rightArmPose         armPose
}

func newBipedState() bipedState {
	return bipedState{limbAmplitudeInverse: 1, ageScale: 1}
}

type humanoidParts struct {
	head, hat, body, rightArm, leftArm, rightLeg, leftLeg int
}

func newHumanoidParts(model *Model) (humanoidParts, bool) {
	root := model.Root
	head, okHead := root.Children["head"]
	if !okHead {
		return humanoidParts{}, false
	}
	hat, okHat := head.Children["hat"]
	body, okBody := root.Children["body"]
	rightArm, okRightArm := root.Children["right_arm"]
	leftArm, okLeftArm := root.Children["left_arm"]
	rightLeg, okRightLeg := root.Children["right_leg"]
	leftLeg, okLeftLeg := root.Children["left_leg"]
	if !okHat || !okBody || !okRightArm || !okLeftArm || !okRightLeg || !okLeftLeg {
		return humanoidParts{}, false
	}
	return humanoidParts{
		head: head.ID, hat: hat.ID, body: body.ID,
		rightArm: rightArm.ID, leftArm: leftArm.ID,
		rightLeg: rightLeg.ID, leftLeg: leftLeg.ID,
	}, true
}

func (h humanoidParts) setAngles(t modelTransforms, s *bipedState) {
	head := &t[h.head]
	head.Rotation[0] = s.pitch * (pi / 180)
	head.Rotation[1] = s.relativeHeadYaw * (pi / 180)
	if s.gliding {
		head.Rotation[0] = -pi / 4
	} else if s.leaningPitch > 0 {
		head.Rotation[0] = lerpAngle(s.leaningPitch, head.Rotation[0], -pi/4)
	}

	swing, amplitude, inverse := s.limbSwing, s.limbAmplitude, s.limbAmplitudeInverse
	rightArm, leftArm := &t[h.rightArm], &t[h.leftArm]
	rightLeg, leftLeg := &t[h.rightLeg], &t[h.leftLeg]
	body := &t[h.body]

	rightArm.Rotation[0] = cos32(swing*0.6662+pi) * 2 * amplitude * 0.5 / inverse
	leftArm.Rotation[0] = cos32(swing*0.6662) * 2 * amplitude * 0.5 / inverse
	rightLeg.Rotation[0] = cos32(swing*0.6662) * 1.4 * amplitude / inverse
	rightLeg.Rotation[1] = 0.005
	rightLeg.Rotation[2] = 0.005
	leftLeg.Rotation[0] = cos32(swing*0.6662+pi) * 1.4 * amplitude / inverse
	leftLeg.Rotation[1] = -0.005
	leftLeg.Rotation[2] = -0.005

	if s.hasVehicle {
		rightArm.Rotation[0] += -pi / 5
		leftArm.Rotation[0] += -pi / 5
		rightLeg.Rotation[0] = -1.4137167
		rightLeg.Rotation[1] = pi / 10
		rightLeg.Rotation[2] = 0.07853982
		leftLeg.Rotation[0] = -1.4137167
		leftLeg.Rotation[1] = -pi / 10
		leftLeg.Rotation[2] = -0.07853982
	}

	mainArmRight := s.mainArm == armRight
	twoHanded := s.rightArmPose.twoHanded()
	if mainArmRight {
		twoHanded = s.leftArmPose.twoHanded()
	}
	if !s.usingItem && mainArmRight != twoHanded {
		h.positionArm(t, s, h.leftArm, s.leftArmPose, false)
		h.positionArm(t, s, h.rightArm, s.rightArmPose, true)
	} else {
		h.positionArm(t, s, h.rightArm, s.rightArmPose, true)
		h.positionArm(t, s, h.leftArm, s.leftArmPose, false)
	}

	h.animateArms(t, s)

	if s.sneaking {
		body.Rotation[0] = 0.5
		rightArm.Rotation[0] += 0.4
		leftArm.Rotation[0] += 0.4
		rightLeg.Pivot[2] += 4
		leftLeg.Pivot[2] += 4
		head.Pivot[1] += 4.2
		body.Pivot[1] += 3.2
		leftArm.Pivot[1] += 3.2
		rightArm.Pivot[1] += 3.2
	}

	if s.leaningPitch > 0 {
		lean := s.leaningPitch
		limbPos := mod32(swing, 26)
		if !s.usingItem && limbPos < 14 {
			curve := swimmingCurve(limbPos) / swimmingCurve(14)
			leftArm.Rotation[0] = lerpAngle(lean, leftArm.Rotation[0], 0)
			leftArm.Rotation[1] = lerpAngle(lean, leftArm.Rotation[1], pi)
			leftArm.Rotation[2] = lerpAngle(lean, leftArm.Rotation[2], pi+1.8707964*curve)
			rightArm.Rotation[0] = lerp(lean, rightArm.Rotation[0], 0)
			rightArm.Rotation[1] = lerp(lean, rightArm.Rotation[1], pi)
			rightArm.Rotation[2] = lerp(lean, rightArm.Rotation[2], pi-1.8707964*curve)
		}
		leftLeg.Rotation[0] = lerp(lean, leftLeg.Rotation[0], 0.3*cos32(swing*0.33333334+pi))
		rightLeg.Rotation[0] = lerp(lean, rightLeg.Rotation[0], 0.3*cos32(swing*0.33333334))
	}
}

// Vanilla's positionRightArm and positionLeftArm differ only in the sign of
// the yaw offsets, which side carries.
func (h humanoidParts) positionArm(t modelTransforms, s *bipedState, part int, pose armPose, right bool) {
	side := float32(1)
	if right {
		side = -1
	}
	headRotation := t[h.head].Rotation
	arm := &t[part]
	switch pose {
	case armPoseEmpty:
		arm.Rotation[1] = 0
	case armPoseItem:
		arm.Rotation[0] = arm.Rotation[0]*0.5 - pi/10
		arm.Rotation[1] = 0
	case armPoseBlock:
		arm.Rotation[0] = arm.Rotation[0]*0.5 - 0.9424779 + clamp32(headRotation[0], -1.3962634, 0.43633232)
		arm.Rotation[1] = side*30*(pi/180) + clamp32(headRotation[1], -pi/6, pi/6)
	case armPoseBowAndArrow:
		arm.Rotation[1] = side*0.1 + headRotation[1]
		arm.Rotation[0] = -pi/2 + headRotation[0]
	case armPoseThrowSpear:
		arm.Rotation[0] = arm.Rotation[0]*0.5 - pi
		arm.Rotation[1] = 0
	case armPoseSpyglass:
		var sneaking float32
		if s.sneaking {
			sneaking = 0.2617994
		}
		arm.Rotation[0] = clamp32(headRotation[0]-1.9198622-sneaking, -2.4, 3.3)
		arm.Rotation[1] = headRotation[1] + side*0.2617994
	case armPoseTootHorn:
		arm.Rotation[0] = clamp32(headRotation[0], -1.2, 1.2) - 1.4835298
		arm.Rotation[1] = headRotation[1] + side*(pi/6)
	case armPoseBrush:
		arm.Rotation[0] = arm.Rotation[0]*0.5 - pi/5
		arm.Rotation[1] = 0
	case armPoseCrossbowHold:
	}
}

func (h humanoidParts) animateArms(t modelTransforms, s *bipedState) {
	progress := s.handSwingProgress
	if progress <= 0 {
		return
	}

	body := &t[h.body]
	body.Rotation[1] = sin32(sqrt32(progress)*pi*2) * 0.2
	if s.preferredArm == armLeft {
		body.Rotation[1] *= -1
	}
	bodyYaw := body.Rotation[1]

	rightArm, leftArm := &t[h.rightArm], &t[h.leftArm]
	rightArm.Pivot[2] = sin32(bodyYaw) * 5 * s.ageScale
	rightArm.Pivot[0] = -cos32(bodyYaw) * 5 * s.ageScale
	rightArm.Rotation[1] += bodyYaw
	leftArm.Pivot[2] = -sin32(bodyYaw) * 5 * s.ageScale
	leftArm.Pivot[0] = cos32(bodyYaw) * 5 * s.ageScale
	leftArm.Rotation[1] += bodyYaw
	leftArm.Rotation[0] += bodyYaw

	swinging := leftArm
	if s.preferredArm == armRight {
		swinging = rightArm
	}

	g := 1 - progress
	g *= g
	g *= g
	g = 1 - g
	i := sin32(g * pi)
	j := sin32(progress*pi) * -(t[h.head].Rotation[0] - 0.7) * 0.75

	swinging.Rotation[0] -= i*1.2 + j
	swinging.Rotation[1] += bodyYaw * 2
	swinging.Rotation[2] += sin32(progress*pi) * -0.4
}

func swimmingCurve(value float32) float32 {
	return -65*value + value*value
}

func lerp(delta, start, end float32) float32 {
	return start + delta*(end-start)
}

func lerpAngle(delta, start, end float32) float32 {
	return start + delta*wrapRadians(end-start)
}

// Named wrap_degrees in the Rust port but it wraps radians to [-pi, pi).
func wrapRadians(angle float32) float32 {
	value := mod32(angle, 2*pi)
	if value >= pi {
		value -= 2 * pi
	}
	if value < -pi {
		value += 2 * pi
	}
	return value
}
