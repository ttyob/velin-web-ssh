package api

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const aiLiveDraftMaxBytes = 16 << 10

// extractAILiveDraft extracts the in-progress assistant output for the active
// turn from a plain-text terminal snapshot. It strips TUI chrome (status bars,
// input boxes, spinners, confirmation dialogs) and anchors below the latest
// user prompt or already-persisted assistant message so historical turns are
// never echoed as a live draft.
func extractAILiveDraft(cli, screenText string, messages []aiTranscriptMessage) string {
	if cli != "codex" && cli != "claude" && cli != "agy" {
		return ""
	}
	screenText = strings.ReplaceAll(screenText, "\r\n", "\n")
	if strings.TrimSpace(screenText) == "" {
		return ""
	}
	// Never treat a permission / trust confirmation prompt as assistant prose.
	if detectTerminalConfirmation(cli, screenText) != nil {
		return ""
	}

	rawLines := strings.Split(screenText, "\n")
	lines := trimTrailingDraftChrome(rawLines)
	if len(lines) == 0 {
		return ""
	}

	// Identify anchors from the persisted JSONL transcript.
	lastUserIdx := -1
	for i := len(messages) - 1; i >= 0; i-- {
		if strings.EqualFold(messages[i].Role, "user") && strings.TrimSpace(messages[i].Content) != "" {
			lastUserIdx = i
			break
		}
	}
	var lastUserText, lastAssistantAfterUser, prevAssistant string
	if lastUserIdx >= 0 {
		lastUserText = messages[lastUserIdx].Content
		for i := len(messages) - 1; i > lastUserIdx; i-- {
			if strings.EqualFold(messages[i].Role, "assistant") && strings.TrimSpace(messages[i].Content) != "" {
				lastAssistantAfterUser = messages[i].Content
				break
			}
		}
		for i := lastUserIdx - 1; i >= 0; i-- {
			if strings.EqualFold(messages[i].Role, "assistant") && strings.TrimSpace(messages[i].Content) != "" {
				prevAssistant = messages[i].Content
				break
			}
		}
	} else {
		for i := len(messages) - 1; i >= 0; i-- {
			if strings.EqualFold(messages[i].Role, "assistant") && strings.TrimSpace(messages[i].Content) != "" {
				prevAssistant = messages[i].Content
				break
			}
		}
	}

	// Anchor below the newest already-persisted text so only newly streaming
	// content appears in the draft bubble.
	startIdx := -1
	if lastAssistantAfterUser != "" {
		if idx := findAnchorLineIndex(lines, lastAssistantAfterUser, true); idx >= 0 {
			startIdx = idx + 1
		}
	}
	if startIdx < 0 && lastUserText != "" {
		if idx := findAnchorLineIndex(lines, lastUserText, true); idx >= 0 {
			startIdx = idx + 1
		}
	}
	if startIdx < 0 && prevAssistant != "" {
		if idx := findAnchorLineIndex(lines, prevAssistant, true); idx >= 0 {
			// The previous assistant reply is still visible, yet the newest user
			// prompt isn't found below it — the CLI hasn't started rendering the
			// new reply yet.
			startIdx = idx + 1
		}
	}

	var body []string
	if startIdx >= 0 {
		if startIdx >= len(lines) {
			return ""
		}
		body = lines[startIdx:]
	} else {
		// Neither the last user prompt nor previous assistant reply is on
		// screen (long streaming output scrolled past them). Strip any top TUI
		// welcome banner before returning.
		body = trimLeadingDraftBanner(lines)
	}

	cleaned := cleanDraftBodyLines(body)
	if len(cleaned) == 0 {
		return ""
	}
	draft := strings.TrimSpace(strings.Join(cleaned, "\n"))
	if draft == "" {
		return ""
	}

	// Avoid echoing text that is already persisted as the newest assistant reply
	// or the user's own prompt.
	normDraft := normalizeDraftCompare(draft)
	if normDraft == "" {
		return ""
	}
	for _, existing := range []string{lastAssistantAfterUser, prevAssistant, lastUserText} {
		normExisting := normalizeDraftCompare(existing)
		if normExisting != "" && (normDraft == normExisting || strings.HasSuffix(normExisting, normDraft)) {
			return ""
		}
	}

	if len(draft) > aiLiveDraftMaxBytes {
		draft = trimUTF8Tail(draft, aiLiveDraftMaxBytes)
	}
	return draft
}

func trimTrailingDraftChrome(lines []string) []string {
	end := len(lines)
	for end > 0 {
		raw := strings.TrimRight(lines[end-1], " \t\r")
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || isDraftRuleLine(trimmed) || isDraftFooterOrInputLine(trimmed) || isDraftSpinnerLine(trimmed) {
			end--
			continue
		}
		break
	}
	// If we stripped a boxed composer (╰──╯ ... ╭──╮), also strip any leftover
	// box-top line immediately above.
	for end > 0 {
		trimmed := strings.TrimSpace(lines[end-1])
		if trimmed == "" || isDraftRuleLine(trimmed) || isDraftSpinnerLine(trimmed) {
			end--
			continue
		}
		break
	}
	return lines[:end]
}

