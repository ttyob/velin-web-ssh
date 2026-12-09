package api

import "testing"

func TestAITerminalTurnError(t *testing.T) {
	const quota = "⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 105h34m12s."
	for _, test := range []struct {
		name, cli, text string
		want            bool
	}{
		{"quota after tool output", "agy", "> fix bug\nRan 3 commands\n" + quota + "\nError ID: example-2096\n>\nauto · Gemini 4 Neon · medium", true},
		{"wrapped quota", "agy", "⚠ Individual quota reached. Please upgrade your subscription to increase your limits. Resets in\n105h34m12s.\nError ID: example", true},
		{"new prompt after old error", "agy", quota + "\nError ID: example\n> try again\n", false},
		{"new prompt with alternate marker", "agy", quota + "\n› try again\n", false},
		{"active turn after old error", "agy", quota + "\nThinking (esc to interrupt)", false},
		{"retry then failure again", "agy", quota + "\n> try again\n" + quota, true},
		{"tool failure is not terminal", "agy", "> fix bug\nRan command failed\nEncountered error in step execution: target content not found", false},
		{"quoted error is not terminal", "agy", "> explain this error\nThe message says Individual quota reached.", false},
		{"interrupted turn", "agy", "> fix bug\nRan 1 command\nInterrupted\n>\n", true},
		{"cancelled request", "agy", "> fix bug\nRequest cancelled\n>\n", true},
		{"other CLI", "codex", quota, false},
		{"empty viewport", "agy", "", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := aiTerminalTurnError(test.cli, test.text); (got != "") != test.want {
				t.Fatalf("aiTerminalTurnError()=%q, want failure=%v", got, test.want)
			}
		})
	}
}
