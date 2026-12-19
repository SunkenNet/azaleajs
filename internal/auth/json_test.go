package auth

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMarshalPrettyMatchesSerde(t *testing.T) {
	value := map[string]any{
		"a": []any{},
		"b": map[string]any{},
		"c": "<&>\u2028\u2029 \"\\\b\f\n\r\t\x01\x7f é",
		"d": []any{1, true, nil},
	}
	got, err := marshalPretty(value)
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n" +
		"  \"a\": [],\n" +
		"  \"b\": {},\n" +
		"  \"c\": \"<&>\u2028\u2029 \\\"\\\\\\b\\f\\n\\r\\t\\u0001\x7f é\",\n" +
		"  \"d\": [\n" +
		"    1,\n" +
		"    true,\n" +
		"    null\n" +
		"  ]\n" +
		"}"
	if string(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestSerdeNumbers(t *testing.T) {
	cases := map[string]string{
		"0":                    "0",
		"-12":                  "-12",
		"18446744073709551615": "18446744073709551615",
		"18446744073709551616": "1.8446744073709552e19",
		"1.5":                  "1.5",
		"1.50":                 "1.5",
		"2.0":                  "2.0",
		"1e2":                  "100.0",
		"1e16":                 "1e16",
		"1.5e16":               "1.5e16",
		"123456789012345.6":    "123456789012345.6",
		"0.001":                "0.001",
		"0.0001":               "0.0001",
		"0.00001":              "0.00001",
		"0.000001":             "1e-6",
		"1.25e-7":              "1.25e-7",
		"-0.5":                 "-0.5",
		"0.0":                  "0.0",
		"-0.0":                 "-0.0",
	}
	for input, want := range cases {
		if got := serdeNumber(json.Number(input)); got != want {
			t.Errorf("%s: got %s, want %s", input, got, want)
		}
	}
}

func TestDecodeStrictRequiresFields(t *testing.T) {
	var token AccessTokenResponse
	err := decodeStrict([]byte(`{"error":"authorization_pending"}`), &token)
	if err == nil || err.Error() != "missing field `token_type`" {
		t.Fatalf("got %v", err)
	}
	if err := decodeStrict([]byte(`{"token_type":"bearer","expires_in":1,"scope":"s","access_token":"a","refresh_token":"r","user_id":"u","extra":1}`), &token); err != nil {
		t.Fatalf("unknown fields are ignored: %v", err)
	}
	if err := decodeStrict([]byte(`{"token_type":null,"expires_in":1,"scope":"s","access_token":"a","refresh_token":"r","user_id":"u"}`), &token); err == nil {
		t.Fatal("null for a string must fail")
	}
	if err := decodeStrict([]byte(`{"token_type":"bearer","expires_in":-1,"scope":"s","access_token":"a","refresh_token":"r","user_id":"u"}`), &token); err == nil {
		t.Fatal("a negative u64 must fail")
	}

	var ownership GameOwnershipResponse
	err = decodeStrict([]byte(`{"items":[{"name":"x"}],"signature":"s","keyId":"k"}`), &ownership)
	if err == nil || !strings.Contains(err.Error(), "missing field `signature`") {
		t.Fatalf("nested missing field: %v", err)
	}
	var xbox XboxLiveAuthResponse
	err = decodeStrict([]byte(`{"IssueInstant":"i","NotAfter":"n","Token":"t","DisplayClaims":{"xui":[{"uhs":null}]}}`), &xbox)
	if err == nil {
		t.Fatal("null inside a map of strings must fail")
	}
}

func TestMarshalCompactKeepsHTML(t *testing.T) {
	got, err := marshalCompact(struct {
		Token string `json:"token"`
	}{"a<b>&c"})
	if err != nil || string(got) != `{"token":"a<b>&c"}` {
		t.Fatalf("got %s, %v", got, err)
	}
}
