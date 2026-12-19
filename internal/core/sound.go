package core

import "azaleajs/internal/buf"

// CustomSound is a sound event given inline rather than by registry id.
type CustomSound struct {
	SoundID Identifier
	Range   *float32
}

func ReadCustomSound(r *buf.Reader) CustomSound {
	return CustomSound{SoundID: ReadIdentifier(r), Range: buf.Option(r, (*buf.Reader).F32)}
}

func WriteCustomSound(w *buf.Writer, s CustomSound) {
	WriteIdentifier(w, s.SoundID)
	buf.WriteOption(w, s.Range, (*buf.Writer).F32)
}

// SoundSource is the volume slider a sound plays under.
type SoundSource int32

const (
	SoundMaster SoundSource = iota
	SoundMusic
	SoundRecords
	SoundWeather
	SoundBlocks
	SoundHostile
	SoundNeutral
	SoundPlayers
	SoundAmbient
	SoundVoice
	soundSourceCount
)

var soundSourceNames = [soundSourceCount]string{
	"master", "music", "record", "weather", "block", "hostile", "neutral", "player", "ambient", "voice",
}

// String is vanilla's SoundSource name, such as "block".
func (s SoundSource) String() string {
	return enumName(soundSourceNames[:], "SoundSource", s)
}

func ReadSoundSource(r *buf.Reader) SoundSource {
	return readEnum[SoundSource](r, int32(soundSourceCount))
}

func WriteSoundSource(w *buf.Writer, s SoundSource) { writeEnum(w, s) }
