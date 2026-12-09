package api

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

func TestAITranscriptWithoutInitialMessagesIsPending(t *testing.T) {
	for _, cli := range []string{"codex", "claude"} {
		for _, initial := range []string{"missing", "empty", "metadata"} {
			t.Run(cli+"/"+initial, func(t *testing.T) {
				client, home := transcriptTestClient(t)
				record := writeTranscriptFixture(t, home, cli, "first-prompt", time.Now())
				metadata := `{"type":"session_meta","payload":{"id":"first-prompt","cwd":"/project"}}` + "\n"
				prompt := `{"type":"event_msg","payload":{"type":"user_message","message":"hello"}}` + "\n" +
					`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"hello"}]}}` + "\n"
				if cli == "claude" {
					metadata = `{"type":"system","sessionId":"first-prompt","cwd":"/project"}` + "\n"
					prompt = `{"type":"user","uuid":"u1","cwd":"/project","message":{"content":"hello"}}` + "\n"
				}
				if initial == "missing" {
					if err := os.Remove(record); err != nil {
						t.Fatal(err)
					}
				} else {
					content := metadata
					if initial == "empty" {
						content = ""
					}
					if err := os.WriteFile(record, []byte(content), 0600); err != nil {
						t.Fatal(err)
					}
				}
				ctx := context.Background()
				if _, _, _, err := readAICLITranscript(ctx, client, cli, "/project", t.Name(), "", nil, record); !errors.Is(err, errAITranscriptPending) {
					t.Fatalf("before first prompt: got %v, want pending", err)
				}
				if err := os.WriteFile(record, []byte(metadata+prompt), 0600); err != nil {
					t.Fatal(err)
				}
				messages, selected, state, err := readAICLITranscript(ctx, client, cli, "/project", t.Name(), "", nil, record)
				if err != nil || selected != record || state != aiTurnRunning || len(messages) != 1 || messages[0].Content != "hello" {
					t.Fatalf("after first prompt: messages=%+v path=%q state=%v err=%v", messages, selected, state, err)
				}
			})
		}
	}
}
