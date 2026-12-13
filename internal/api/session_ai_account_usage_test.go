package api

import (
	"strings"
	"testing"
)

func TestParseAgyAccountUsage(t *testing.T) {
	raw := `{
		"status":"SUCCESS",
		"command":{"name":"usage","data":{
			"description":"Within each group models share a weekly and five-hour limit.",
			"groups":[
				{"name":"Gemini Models","description":"Gemini family","buckets":[
					{"id":"gemini-weekly","name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":0,"reset_time":"2026-12-13T13:58:47Z"},
					{"id":"gemini-5h","name":"Five Hour Limit Remaining","window":"5h","remaining_fraction":1,"disabled":true}
				]},
				{"name":"Claude and GPT models","buckets":[
					{"id":"3p-weekly","name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":0.9950420260429382,"reset_time":"2026-12-13T15:33:13Z"},
					{"id":"3p-5h","name":"Five Hour Limit Remaining","window":"5h","remaining_fraction":2}
				]}
			]
		}}
	}`
	usage, err := parseAgyAccountUsage([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if len(usage.Groups) != 2 || len(usage.Groups[0].Buckets) != 2 {
		t.Fatalf("unexpected usage: %+v", usage)
	}
	if usage.Groups[0].Buckets[0].RemainingFraction != 0 || !usage.Groups[0].Buckets[1].Disabled {
		t.Fatalf("unexpected gemini buckets: %+v", usage.Groups[0].Buckets)
	}
	if usage.Groups[1].Buckets[1].RemainingFraction != 1 {
		t.Fatalf("remaining fraction was not clamped: %+v", usage.Groups[1].Buckets[1])
	}
	if usage.FetchedAt.IsZero() || usage.Description == "" {
		t.Fatalf("metadata missing: %+v", usage)
	}
}

func TestParseAgyAccountUsageRejectsIncompleteOutput(t *testing.T) {
	for name, raw := range map[string]string{
		"malformed":    `{`,
		"failed":       `{"status":"ERROR"}`,
		"no command":   `{"status":"SUCCESS"}`,
		"empty groups": `{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[]}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseAgyAccountUsage([]byte(raw)); err == nil {
				t.Fatal("expected parse error")
			}
		})
	}
}

func TestAgyAccountUsageErrorTextIsSafe(t *testing.T) {
	_, err := parseAgyAccountUsage([]byte(`{"status":"ERROR","secret":"must-not-leak"}`))
	if err == nil || strings.Contains(err.Error(), "must-not-leak") {
		t.Fatalf("unexpected error: %v", err)
	}
}
