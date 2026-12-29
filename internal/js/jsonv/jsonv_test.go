package jsonv

import (
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
)

// Floats as serde_json writes them (ryu): a fraction always, exponents past 16 digits and below 1e-5.
func TestFloatsAsSerdeWritesThem(t *testing.T) {
	for value, want := range map[float64]string{
		0: "0.0", 1: "1.0", -2.5: "-2.5", 0.1: "0.1", 12.5: "12.5", 1e15: "1000000000000000.0", 1e16: "1e16",
		1.25e17: "1.25e17", 123456789012345680000: "1.2345678901234568e20", 0.0001: "0.0001", 1e-5: "0.00001",
		1e-6: "1e-6", 1.5e-7: "1.5e-7", 9007199254740993: "9007199254740992.0", 0.30000000000000004: "0.30000000000000004",
		math.MaxFloat64: "1.7976931348623157e308", 5e-324: "5e-324", math.NaN(): "null", math.Inf(1): "null",
	} {
		if got := FormatFloat(value); got != want {
			t.Errorf("%v: got %s, want %s", value, got, want)
		}
	}
	if got := FormatFloat(math.Copysign(0, -1)); got != "-0.0" {
		t.Error(got)
	}
}

func TestNumbersKeepTheirKind(t *testing.T) {
	value, err := Parse(`[1, -2, 3.0, 1e2, 18446744073709551615, -0, 0.5]`)
	if err != nil {
		t.Fatal(err)
	}
	if got := Marshal(value); got != `[1,-2,3.0,100.0,18446744073709551615,-0.0,0.5]` {
		t.Error(got)
	}
	if got := Marshal([]Value{JSNumber(3), JSNumber(3.5), JSNumber(-1), JSNumber(1e300)}); got != `[3,3.5,-1,1e300]` {
		t.Error(got)
	}
}

func TestStringsAreEscapedAsSerdeDoes(t *testing.T) {
	text := "q\" b\\ n\n r\r t\t \b \f \x01 \x1f \x7f </script> é 😀"
	want := `"q\" b\\ n\n r\r t\t \b \f \u0001 \u001f ` + "\x7f </script> é 😀\""
	if got := Marshal(text); got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
	back, err := Parse(want)
	if err != nil || back != text {
		t.Error(back, err)
	}
}

