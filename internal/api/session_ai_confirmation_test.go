package api

import (
	"strings"
	"testing"

	"github.com/ttyob/velin-web-ssh/internal/sessionbridge"
)

func TestAgyTerminalConfirmation(t *testing.T) {
	const choices = "\n> Yes, allow tool call\n  No, deny tool call\n  ↑/↓ Navigate · enter Confirm"
	for _, heading := range []string{
		"Run this command?", "Allow calling this tool?", "Allow access to this URL?",
		"Do you want to proceed?", "Do you trust the contents of this project?",
	} {
		t.Run(heading, func(t *testing.T) {
			if got := detectTerminalConfirmation("agy", heading+choices); got == nil || got.Kind != "terminal_confirmation" {
				t.Fatalf("confirmation missing: %+v", got)
			}
		})
	}
	for _, screen := range []string{
		"I need permission to run a command. Working...",
		"Run this command?\nYes, allow tool call\nNo, deny tool call",
		"Example: Run this command?" + choices,
		"Model options\n> Yes, allow tool call\n  No, deny tool call\nenter Confirm",
		"Run this command?\nYes, allow tool call\nenter Confirm",
	} {
		if got := detectTerminalConfirmation("agy", screen); got != nil {
			t.Fatalf("non-confirmation matched: %q", screen)
		}
	}
	if detectTerminalConfirmation("unknown", "Run this command?"+choices) != nil {
		t.Fatal("heuristic applied to an unsupported CLI")
	}
}

func TestCodexAndClaudeTerminalConfirmations(t *testing.T) {
	for _, test := range []struct{ cli, screen string }{
		{"codex", "Would you like to run the following command?\n$ pwd\n› 1. Yes, proceed (y)\n  2. Yes, and don't ask again (p)\n  3. No, and tell Codex what to do differently (esc)\nPress enter to confirm or esc to cancel"},
		{"codex", "Would you like to make the following edits?\n› 1. Yes, proceed (y)\n  2. No, and tell Codex what to do differently\nPress enter to confirm"},
		{"claude", "Do you want to proceed?\n❯ 1. Yes\n  2. Yes, and don't ask again\n  3. No\nEsc to cancel"},
		{"claude", "Do you trust the files in this folder?\n❯ 1. Yes, I trust this folder\n  2. No, exit\nEnter to confirm"},
		{"claude", "Quick safety check: Is this a project you created or one you trust? (Like your own code, a well-known open source\nproject, or work from your team).\n❯ No, exit\n  Yes, I trust this folder and its repository\nEnter to confirm · Esc to cancel"},
		{"codex", "Would you like to run the following\ncommand?\n› 1. Yes, proceed\n  2. No, and tell Codex what to do differently\nPress enter to confirm"},
	} {
		if detectTerminalConfirmation(test.cli, test.screen) == nil {
			t.Fatalf("confirmation not recognized: %s %s", test.cli, test.screen)
		}
	}
}

func TestAgyTrustPromptReplayAndClearedViewport(t *testing.T) {
	// The actual agy workspace trust screen includes the terminal setup sequence
	// and uses the alternate screen. Cleared prompts must not survive in history.
	raw := "\x1b[?1049h\x1b[H\x1b[2JAccessing workspace:\r\n/project\r\nDo you trust the contents of this project?\r\nAntigravity CLI requires permission to read, edit, and execute files here.\r\n> Yes, I trust this folder\r\n  No, exit\r\n↑/↓ Navigate · enter Confirm"
	screen := sessionbridge.RenderText([]byte(raw), 120, 30, 30)
	if detectTerminalConfirmation("agy", screen) == nil {
		t.Fatalf("real trust screen not recognized: %s", screen)
	}
	raw += "\x1b[H\x1b[2JAntigravity CLI\r\n> Ready for input"
	screen = sessionbridge.RenderText([]byte(raw), 120, 30, 30)
	if detectTerminalConfirmation("agy", screen) != nil || strings.Contains(screen, "trust this folder") {
		t.Fatalf("old prompt survived clear: %s", screen)
	}
}