func trimLeadingDraftBanner(lines []string) []string {
	start := 0
	for start < len(lines) {
		trimmed := strings.TrimSpace(lines[start])
		if trimmed == "" || isDraftRuleLine(trimmed) {
			start++
			continue
		}
		// Boxed startup banner (╭─ ... ─╮ ... ╰─ ... ─╯).
		if strings.HasPrefix(trimmed, "╭") || strings.HasPrefix(trimmed, "┌") {
			closeIdx := -1
			for i := start + 1; i < len(lines) && i <= start+14; i++ {
				t := strings.TrimSpace(lines[i])
				if strings.HasPrefix(t, "╰") || strings.HasPrefix(t, "└") {
					closeIdx = i
					break
				}
			}
			if closeIdx >= 0 {
				start = closeIdx + 1
				continue
			}
		}
		break
	}
	return lines[start:]
}

func isDraftRuleLine(trimmed string) bool {
	if trimmed == "" {
		return true
	}
	hasRule := false
	for _, r := range trimmed {
		switch r {
		case '─', '━', '═', '┄', '┈', '╭', '╮', '╰', '╯', '┌', '┐', '└', '┘', '├', '┤', '┬', '┴', '┼', '-', '_', '=':
			hasRule = true
		case ' ', '\t':
		default:
			return false
		}
	}
	return hasRule
}

func isDraftFooterOrInputLine(trimmed string) bool {
	// Box-framed input or status lines.
	if (strings.HasPrefix(trimmed, "│") || strings.HasPrefix(trimmed, "┃")) &&
		(strings.HasSuffix(trimmed, "│") || strings.HasSuffix(trimmed, "┃")) {
		inner := strings.TrimSpace(strings.Trim(trimmed, "│┃"))
		if inner == "" || isDraftFooterOrInputLine(inner) {
			return true
		}
	}

	// Empty or placeholder prompt lines.
	for _, prefix := range []string{"›", "❯", ">"} {
		if trimmed == prefix {
			return true
		}
		if strings.HasPrefix(trimmed, prefix+" ") {
			rest := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(trimmed, prefix)))
			if rest == "" ||
				strings.HasPrefix(rest, "ask ") ||
				strings.HasPrefix(rest, "try ") ||
				strings.HasPrefix(rest, "type ") ||
				strings.HasPrefix(rest, "send ") ||
				strings.HasPrefix(rest, "message ") ||
				strings.HasPrefix(rest, "describe ") ||
				strings.HasPrefix(rest, "implement ") ||
				strings.HasPrefix(rest, "explain ") ||
				strings.HasPrefix(rest, "find ") ||
				strings.HasPrefix(rest, "write ") ||
				strings.HasPrefix(rest, "enter ") ||
				strings.HasPrefix(rest, "press ") ||
				strings.Contains(rest, "tab to queue") {
				return true
			}
		}
	}

	lower := strings.ToLower(trimmed)
	footerMarkers := []string{
		"esc to interrupt",
		"esc to cancel",
		"? for shortcuts",
		"shift+tab",
		"ctrl+c to exit",
		"ctrl+c again",
		"ctrl+o to expand",
		"ctrl+r to",
		"context left",
		"% context",
		"bypass permissions",
		"auto-accept edits",
		"plan mode on",
		"tab to queue",
		"enter to send",
		"for help",
		"sandbox:",
		"approvals:",
		"reasoning:",
	}
	for _, marker := range footerMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	// Short model/directory status bar at the very bottom (e.g. "gpt-5.4 high · 82% left · ~/project").
	if len([]rune(trimmed)) <= 120 && strings.Count(trimmed, "·") >= 2 {
		if strings.Contains(lower, "%") || strings.Contains(lower, "left") || strings.Contains(lower, "used") ||
			strings.Contains(lower, "tokens") || strings.Contains(lower, "main") || strings.Contains(lower, "master") {
			return true
		}
	}
	return false
}

func isDraftSpinnerLine(trimmed string) bool {
	if trimmed == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(trimmed)
	// Braille spinner characters U+2800..U+28FF.
	if r >= 0x2800 && r <= 0x28FF {
		return true
	}
	lower := strings.ToLower(trimmed)
	if strings.Contains(lower, "esc to interrupt") {
		return true
	}
	// Claude / Codex / agy animated status prefixes.
	for _, p := range []string{"• working", "◦ working", "● working", "working (", "thinking", "reasoning", "compacting", "✳ ", "✶ ", "✻ ", "✽ ", "✢ ", "⏳ "} {
		if strings.HasPrefix(lower, p) && len([]rune(trimmed)) <= 100 {
			return true
		}
	}
	return false
}

