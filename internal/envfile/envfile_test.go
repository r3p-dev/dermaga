package envfile

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

type testCase struct {
	Name    string      `json:"name"`
	Input   string      `json:"input"`
	Entries []Entry     `json:"entries"`
	Skipped []LineIssue `json:"skipped"`
	Invalid []LineIssue `json:"invalid"`
}

func TestParse_SharedCases(t *testing.T) {
	data, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []testCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("cases.json is empty")
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			got := Parse(tc.Input)
			if !reflect.DeepEqual(got.Entries, tc.Entries) {
				t.Fatalf("entries = %+v, want %+v", got.Entries, tc.Entries)
			}
			if !reflect.DeepEqual(got.Skipped, tc.Skipped) {
				t.Fatalf("skipped = %+v, want %+v", got.Skipped, tc.Skipped)
			}
			if !reflect.DeepEqual(got.Invalid, tc.Invalid) {
				t.Fatalf("invalid = %+v, want %+v", got.Invalid, tc.Invalid)
			}
		})
	}
}

func TestParse_NeverLeaksSecretInReasons(t *testing.T) {
	const (
		wholeLineSecret = "sk_live_WHOLE_LINE_SECRET_111"
		keySecret       = "sk_live_KEY_SECRET_222"
		unclosedSecret  = "sk_live_UNCLOSED_SECRET_333"
	)
	input := strings.Join([]string{
		wholeLineSecret,
		keySecret + "-bad=val",
		`TOKEN="` + unclosedSecret,
	}, "\n")

	res := Parse(input)
	if len(res.Invalid) != 3 {
		t.Fatalf("expected 3 invalid lines, got %+v", res.Invalid)
	}
	raw, _ := json.Marshal(res.Invalid)
	for _, secret := range []string{wholeLineSecret, keySecret, unclosedSecret} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("invalid reasons leaked secret %q: %s", secret, string(raw))
		}
	}
}