func TestObjectsKeepTheirOrder(t *testing.T) {
	object := Obj("b", Int(1), "a", Int(2))
	object.Set("c", Int(3))
	object.Set("b", Int(4))
	object.Delete("a")
	if got := Marshal(object); got != `{"b":4,"c":3}` {
		t.Error(got)
	}
	parsed, err := Parse(`{"z":1,"y":{"x":[true,null,"s"]},"z":2}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := Marshal(parsed); got != `{"z":2,"y":{"x":[true,null,"s"]}}` {
		t.Error(got)
	}
	if got := MarshalPretty(parsed); got != "{\n  \"z\": 2,\n  \"y\": {\n    \"x\": [\n      true,\n      null,\n      \"s\"\n    ]\n  }\n}" {
		t.Error(got)
	}
	if got := Marshal(Path(parsed, "y", "x")); got != `[true,null,"s"]` {
		t.Error(got)
	}
	if Path(parsed, "nope", "x") != nil {
		t.Error("a missing key is null")
	}
}

func formatFloatByStrings(value float64) string {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return "null"
	}
	if value == 0 {
		if math.Signbit(value) {
			return "-0.0"
		}
		return "0.0"
	}
	sign := ""
	if value < 0 {
		sign = "-"
		value = -value
	}
	mantissa, exponentText, _ := strings.Cut(strconv.FormatFloat(value, 'e', -1, 64), "e")
	digits := strings.Replace(mantissa, ".", "", 1)
	exponent, _ := strconv.Atoi(exponentText)
	length := len(digits)
	k := exponent - (length - 1)
	kk := length + k
	var out string
	switch {
	case k >= 0 && kk <= 16:
		out = digits + strings.Repeat("0", k) + ".0"
	case kk > 0 && kk <= 16:
		out = digits[:kk] + "." + digits[kk:]
	case kk > -5 && kk <= 0:
		out = "0." + strings.Repeat("0", -kk) + digits
	case length == 1:
		out = digits + "e" + strconv.Itoa(kk-1)
	default:
		out = digits[:1] + "." + digits[1:] + "e" + strconv.Itoa(kk-1)
	}
	return sign + out
}

func TestFormatFloatMatchesTheStringForm(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	values := []float64{math.SmallestNonzeroFloat64, math.MaxFloat64, -math.MaxFloat64, 1e16, 1e17, 9.999999999999998e15,
		1e-5, 9.99999e-6, 1e-4, 0.5, -0.5, 123.456, float64(float32(0.1)), 1e21, 1e100, 1e-100, -1e-300}
	for range 200_000 {
		values = append(values, math.Float64frombits(random.Uint64()), random.NormFloat64()*1000,
			float64(float32(random.NormFloat64()*100)), float64(random.IntN(1_000_000))/8)
	}
	for _, value := range values {
		if got, want := FormatFloat(value), formatFloatByStrings(value); got != want {
			t.Fatalf("FormatFloat(%v) = %q, want %q", value, got, want)
		}
	}
}

func TestObjectsSetGetDeleteAcrossTheIndex(t *testing.T) {
	object := NewObject()
	for index := range 40 {
		object.Set("k"+strconv.Itoa(index), Int(int64(index)))
	}
	object.Set("k3", "three")
	for index := 0; index < 40; index += 3 {
		object.Delete("k" + strconv.Itoa(index))
	}
	object.Set("k0", true)
	want := []string{}
	for index := range 40 {
		if index%3 != 0 {
			want = append(want, "k"+strconv.Itoa(index))
		}
	}
	want = append(want, "k0")
	if got := strings.Join(object.Keys(), ","); got != strings.Join(want, ",") {
		t.Fatalf("keys %s, want %s", got, strings.Join(want, ","))
	}
	for index := range 40 {
		value, ok := object.Get("k" + strconv.Itoa(index))
		switch {
		case index == 0:
			if value != true {
				t.Fatalf("k0 = %v", value)
			}
		case index%3 == 0:
			if ok {
				t.Fatalf("k%d still there", index)
			}
		case !ok || Marshal(value) != strconv.Itoa(index):
			t.Fatalf("k%d = %v", index, value)
		}
	}
	for object.Len() > 2 {
		object.Delete(object.Keys()[0])
	}
	if got := Marshal(object.Clone()); got != `{"k38":38,"k0":true}` {
		t.Fatalf("clone %s", got)
	}
}

func TestRawIsWrittenAsItIs(t *testing.T) {
	value := Obj("a", Raw(`[{"x":1.0,"y":"z"}]`), "b", Int(2))
	if got := Marshal(value); got != `{"a":[{"x":1.0,"y":"z"}],"b":2}` {
		t.Fatalf("compact %s", got)
	}
	if got, want := MarshalPretty(value), MarshalPretty(Obj("a", []Value{Obj("x", Float(1), "y", "z")}, "b", Int(2))); got != want {
		t.Fatalf("pretty\n%s\nwant\n%s", got, want)
	}
}

// The plain decimals AppendFloat writes directly are the text their digits give.
func TestPlainFloatsMatchTheirDigits(t *testing.T) {
	check := func(value float64) {
		t.Helper()
		if got, want := string(AppendFloat(nil, value)), string(appendDigits(nil, value)); got != want {
			t.Fatalf("%b: %s, want %s", value, got, want)
		}
	}
	for _, edge := range []float64{1e-5, 1e-4, 0.1, 1, 10, 1e14, 1e15, 1e16} {
		for _, value := range []float64{edge, math.Nextafter(edge, 0), math.Nextafter(edge, math.Inf(1))} {
			check(value)
		}
	}
	rng := rand.New(rand.NewPCG(1, 2))
	for range 200000 {
		value := math.Pow(10, rng.Float64()*24-7)
		check(value)
		check(float64(float32(value)))
		check(math.Trunc(value) + 1)
	}
}