func findAnchorLineIndex(lines []string, message string, preferLastLine bool) int {
	candidates := extractAnchorNeedles(message, preferLastLine)
	for _, needle := range candidates {
		for i := len(lines) - 1; i >= 0; i-- {
			lineNorm := normalizeDraftLine(lines[i])
			if lineNorm == "" {
				continue
			}
			if strings.Contains(lineNorm, needle) || (len(lineNorm) >= 12 && strings.Contains(needle, lineNorm)) {
				return i
			}
		}
	}
	return -1
}

func extractAnchorNeedles(message string, preferLastLine bool) []string {
	rawLines := strings.Split(strings.ReplaceAll(message, "\r\n", "\n"), "\n")
	nonEmpty := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		norm := normalizeDraftLine(line)
		if len([]rune(norm)) >= 4 {
			nonEmpty = append(nonEmpty, norm)
		}
	}
	if len(nonEmpty) == 0 {
		norm := normalizeDraftLine(message)
		if norm != "" {
			return []string{norm}
		}
		return nil
	}
	ordered := make([]string, 0, 4)
	add := func(s string) {
		if s == "" {
			return
		}
		// Limit needle length so wrapped terminal lines still match the prefix.
		runes := []rune(s)
		if len(runes) > 36 {
			s = string(runes[:36])
		}
		for _, existing := range ordered {
			if existing == s {
				return
			}
		}
		ordered = append(ordered, s)
	}
	if preferLastLine {
		add(nonEmpty[len(nonEmpty)-1])
		if len(nonEmpty) > 1 {
			add(nonEmpty[len(nonEmpty)-2])
		}
		add(nonEmpty[0])
	} else {
		add(nonEmpty[0])
		add(nonEmpty[len(nonEmpty)-1])
	}
	return ordered
}

func normalizeDraftLine(line string) string {
	trimmed := strings.TrimSpace(line)
	trimmed = strings.TrimLeft(trimmed, "│┃›❯>•●⏺✦◆- ")
	return strings.Join(strings.Fields(trimmed), " ")
}

func normalizeDraftCompare(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(value) {
		if unicode.IsSpace(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func cleanDraftBodyLines(lines []string) []string {
	out := make([]string, 0, len(lines))
	inFence := false
	for _, raw := range lines {
		rightTrimmed := strings.TrimRight(raw, " \t\r")
		trimmed := strings.TrimSpace(rightTrimmed)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
		}
		if !inFence {
			if isDraftSpinnerLine(trimmed) || isDraftFooterOrInputLine(trimmed) {
				continue
			}
			// Skip TUI tool-call summary lines that are already shown in ActivityProcessCard.
			if isDraftToolSummaryLine(trimmed) {
				continue
			}
		}
		// Strip leading TUI bullet prefix on assistant prose lines.
		cleaned := stripLeadingAssistantBullet(rightTrimmed)
		out = append(out, cleaned)
	}
	// Trim leading/trailing empty lines.
	for len(out) > 0 && strings.TrimSpace(out[0]) == "" {
		out = out[1:]
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	if len(out) == 0 {
		return nil
	}
	return dedentDraftLines(out)
}

func isDraftToolSummaryLine(trimmed string) bool {
	if strings.HasPrefix(trimmed, "⎿") || strings.HasPrefix(trimmed, "└ ") {
		return true
	}
	rest := trimmed
	hasBullet := false
	for _, prefix := range []string{"• ", "● ", "⏺ ", "◦ "} {
		if strings.HasPrefix(rest, prefix) {
			rest = strings.TrimSpace(strings.TrimPrefix(rest, prefix))
			hasBullet = true
			break
		}
	}
	if !hasBullet {
		return false
	}
	lower := strings.ToLower(rest)
	for _, toolVerb := range []string{
		"ran ", "running ", "explored ", "exploring ",
		"read(", "edit(", "write(", "bash(", "grep(", "glob(", "search(", "webfetch(", "websearch(", "task(",
		"called ", "calling ",
	} {
		if strings.HasPrefix(lower, toolVerb) {
			return true
		}
	}
	return false
}

func stripLeadingAssistantBullet(line string) string {
	trimmedLeft := strings.TrimLeft(line, " ")
	for _, prefix := range []string{"• ", "● ", "⏺ ", "✦ "} {
		if strings.HasPrefix(trimmedLeft, prefix) {
			return strings.TrimPrefix(trimmedLeft, prefix)
		}
	}
	return line
}

func dedentDraftLines(lines []string) []string {
	minIndent := -1
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		indent := 0
		for _, r := range line {
			if r == ' ' {
				indent++
			} else {
				break
			}
		}
		if minIndent < 0 || indent < minIndent {
			minIndent = indent
		}
	}
	if minIndent <= 0 {
		return lines
	}
	result := make([]string, len(lines))
	for i, line := range lines {
		if len(line) >= minIndent && strings.TrimSpace(line[:minIndent]) == "" {
			result[i] = line[minIndent:]
		} else {
			result[i] = strings.TrimLeft(line, " ")
		}
	}
	return result
}

func trimUTF8Tail(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	start := len(s) - maxBytes
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return s[start:]
}
