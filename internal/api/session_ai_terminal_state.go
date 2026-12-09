package api

import (
	"context"
	"strings"

	"github.com/ttyob/velin-web-ssh/internal/sessionbridge"
	"github.com/ttyob/velin-web-ssh/internal/terminal"
)

// Antigravity does not append quota failures to its resume transcript.
// Only consider output after the latest submitted prompt in the visible screen.
func aiTerminalTurnError(cli, text string) string {
	if cli != "agy" {
		return ""
	}
	failure := ""
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, ">") || strings.HasPrefix(line, "›") {
			if strings.TrimSpace(strings.TrimLeft(line, ">›")) != "" {
				failure = ""
			}
			continue
		}
		lower := strings.ToLower(line)
		if strings.Contains(lower, "esc to interrupt") || strings.Contains(lower, "esc to cancel") {
			failure = ""
		}
		trimmedNotice := strings.TrimLeft(lower, "⚠!•·- ")
		if strings.HasPrefix(trimmedNotice, "individual quota reached.") ||
			trimmedNotice == "interrupted" ||
			trimmedNotice == "cancelled" ||
			trimmedNotice == "canceled" ||
			trimmedNotice == "aborted" ||
			strings.HasPrefix(trimmedNotice, "interrupted by user") ||
			strings.HasPrefix(trimmedNotice, "request cancelled") ||
			strings.HasPrefix(trimmedNotice, "request canceled") ||
			strings.HasPrefix(trimmedNotice, "generation cancelled") ||
			strings.HasPrefix(trimmedNotice, "turn cancelled") {
			failure = line
		}
	}
	return failure
}

func aiLiveTurnState(ctx context.Context, live *terminal.Session, cli string, state aiTurnState) aiTurnState {
	if cli != "agy" || state != aiTurnRunning {
		return state
	}
	screen, err := live.BridgeScreenSnapshot(ctx)
	if err != nil {
		return state
	}
	text := ""
	if screen.Capture != nil {
		text = terminalPlainText(*screen.Capture)
	} else {
		text = terminalPlainText(sessionbridge.RenderText(screen.Raw, screen.Cols, screen.Rows, max(2, screen.Rows)))
	}
	if aiTerminalTurnError(cli, text) != "" {
		return aiTurnIdle
	}
	return state
}
