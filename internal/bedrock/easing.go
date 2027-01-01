package bedrock

import (
	"math"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// The easing curves that the camera, MoLang and attribute layers share, as
// easings.net defines them. Each maps the time from 0 to 1 to a progress.
var easeIn = map[string]func(float64) float64{
	"quad":  func(t float64) float64 { return t * t },
	"cubic": func(t float64) float64 { return t * t * t },
	"quart": func(t float64) float64 { return t * t * t * t },
	"quint": func(t float64) float64 { return t * t * t * t * t },
	"sine":  func(t float64) float64 { return 1 - math.Cos(t*math.Pi/2) },
	"expo": func(t float64) float64 {
		if t <= 0 {
			return 0
		}
		return math.Pow(2, 10*t-10)
	},
	"circ": func(t float64) float64 { return 1 - math.Sqrt(max(0, 1-t*t)) },
	"bounce": func(t float64) float64 {
		return 1 - bounceOut(1-t)
	},
	"back": func(t float64) float64 { return 2.70158*t*t*t - 1.70158*t*t },
	"elastic": func(t float64) float64 {
		if t <= 0 || t >= 1 {
			return max(0, min(1, t))
		}
		return -math.Pow(2, 10*t-10) * math.Sin((t*10-10.75)*2*math.Pi/3)
	},
}

func bounceOut(t float64) float64 {
	const n, d = 7.5625, 2.75
	switch {
	case t < 1/d:
		return n * t * t
	case t < 2/d:
		t -= 1.5 / d
		return n*t*t + .75
	case t < 2.5/d:
		t -= 2.25 / d
		return n*t*t + .9375
	}
	t -= 2.625 / d
	return n*t*t + .984375
}

var easeNames = []string{"quad", "cubic", "quart", "quint", "sine", "expo", "circ", "bounce", "back", "elastic"}

func easeOutOf(f func(float64) float64) func(float64) float64 {
	return func(t float64) float64 { return 1 - f(1-t) }
}

// Two of the curves have a wider swing when they ease at both ends.
func easeBoth(name string) func(float64) float64 {
	switch name {
	case "back":
		const c = 1.70158 * 1.525
		return func(t float64) float64 {
			if t < .5 {
				return 4 * t * t * ((c+1)*2*t - c) / 2
			}
			return ((2*t-2)*(2*t-2)*((c+1)*(2*t-2)+c) + 2) / 2
		}
	case "elastic":
		return func(t float64) float64 {
			if t <= 0 || t >= 1 {
				return max(0, min(1, t))
			}
			wave := math.Sin((20*t - 11.125) * 2 * math.Pi / 4.5)
			if t < .5 {
				return -math.Pow(2, 20*t-10) * wave / 2
			}
			return math.Pow(2, -20*t+10)*wave/2 + 1
		}
	}
	f := easeIn[name]
	return func(t float64) float64 {
		if t < .5 {
			return f(2*t) / 2
		}
		return 1 - f(2-2*t)/2
	}
}

// Names as the camera's packets and commands write them, and by number.
var easingByName = func() map[string]func(float64) float64 {
	out := map[string]func(float64) float64{"linear": func(t float64) float64 { return t }, "spring": spring}
	for _, name := range easeNames {
		out["in_"+name], out["out_"+name], out["in_out_"+name] = easeIn[name], easeOutOf(easeIn[name]), easeBoth(name)
	}
	return out
}()

// spring overshoots and settles. No documentation gives the game's formula.
func spring(t float64) float64 {
	t = max(0, min(1, t))
	return (math.Sin(t*math.Pi*(.2+2.5*t*t*t))*math.Pow(1-t, 2.2) + t) * (1 + 1.2*(1-t))
}

var easingByNumber = [...]string{protocol.EasingTypeLinear: "linear", protocol.EasingTypeSpring: "spring",
	protocol.EasingTypeInQuad: "in_quad", protocol.EasingTypeOutQuad: "out_quad", protocol.EasingTypeInOutQuad: "in_out_quad",
	protocol.EasingTypeInCubic: "in_cubic", protocol.EasingTypeOutCubic: "out_cubic", protocol.EasingTypeInOutCubic: "in_out_cubic",
	protocol.EasingTypeInQuart: "in_quart", protocol.EasingTypeOutQuart: "out_quart", protocol.EasingTypeInOutQuart: "in_out_quart",
	protocol.EasingTypeInQuint: "in_quint", protocol.EasingTypeOutQuint: "out_quint", protocol.EasingTypeInOutQuint: "in_out_quint",
	protocol.EasingTypeInSine: "in_sine", protocol.EasingTypeOutSine: "out_sine", protocol.EasingTypeInOutSine: "in_out_sine",
	protocol.EasingTypeInExpo: "in_expo", protocol.EasingTypeOutExpo: "out_expo", protocol.EasingTypeInOutExpo: "in_out_expo",
	protocol.EasingTypeInCirc: "in_circ", protocol.EasingTypeOutCirc: "out_circ", protocol.EasingTypeInOutCirc: "in_out_circ",
	protocol.EasingTypeInBounce: "in_bounce", protocol.EasingTypeOutBounce: "out_bounce", protocol.EasingTypeInOutBounce: "in_out_bounce",
	protocol.EasingTypeInBack: "in_back", protocol.EasingTypeOutBack: "out_back", protocol.EasingTypeInOutBack: "in_out_back",
	protocol.EasingTypeInElastic: "in_elastic", protocol.EasingTypeOutElastic: "out_elastic", protocol.EasingTypeInOutElastic: "in_out_elastic"}

func easingName(kind int32) string {
	if kind >= 0 && int(kind) < len(easingByNumber) {
		return easingByNumber[kind]
	}
	return "linear"
}

func easing(kind int32, t float64) float64 {
	return finite(easingByName[easingName(kind)](max(0, min(1, t))))
}
