package core

import "math"

// PortableCos and PortableAtan2 are the standard library's math.Cos and
// math.Atan2 with every product rounded on its own. The standard library's
// polynomials fuse into multiply-adds on arm64, ppc64le, s390x, riscv64 and
// loong64, which changes their last place there; these give amd64's results
// on every architecture.

var (
	portableSinCoefficients = [...]float64{
		1.58962301576546568060e-10,
		-2.50507477628578072866e-8,
		2.75573136213857245213e-6,
		-1.98412698295895385996e-4,
		8.33333333332211858878e-3,
		-1.66666666666666307295e-1,
	}
	portableCosCoefficients = [...]float64{
		-1.13585365213876817300e-11,
		2.08757008419747316778e-9,
		-2.75573141792967388112e-7,
		2.48015872888517045348e-5,
		-1.38888888888730564116e-3,
		4.16666666666665929218e-2,
	}
)

func portableHorner(coefficients *[6]float64, x float64) float64 {
	sum := coefficients[0]
	for _, c := range coefficients[1:] {
		sum = float64(sum*x) + c
	}
	return sum
}

func PortableCos(x float64) float64 {
	const (
		pi4A = 7.85398125648498535156e-1
		pi4B = 3.77489470793079817668e-8
		pi4C = 2.69515142907905952645e-15
		// Past this the standard library reduces the argument with
		// Payne-Hanek, which has no products to fuse.
		reduceThreshold = 1 << 29
	)
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return math.NaN()
	}
	x = math.Abs(x)
	if x >= reduceThreshold {
		return math.Cos(x)
	}
	j := uint64(float64(x * (4 / math.Pi)))
	y := float64(j)
	if j&1 == 1 {
		j++
		y++
	}
	j &= 7
	z := ((x - float64(y*pi4A)) - float64(y*pi4B)) - float64(y*pi4C)
	negative := false
	if j > 3 {
		j -= 4
		negative = !negative
	}
	if j > 1 {
		negative = !negative
	}
	zz := float64(z * z)
	if j == 1 || j == 2 {
		y = z + float64(float64(z*zz)*portableHorner(&portableSinCoefficients, zz))
	} else {
		y = 1.0 - float64(0.5*zz) + float64(float64(zz*zz)*portableHorner(&portableCosCoefficients, zz))
	}
	if negative {
		return -y
	}
	return y
}

func PortableAtan2(y, x float64) float64 {
	if math.IsNaN(y) || math.IsNaN(x) || y == 0 || x == 0 || math.IsInf(x, 0) || math.IsInf(y, 0) {
		return math.Atan2(y, x)
	}
	q := portableAtan(y / x)
	if x < 0 {
		if q <= 0 {
			return q + math.Pi
		}
		return q - math.Pi
	}
	return q
}

func portableAtan(x float64) float64 {
	if x == 0 {
		return x
	}
	if x > 0 {
		return portableReducedAtan(x)
	}
	return -portableReducedAtan(-x)
}

func portableReducedAtan(x float64) float64 {
	const (
		morebits = 6.123233995736765886130e-17
		tan3pio8 = 2.41421356237309504880
	)
	if x <= 0.66 {
		return portableAtanKernel(x)
	}
	if x > tan3pio8 {
		return math.Pi/2 - portableAtanKernel(1/x) + morebits
	}
	return math.Pi/4 + portableAtanKernel((x-1)/(x+1)) + 0.5*morebits
}

func portableAtanKernel(x float64) float64 {
	const (
		p0 = -8.750608600031904122785e-01
		p1 = -1.615753718733365076637e+01
		p2 = -7.500855792314704667340e+01
		p3 = -1.228866684490136173410e+02
		p4 = -6.485021904942025371773e+01
		q0 = +2.485846490142306297962e+01
		q1 = +1.650270098316988542046e+02
		q2 = +4.328810604912902668951e+02
		q3 = +4.853903996359136964868e+02
		q4 = +1.945506571482613964425e+02
	)
	z := float64(x * x)
	numerator := float64(p0*z) + p1
	numerator = float64(numerator*z) + p2
	numerator = float64(numerator*z) + p3
	numerator = float64(numerator*z) + p4
	denominator := z + q0
	denominator = float64(denominator*z) + q1
	denominator = float64(denominator*z) + q2
	denominator = float64(denominator*z) + q3
	denominator = float64(denominator*z) + q4
	z = float64(z*numerator) / denominator
	return float64(x*z) + x
}
