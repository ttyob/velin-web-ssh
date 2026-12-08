package api

import "strings"

type terminalConfirmation struct {
	Kind  string `json:"kind"`
	Title string `json:"title"`
}

// This is a screen hint, not a native approval ID. Responses remain manual
// single keys checked against the complete live screen fingerprint.
func detectTerminalConfirmation(cli, text string) *terminalConfirmation {
	if cli != "agy" && cli != "codex" && cli != "claude" {
		return nil
	}
	heading, allow, deny, controls := false, false, false, false
	lines := strings.Split(strings.ToLower(text), "\n")
	for index, raw := range lines {
		line := strings.Trim(raw, " \t\r│┃╭╮╰╯─━┌┐└┘>›❯")
		joined := line
		for next := index + 1; next < len(lines) && next <= index+2; next++ {
			joined += " " + strings.Trim(lines[next], " \t\r│┃╭╮╰╯─━┌┐└┘")
		}
		joined = strings.Join(strings.Fields(joined), " ")
		for _, question := range []string{
			"would you like to run the following command?", "would you like to make the following edits?",
			"do you trust the contents of this project?", "do you trust the contents of this directory?",
			"quick safety check: is this a project you created or one you trust?",
		} {
			if strings.HasPrefix(joined, question) {
				heading = true
			}
		}
		switch line {
		case "run this command?", "allow access to this url?", "allow calling this tool?",
			"do you want to proceed?", "do you trust the contents of this project?",
			"allow access to this file?", "allow access to this folder?", "allow creating this file?",
			"apply this change?", "permission required",
			"would you like to run the following command?", "would you like to make the following edits?",
			"do you trust the contents of this directory?", "do you trust the files in this folder?",
			"is this a project you created or one you trust?":
			heading = true
		}
		if strings.HasPrefix(line, "do you want to ") && strings.HasSuffix(line, "?") {
			heading = true
		}
		if strings.HasPrefix(line, "yes,") || strings.HasPrefix(line, "1. yes") || strings.HasPrefix(line, "allow once") {
			allow = true
		}
		if strings.HasPrefix(line, "no,") || strings.HasPrefix(line, "2. no") || strings.HasPrefix(line, "3. no") || strings.HasPrefix(line, "deny") {
			deny = true
		}
		if (strings.Contains(line, "enter") && (strings.Contains(line, "confirm") || strings.Contains(line, "select"))) ||
			strings.Contains(line, "esc to cancel") ||
			(strings.Contains(line, "navigate") && strings.Contains(line, "↑")) {
			controls = true
		}
	}
	if heading && allow && deny && controls {
		return &terminalConfirmation{Kind: "terminal_confirmation", Title: "终端需要确认"}
	}
	return nil
}
