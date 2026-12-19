package common

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
)

type ClientInformation struct {
	Language             string
	ViewDistance         uint8
	ChatVisibility       ChatVisibility
	ChatColors           bool
	ModelCustomization   ModelCustomization
	MainHand             entity.HumanoidArm
	TextFilteringEnabled bool
	AllowsListing        bool
	ParticleStatus       ParticleStatus
}

func ReadClientInformation(r *buf.Reader) ClientInformation {
	return ClientInformation{
		Language:             r.Text(),
		ViewDistance:         r.U8(),
		ChatVisibility:       ReadEnum[ChatVisibility](r, 3),
		ChatColors:           r.Bool(),
		ModelCustomization:   ReadModelCustomization(r),
		MainHand:             entity.ReadHumanoidArm(r),
		TextFilteringEnabled: r.Bool(),
		AllowsListing:        r.Bool(),
		ParticleStatus:       ReadEnum[ParticleStatus](r, 3),
	}
}

func WriteClientInformation(w *buf.Writer, v ClientInformation) {
	w.Text(v.Language)
	w.U8(v.ViewDistance)
	w.VarU32(uint32(v.ChatVisibility))
	w.Bool(v.ChatColors)
	WriteModelCustomization(w, v.ModelCustomization)
	entity.WriteHumanoidArm(w, v.MainHand)
	w.Bool(v.TextFilteringEnabled)
	w.Bool(v.AllowsListing)
	w.VarU32(uint32(v.ParticleStatus))
}

type ChatVisibility int32

const (
	ChatVisibilityFull ChatVisibility = iota
	ChatVisibilitySystem
	ChatVisibilityHidden
)

type ModelCustomization struct {
	Cape        bool
	Jacket      bool
	LeftSleeve  bool
	RightSleeve bool
	LeftPants   bool
	RightPants  bool
	Hat         bool
}

type ParticleStatus int32

const (
	ParticleStatusAll ParticleStatus = iota
	ParticleStatusDecreased
	ParticleStatusMinimal
)

// DefaultModelCustomization shows every skin layer, as azalea's default.
func DefaultModelCustomization() ModelCustomization {
	return ModelCustomization{true, true, true, true, true, true, true}
}

func ReadModelCustomization(r *buf.Reader) ModelCustomization {
	set := core.ReadFixedBitSet(r, 7)
	return ModelCustomization{
		Cape:        set.Index(0),
		Jacket:      set.Index(1),
		LeftSleeve:  set.Index(2),
		RightSleeve: set.Index(3),
		LeftPants:   set.Index(4),
		RightPants:  set.Index(5),
		Hat:         set.Index(6),
	}
}

func WriteModelCustomization(w *buf.Writer, v ModelCustomization) {
	WriteFlags(w, v.Cape, v.Jacket, v.LeftSleeve, v.RightSleeve, v.LeftPants, v.RightPants, v.Hat)
}

// DefaultClientInformation is what azalea sends unless told otherwise.
func DefaultClientInformation() ClientInformation {
	return ClientInformation{
		Language:           "en_us",
		ViewDistance:       8,
		ChatColors:         true,
		ModelCustomization: DefaultModelCustomization(),
		MainHand:           entity.ArmRight,
	}
}
