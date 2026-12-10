package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/sftp"
)

func historyUser(t *testing.T, id string) string {
	t.Helper()
	return transcriptRecordJSON(t, codexUserTranscriptRecord("", id, "", id))
}

func historyAnswer(id, text string) string {
	return fmt.Sprintf(`{"type":"event_msg","payload":{"type":"task_complete","turn_id":%q,"last_agent_message":%q}}`, id, text)
}

func historySnapshot(t *testing.T, client *sftp.Client, name, scope string) aiTranscriptSnapshot {
	t.Helper()
	snapshot, err := readAICLITranscriptSnapshot(context.Background(), client, "codex", "/project", scope, "", nil, name)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func historyFixture(t *testing.T, home, id string, lines ...string) string {
	t.Helper()
	return writeRawCodexTranscript(t, home, id, append([]string{fmt.Sprintf(`{"type":"session_meta","payload":{"id":%q,"cwd":"/project"}}`, id)}, lines...))
}

func historyReconnectClient(t *testing.T, home string) *sftp.Client {
	t.Helper()
	left, right := net.Pipe()
	server, err := sftp.NewServer(right, sftp.WithServerWorkingDirectory(home))
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve()
	client, err := sftp.NewClientPipe(left, left)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close(); _ = server.Close() })
	return client
}

func TestAITranscriptSnapshotRetainsProseAcrossLargeReasoningAndCommentary(t *testing.T) {
	for _, extra := range []string{
		`{"type":"response_item","payload":{"type":"reasoning","content":"` + strings.Repeat("synthetic padding ", 70000) + `"}}` + "\n" + historyAnswer("t2", "answer two"),
		strings.Repeat(`{"type":"event_msg","payload":{"type":"agent_message","phase":"commentary","message":"progress"}}`+"\n", 610),
	} {
		client, home := transcriptTestClient(t)
		name := historyFixture(t, home, "regression", historyUser(t, "u1"), historyAnswer("t1", "answer one"), historyUser(t, "u2"))
		initial := historySnapshot(t, client, name, t.Name())
		appendRawTranscript(t, name, []string{extra})
		current := historySnapshot(t, client, name, t.Name())
		want := 3
		if strings.Contains(extra, "answer two") {
			want = 4
		}
		if len(current.Messages) != want || current.Generation != initial.Generation || !reflect.DeepEqual(current.Messages[:3], initial.Messages) || current.CatchingUp {
			t.Fatalf("history lost: initial=%+v current=%+v", initial, current)
		}
		aiTranscriptCache.Delete(t.Name() + "\x00codex\x00/project\x00" + name)
		cold := historySnapshot(t, client, name, t.Name())
		if !reflect.DeepEqual(current.Messages, cold.Messages) || cold.Generation != initial.Generation || cold.WindowStart != 0 {
			t.Fatalf("cold/current differ: cold=%+v current=%+v", cold, current)
		}
	}
}

func TestAITranscriptHistoryCountsOnlyEffectiveProseAndPreservesTrimmedSources(t *testing.T) {
	client, home := transcriptTestClient(t)
	lines := make([]string, 0, 1900)
	for index := 0; index < 625; index++ {
		lines = append(lines, historyUser(t, fmt.Sprintf("u%04d", index)),
			`{"type":"event_msg","payload":{"type":"agent_message","phase":"commentary","message":"progress"}}`,
			historyAnswer(fmt.Sprintf("hidden%d", index), "<think>reasoning only</think>"))
	}
	name := historyFixture(t, home, "quota", lines...)
	initial := historySnapshot(t, client, name, t.Name())
	if len(initial.Messages) != 600 || initial.Messages[0].Content != "u0025" || initial.WindowStart != initial.Messages[0].SourceOffset || !initial.HasMore || initial.Before == "" {
		t.Fatalf("invalid effective window: %+v", initial)
	}
	page, err := readAITranscriptHistory(context.Background(), client, name, "codex", initial.Before, t.Name())
	if err != nil || len(page.Messages) != 25 || page.Messages[0].Content != "u0000" || page.Messages[24].Content != "u0024" || page.HasMore || page.Before != "" || page.WindowStart != 0 {
		t.Fatalf("trimmed history unavailable: page=%+v err=%v", page, err)
	}
	if page.Generation != initial.Generation || page.Messages[24].SourceOffset >= initial.WindowStart {
		t.Fatal("history crossed the source window boundary")
	}
}

func TestAITranscriptHistoryEmptyPagesCrossSingleReasoningLargerThanBudget(t *testing.T) {
	client, home := transcriptTestClient(t)
	name := historyFixture(t, home, "long-history", historyUser(t, "old-question"),
		`{"type":"response_item","payload":{"type":"reasoning","content":"`+strings.Repeat("x", 3*aiTranscriptColdStateScanBytes)+`"}}`,
		historyAnswer("latest", "latest answer"))
	snapshot := historySnapshot(t, client, name, t.Name())
	if len(snapshot.Messages) != 1 || snapshot.Messages[0].Content != "latest answer" || !snapshot.HasMore {
		t.Fatalf("unexpected cold window: %+v", snapshot)
	}
	cursor, found, empty := snapshot.Before, false, 0
	for index := 0; index < 8 && cursor != ""; index++ {
		page, err := readAITranscriptHistory(context.Background(), client, name, "codex", cursor, t.Name())
		if err != nil {
			t.Fatal(err)
		}
		if page.Generation != snapshot.Generation || page.WindowStart > snapshot.WindowStart {
			t.Fatal("history generation/window changed")
		}
		if len(page.Messages) == 0 {
			empty++
		}
		for _, message := range page.Messages {
			if message.Content == "old-question" {
				found = true
			}
		}
		if page.HasMore && (page.Before == "" || page.Before == cursor) {
			t.Fatal("empty history page did not advance")
		}
		cursor = page.Before
	}
	if !found || empty == 0 || cursor != "" {
		t.Fatalf("cannot cross reasoning: found=%v empty=%d cursor=%q", found, empty, cursor)
	}
}

func TestAITranscriptAppendBudgetPreservesKnownHistoryAndPartialJSON(t *testing.T) {
	client, home := transcriptTestClient(t)
	name := historyFixture(t, home, "append-budget", historyUser(t, "u1"), historyAnswer("t1", "one"), historyUser(t, "u2"))
	initial := historySnapshot(t, client, name, t.Name())
	appendRawTranscript(t, name, []string{`{"type":"response_item","payload":{"type":"reasoning","content":"` + strings.Repeat("x", 3*aiTranscriptLimitBytes) + `"}}`, historyAnswer("t2", "two")})
	catchingUp := 0
	for index := 0; index < 8; index++ {
		current := historySnapshot(t, client, name, t.Name())
		if current.Generation != initial.Generation || len(current.Messages) < 3 || !reflect.DeepEqual(current.Messages[:3], initial.Messages) {
			t.Fatal("append replaced known history")
		}
		if current.CatchingUp {
			catchingUp++
			continue
		}
		if len(current.Messages) != 4 || current.Messages[3].Content != "two" || catchingUp == 0 {
			t.Fatalf("append was not fully consumed: %+v passes=%d", current, catchingUp)
		}
		break
	}
	if catchingUp == 8 {
		t.Fatal("append never completed")
	}
	partial := historyUser(t, "partial")
	info, _ := os.Stat(name)
	write := func(data string) {
		file, err := os.OpenFile(name, os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			t.Fatal(err)
		}
		_, err = file.WriteString(data)
		_ = file.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	write(partial[:len(partial)/2])
	first := historySnapshot(t, client, name, t.Name())
	second := historySnapshot(t, client, name, t.Name())
	if len(first.Messages) != 4 || len(second.Messages) != 4 || first.CatchingUp || second.CatchingUp {
		t.Fatal("partial JSON was consumed or caused a busy catchup")
	}
	write(partial[len(partial)/2:] + "\n")
	complete := historySnapshot(t, client, name, t.Name())
	if len(complete.Messages) != 5 || complete.Messages[4].Content != "partial" || complete.Messages[4].SourceOffset != info.Size() {
		t.Fatalf("partial record was not retried at its source offset: %+v", complete.Messages)
	}
}

func TestAITranscriptAppendMessageBudgetLeavesNoGapAfterCacheTrimming(t *testing.T) {
	client, home := transcriptTestClient(t)
	name := historyFixture(t, home, "many-append", historyUser(t, "initial"))
	snapshot := historySnapshot(t, client, name, t.Name())
	visible := append([]aiTranscriptMessage(nil), snapshot.Messages...)
	lines := make([]string, 0, 1000)
	for index := 0; index < 1000; index++ {
		lines = append(lines, historyUser(t, fmt.Sprintf("append%04d", index)))
	}
	appendRawTranscript(t, name, lines)
	previousMax := int64(0)
	passes := 0
	for ; passes < 8; passes++ {
		next := historySnapshot(t, client, name, t.Name())
		newCount := 0
		for _, message := range next.Messages {
			if message.SourceOffset > previousMax {
				newCount++
			}
		}
		if passes == 0 {
			newCount-- // The already displayed initial record.
		}
		if newCount > aiHistoryAppendMessages || len(next.Messages) > 600 {
			t.Fatalf("unbounded prose append: new=%d cached=%d", newCount, len(next.Messages))
		}
		kept := visible[:0]
		for _, message := range visible {
			if message.SourceOffset < next.WindowStart {
				kept = append(kept, message)
			}
		}
		visible = append(kept, next.Messages...)
		previousMax = next.Messages[len(next.Messages)-1].SourceOffset
		if next.Generation != snapshot.Generation {
			t.Fatal("append changed generation")
		}
		if !next.CatchingUp {
			break
		}
	}
	if len(visible) != 1001 || passes < 4 {
		t.Fatalf("window merge has gaps: messages=%d passes=%d", len(visible), passes)
	}
	for index, message := range visible[1:] {
		if message.Content != fmt.Sprintf("append%04d", index) {
			t.Fatalf("gap at %d: %+v", index, message)
		}
	}
}

func TestAITranscriptHistoryCursorBindingAndRewriteInvalidation(t *testing.T) {
	for _, operation := range []string{"truncate", "same-size overwrite", "larger overwrite"} {
		t.Run(operation, func(t *testing.T) {
			client, home := transcriptTestClient(t)
			lines := make([]string, 0, 620)
			for index := 0; index < 620; index++ {
				lines = append(lines, historyUser(t, fmt.Sprintf("u%04d", index)))
			}
			name := historyFixture(t, home, "reset", lines...)
			initial := historySnapshot(t, client, name, t.Name())
			other := historyFixture(t, home, "other", historyUser(t, "other"))
			for _, request := range []struct{ name, cli, cursor string }{
				{other, "codex", initial.Before}, {name, "claude", initial.Before},
				{name, "codex", "../../unauthorized.jsonl"},
			} {
				if _, err := readAITranscriptHistory(context.Background(), client, request.name, request.cli, request.cursor, t.Name()); !errors.Is(err, errAIHistoryReset) {
					t.Fatalf("unbound cursor accepted: %v", err)
				}
			}
			data, _ := os.ReadFile(name)
			switch operation {
			case "truncate":
				data = data[:len(data)/2]
			case "same-size overwrite":
				data = []byte(strings.ReplaceAll(string(data), "u0001", "v0001"))
			case "larger overwrite":
				data = []byte(strings.ReplaceAll(string(data), "u0001", "v0001") + historyUser(t, "new") + "\n")
			}
			if err := os.WriteFile(name, data, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := readAITranscriptHistory(context.Background(), client, name, "codex", initial.Before, t.Name()); !errors.Is(err, errAIHistoryReset) {
				t.Fatalf("stale cursor accepted after %s: %v", operation, err)
			}
			next := historySnapshot(t, client, name, t.Name())
			if next.Generation == initial.Generation {
				t.Fatal("observed rewrite did not change generation")
			}
		})
	}
}

func TestAITranscriptHistoryCursorSurvivesAppendAndSFTPReconnect(t *testing.T) {
	client, home := transcriptTestClient(t)
	lines := make([]string, 0, 620)
	for index := 0; index < 620; index++ {
		lines = append(lines, historyUser(t, fmt.Sprintf("u%04d", index)))
	}
	name := historyFixture(t, home, "reconnect", lines...)
	initial := historySnapshot(t, client, name, t.Name())
	appendRawTranscript(t, name, []string{historyUser(t, "appended")})
	reconnected := historyReconnectClient(t, home)
	aiTranscriptCache.Delete(t.Name() + "\x00codex\x00/project\x00" + name)
	cold := historySnapshot(t, reconnected, name, t.Name())
	if cold.Generation != initial.Generation {
		t.Fatal("append/reconnect changed generation")
	}
	page, err := readAITranscriptHistory(context.Background(), reconnected, name, "codex", initial.Before, t.Name())
	if err != nil || len(page.Messages) != 20 || page.Generation != initial.Generation {
		t.Fatalf("reconnected cursor failed: %+v %v", page, err)
	}
	// Losing the terminal cache alone must retain the deterministic identity.
	aiTranscriptCache.Delete(t.Name() + "\x00codex\x00/project\x00" + name)
	aiHistoryVersions.Lock()
	delete(aiHistoryVersions.items, aiHistorySourceKey(name, "codex", t.Name()))
	aiHistoryVersions.Unlock()
	cold = historySnapshot(t, reconnected, name, t.Name())
	if cold.Generation != initial.Generation {
		t.Fatal("cold identity changed without an observed replacement")
	}
	if _, err := readAITranscriptHistory(context.Background(), reconnected, name, "codex", initial.Before, t.Name()); err != nil {
		t.Fatalf("cursor failed after cold identity reconstruction: %v", err)
	}
}

func TestAITranscriptSourceOffsetsForAllCLIsAndNewestIDValue(t *testing.T) {
	for _, test := range []struct{ cli, record string }{
		{"codex", historyUser(t, "source")},
		{"claude", `{"type":"assistant","uuid":"source","message":{"content":"<think>private</think>answer"}}`},
		{"agy", `{"type":"PLANNER_RESPONSE","step_index":1,"content":"<think>private</think>answer"}`},
	} {
		messages := parseAITranscriptLine([]byte(test.record), test.cli, 8123)
		if len(messages) != 1 || messages[0].SourceOffset != 8123 || strings.Contains(messages[0].Content, "private") {
			t.Fatalf("%s source/filter failure: %+v", test.cli, messages)
		}
	}
	client, home := transcriptTestClient(t)
	name := filepath.Join(home, "updates.jsonl")
	if err := os.WriteFile(name, []byte(historyAnswer("same", "old")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	read, err := readAITranscriptTail(client, name, "codex", aiTranscriptColdStateScanBytes)
	if err != nil {
		t.Fatal(err)
	}
	cached := cachedAITranscript{path: name, size: read.size, consumed: read.consumed, modified: read.modified, messages: read.messages, generation: read.generation}
	appendRawTranscript(t, name, []string{historyAnswer("same", "new")})
	cached, err = refreshAITranscript(context.Background(), client, cached, "codex")
	if err != nil || len(cached.messages) != 1 || cached.messages[0].Content != "new" || cached.messages[0].SourceOffset != read.consumed {
		t.Fatalf("source update was hidden by stale duplicate: %+v %v", cached.messages, err)
	}
}

func TestAITranscriptHistoryCursorReuseRenewalAndScopeBinding(t *testing.T) {
	client, home := transcriptTestClient(t)
	lines := make([]string, 620)
	for index := range lines {
		lines[index] = historyUser(t, fmt.Sprintf("u%04d", index))
	}
	name := historyFixture(t, home, "cursor-lifetime", lines...)
	initial := historySnapshot(t, client, name, t.Name())
	unchanged := historySnapshot(t, client, name, t.Name())
	if initial.Before == "" || unchanged.Before != initial.Before {
		t.Fatal("unchanged window did not reuse its cursor")
	}
	appendRawTranscript(t, name, []string{`{"type":"event_msg","payload":{"type":"agent_message","phase":"commentary","message":"progress"}}`})
	if afterAppend := historySnapshot(t, client, name, t.Name()); afterAppend.Before != initial.Before {
		t.Fatal("append with no window movement replaced its cursor")
	}
	if _, err := readAITranscriptHistory(context.Background(), client, name, "codex", initial.Before, t.Name()+"-other-host"); !errors.Is(err, errAIHistoryReset) {
		t.Fatalf("cursor crossed scopes: %v", err)
	}
	aiHistoryPages.Lock()
	old := aiHistoryPages.items[initial.Before]
	old.created = time.Now().Add(-31 * time.Minute)
	aiHistoryPages.items[initial.Before] = old
	aiHistoryPages.Unlock()
	if _, err := readAITranscriptHistory(context.Background(), client, name, "codex", initial.Before, t.Name()); !errors.Is(err, errAIHistoryReset) {
		t.Fatalf("expired cursor accepted: %v", err)
	}
	renewed := historySnapshot(t, client, name, t.Name())
	if renewed.Before == "" || renewed.Before == initial.Before || renewed.Generation != initial.Generation || renewed.WindowStart != initial.WindowStart {
		t.Fatal("snapshot did not renew an expired cursor in the same window")
	}
	if _, err := readAITranscriptHistory(context.Background(), client, name, "codex", renewed.Before, t.Name()); err != nil {
		t.Fatalf("renewed cursor is unusable: %v", err)
	}
	aiHistoryPages.Lock()
	delete(aiHistoryPages.items, renewed.Before)
	aiHistoryPages.Unlock()
	if _, err := readAITranscriptHistory(context.Background(), client, name, "codex", renewed.Before, t.Name()); !errors.Is(err, errAIHistoryReset) {
		t.Fatalf("evicted cursor accepted: %v", err)
	}
	recovered := historySnapshot(t, client, name, t.Name())
	if recovered.Before == "" || recovered.Before == renewed.Before {
		t.Fatal("snapshot did not recover an evicted cursor")
	}
}

func TestAITranscriptHistoryFragmentCacheHasAggregateBudget(t *testing.T) {
	// Isolate this global cache without changing any file or production state.
	aiHistoryPages.Lock()
	previous := aiHistoryPages.items
	aiHistoryPages.items = make(map[string]aiHistoryPage)
	aiHistoryPages.Unlock()
	t.Cleanup(func() {
		aiHistoryPages.Lock()
		aiHistoryPages.items = previous
		aiHistoryPages.Unlock()
	})
	var first string
	for index := 0; index < 10; index++ {
		cursor := aiHistorySavePage(aiHistoryPage{source: fmt.Sprint(index), generation: "g", boundary: 1,
			fragment: make([]byte, 8<<20)})
		if cursor == "" {
			t.Fatal("in-budget fragment was rejected")
		}
		if index == 0 {
			first = cursor
		}
	}
	aiHistoryPages.Lock()
	defer aiHistoryPages.Unlock()
	total := 0
	for _, page := range aiHistoryPages.items {
		total += len(page.fragment)
	}
	if total > aiHistoryFragmentBudget || len(aiHistoryPages.items) > aiHistoryCursorLimit {
		t.Fatalf("unbounded cursor cache: bytes=%d count=%d", total, len(aiHistoryPages.items))
	}
	if _, exists := aiHistoryPages.items[first]; exists {
		t.Fatal("memory pressure did not evict the oldest cursor")
	}
}

func TestAITranscriptSnapshotConcurrentRefreshKeepsConsumedMonotonic(t *testing.T) {
	client, home := transcriptTestClient(t)
	name := historyFixture(t, home, "concurrent", historyUser(t, "initial"))
	initial := historySnapshot(t, client, name, t.Name())
	lines := make([]string, 1000)
	for index := range lines {
		lines[index] = historyUser(t, fmt.Sprintf("append%04d", index))
	}
	appendRawTranscript(t, name, lines)
	var workers sync.WaitGroup
	results := make(chan aiTranscriptSnapshot, 5)
	errors := make(chan error, 5)
	start := make(chan struct{})
	for index := 0; index < 5; index++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			snapshot, err := readAICLITranscriptSnapshot(context.Background(), client, "codex", "/project", t.Name(), "", nil, name)
			results <- snapshot
			errors <- err
		}()
	}
	close(start)
	workers.Wait()
	close(results)
	close(errors)
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}
	seen := map[int64]bool{}
	finished := 0
	for snapshot := range results {
		if snapshot.Generation != initial.Generation || len(snapshot.Messages) == 0 {
			t.Fatal("concurrent refresh changed source generation")
		}
		last := snapshot.Messages[len(snapshot.Messages)-1].SourceOffset
		if seen[last] {
			t.Fatal("concurrent calls consumed the same append range")
		}
		seen[last] = true
		if !snapshot.CatchingUp {
			finished++
		}
	}
	if finished != 1 {
		t.Fatalf("parallel refresh lost progress: finished=%d", finished)
	}
	value, _ := aiTranscriptCache.Load(t.Name() + "\x00codex\x00/project\x00" + name)
	cached := value.(cachedAITranscript)
	info, _ := os.Stat(name)
	if cached.consumed != info.Size() || cached.catchingUp || cached.messages[len(cached.messages)-1].Content != "append0999" {
		t.Fatal("an older concurrent snapshot overwrote consumed progress")
	}
}

func TestAITranscriptClaudeProgressUpgradeRemovesEarlierProseBeforeQuota(t *testing.T) {
	client, home := transcriptTestClient(t)
	name := filepath.Join(home, "claude.jsonl")
	initial := `{"type":"assistant","uuid":"stream","message":{"content":"Checking the files"}}` + "\n"
	if err := os.WriteFile(name, []byte(initial), 0600); err != nil {
		t.Fatal(err)
	}
	read, err := readAITranscriptTail(client, name, "claude", aiTranscriptColdStateScanBytes)
	if err != nil || len(read.messages) != 1 {
		t.Fatalf("ordinary unmarked prose was discarded: %+v %v", read, err)
	}
	cached := cachedAITranscript{path: name, size: read.size, consumed: read.consumed, modified: read.modified,
		messages: read.messages, generation: read.generation}
	appendRawTranscript(t, name, []string{`{"type":"assistant","uuid":"stream","message":{"stop_reason":"tool_use","content":[{"type":"text","text":"Checking the files"},{"type":"tool_use","id":"tool"}]}}`})
	cached, err = refreshAITranscript(context.Background(), client, cached, "claude")
	if err != nil || len(cached.messages) != 0 {
		t.Fatalf("same-ID progress upgrade left stale prose: %+v %v", cached.messages, err)
	}
	cold, err := readAITranscriptTail(client, name, "claude", aiTranscriptColdStateScanBytes)
	if err != nil || len(cold.messages) != 0 {
		t.Fatalf("cold read revived an older progress value: %+v %v", cold.messages, err)
	}
	lines := []string{`{"type":"assistant","uuid":"answer","message":{"content":"final answer"}}`}
	for index := 0; index < 610; index++ {
		lines = append(lines, fmt.Sprintf(`{"type":"assistant","uuid":"progress%d","message":{"stop_reason":"tool_use","content":"Checking"}}`, index))
	}
	appendRawTranscript(t, name, lines)
	cold, err = readAITranscriptTail(client, name, "claude", aiTranscriptColdStateScanBytes)
	if err != nil || len(cold.messages) != 1 || cold.messages[0].Content != "final answer" {
		t.Fatalf("Claude progress consumed the prose quota: %+v %v", cold.messages, err)
	}
}

func TestAITranscriptClaudeTombstoneSurvivesHistoryPageBoundary(t *testing.T) {
	client, home := transcriptTestClient(t)
	name := filepath.Join(home, "claude-history.jsonl")
	lines := []string{`{"type":"assistant","uuid":"stream","message":{"content":"temporary progress"}}`}
	for index := 0; index < 625; index++ {
		lines = append(lines, fmt.Sprintf(`{"type":"user","uuid":"u%d","message":{"content":"question%d"}}`, index, index))
	}
	lines = append(lines, `{"type":"assistant","uuid":"stream","message":{"stop_reason":"tool_use","content":"temporary progress"}}`)
	if err := os.WriteFile(name, []byte(strings.Join(lines, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	read, err := readAITranscriptTail(client, name, "claude", aiTranscriptColdStateScanBytes)
	if err != nil || len(read.messages) != 600 || read.before == "" {
		t.Fatalf("invalid cold page: %d %v", len(read.messages), err)
	}
	page, err := readAITranscriptHistory(context.Background(), client, name, "claude", read.before)
	if err != nil || len(page.Messages) != 25 || page.HasMore {
		t.Fatalf("older page revived progress: %+v %v", page.Messages, err)
	}
}

func TestAITranscriptAppendedTombstoneDoesNotReviveOlderHistory(t *testing.T) {
	client, home := transcriptTestClient(t)
	name := filepath.Join(home, "appended-tombstone.jsonl")
	lines := []string{`{"type":"assistant","uuid":"stream","message":{"content":"temporary progress"}}`}
	for index := 0; index < 625; index++ {
		lines = append(lines, fmt.Sprintf(`{"type":"user","uuid":"u%d","message":{"content":"question%d"}}`, index, index))
	}
	if err := os.WriteFile(name, []byte(strings.Join(lines, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	read, err := readAITranscriptTail(client, name, "claude", aiTranscriptColdStateScanBytes)
	if err != nil || len(read.messages) != 600 || read.windowStart <= 0 || read.before == "" {
		t.Fatalf("invalid initial page: count=%d err=%v", len(read.messages), err)
	}
	cached := cachedAITranscript{path: name, size: read.size, consumed: read.consumed, modified: read.modified,
		messages: read.messages, generation: read.generation, windowStart: read.windowStart, before: read.before}
	appendRawTranscript(t, name, []string{`{"type":"assistant","uuid":"stream","message":{"stop_reason":"tool_use","content":"temporary progress"}}`})
	cached, err = refreshAITranscript(context.Background(), client, cached, "claude")
	if err != nil {
		t.Fatal(err)
	}
	for _, cursor := range []string{read.before, cached.before} {
		page, err := readAITranscriptHistory(context.Background(), client, name, "claude", cursor)
		if err != nil || len(page.Messages) != 25 || page.HasMore {
			t.Fatalf("appended tool_use revived old provisional prose: count=%d messages=%+v err=%v", len(page.Messages), page.Messages, err)
		}
	}
}

func TestAITranscriptHistoryAppendedTombstonePartialAndBudget(t *testing.T) {
	for _, test := range []struct {
		name            string
		partialAtCursor bool
		padding         int
	}{
		{name: "partial before cursor", partialAtCursor: true},
		{name: "tail larger than budget", padding: aiTranscriptColdStateScanBytes + (2 << 20)},
	} {
		t.Run(test.name, func(t *testing.T) {
			client, home := transcriptTestClient(t)
			name := filepath.Join(home, "tail-check.jsonl")
			lines := []string{`{"type":"assistant","uuid":"stream","message":{"content":"temporary progress"}}`}
			for index := 0; index < 625; index++ {
				lines = append(lines, fmt.Sprintf(`{"type":"user","uuid":"u%d","message":{"content":"question%d"}}`, index, index))
			}
			data := strings.Join(lines, "\n") + "\n"
			upgrade := `{"type":"assistant","uuid":"stream","message":{"stop_reason":"tool_use","content":"temporary progress"}}` + "\n"
			if test.partialAtCursor {
				data += upgrade[:len(upgrade)/2]
			}
			if err := os.WriteFile(name, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			read, err := readAITranscriptTail(client, name, "claude", aiTranscriptColdStateScanBytes)
			if err != nil || len(read.messages) != 600 || read.before == "" {
				t.Fatalf("invalid cold page: count=%d err=%v", len(read.messages), err)
			}
			file, err := os.OpenFile(name, os.O_WRONLY|os.O_APPEND, 0600)
			if err != nil {
				t.Fatal(err)
			}
			if test.partialAtCursor {
				_, err = file.WriteString(upgrade[len(upgrade)/2:])
			} else {
				_, err = file.WriteString(`{"type":"progress","content":"` + strings.Repeat("x", test.padding) + `"}` + "\n" + upgrade)
			}
			_ = file.Close()
			if err != nil {
				t.Fatal(err)
			}
			cursor, count, empty := read.before, 0, 0
			for step := 0; step < 6 && cursor != ""; step++ {
				page, err := readAITranscriptHistory(context.Background(), client, name, "claude", cursor)
				if err != nil {
					t.Fatal(err)
				}
				for _, message := range page.Messages {
					if message.ID == "claude:stream" {
						t.Fatal("partial/over-budget tail resurrected provisional prose")
					}
				}
				count += len(page.Messages)
				if len(page.Messages) == 0 {
					empty++
				}
				if page.HasMore && (page.Before == "" || page.Before == cursor) {
					t.Fatal("tail-check progress reused a stale cursor")
				}
				cursor = page.Before
			}
			if cursor != "" || count != 25 || test.padding > 0 && empty == 0 {
				t.Fatalf("tail check failed to finish: cursor=%q count=%d empty=%d", cursor, count, empty)
			}
		})
	}
}

// Gate the second read: the head read has finished, and the identity checker is
// now validating the prior generation's anchor, where the old global lock sat.
type historyReadGate struct {
	active      atomic.Bool
	reads       atomic.Int32
	entered     chan struct{}
	release     chan struct{}
	releaseOnce sync.Once
}

type historyGatedFile struct {
	*os.File
	gate *historyReadGate
}

func (file *historyGatedFile) ReadAt(data []byte, offset int64) (int, error) {
	if file.gate.active.Load() && file.gate.reads.Add(1) == 2 {
		close(file.gate.entered)
		<-file.gate.release
	}
	return file.File.ReadAt(data, offset)
}

type historyGateHandler struct{ gate *historyReadGate }

func (handler historyGateHandler) Fileread(request *sftp.Request) (io.ReaderAt, error) {
	file, err := os.Open(request.Filepath)
	if err != nil {
		return nil, err
	}
	return &historyGatedFile{File: file, gate: handler.gate}, nil
}

func (handler historyGateHandler) Filelist(request *sftp.Request) (sftp.ListerAt, error) {
	info, err := os.Stat(request.Filepath)
	if err != nil {
		return nil, err
	}
	return historyFileInfoList{info}, nil
}

type historyFileInfoList []os.FileInfo

func (items historyFileInfoList) ListAt(target []os.FileInfo, offset int64) (int, error) {
	if offset >= int64(len(items)) {
		return 0, io.EOF
	}
	n := copy(target, items[offset:])
	if n < len(target) {
		return n, io.EOF
	}
	return n, nil
}

func TestAITranscriptHistorySlowSourceDoesNotBlockOtherSources(t *testing.T) {
	fastClient, home := transcriptTestClient(t)
	slowName := historyFixture(t, home, "slow-identity", historyUser(t, "slow"))
	fastName := historyFixture(t, home, "fast-identity", historyUser(t, "fast"))
	gate := &historyReadGate{entered: make(chan struct{}), release: make(chan struct{})}
	defer gate.releaseOnce.Do(func() { close(gate.release) })
	left, right := net.Pipe()
	handler := historyGateHandler{gate: gate}
	server := sftp.NewRequestServer(right, sftp.Handlers{FileGet: handler, FileList: handler})
	go server.Serve()
	slowClient, err := sftp.NewClientPipe(left, left)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = slowClient.Close(); _ = server.Close() })
	slowFile, err := slowClient.Open(slowName)
	if err != nil {
		t.Fatal(err)
	}
	defer slowFile.Close()
	defer gate.releaseOnce.Do(func() { close(gate.release) })
	_, initial, err := aiHistoryIdentity(slowFile, slowName, "codex", t.Name())
	if err != nil {
		t.Fatal(err)
	}
	gate.active.Store(true)
	slowDone := make(chan error, 1)
	go func() {
		_, version, err := aiHistoryIdentity(slowFile, slowName, "codex", t.Name())
		if err == nil && version.generation != initial.generation {
			err = fmt.Errorf("slow source append changed generation")
		}
		slowDone <- err
	}()
	select {
	case <-gate.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("slow source did not reach anchor validation")
	}
	appendRawTranscript(t, slowName, []string{historyUser(t, "appended")})
	fastDone := make(chan error, 1)
	go func() {
		file, err := fastClient.Open(fastName)
		if err == nil {
			defer file.Close()
			_, _, err = aiHistoryIdentity(file, fastName, "codex", t.Name())
		}
		fastDone <- err
	}()
	select {
	case err := <-fastDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("a slow source held the global identity-map lock")
	}
	gate.releaseOnce.Do(func() { close(gate.release) })
	if err := <-slowDone; err != nil {
		t.Fatal(err)
	}
	_, latest, err := aiHistoryIdentity(slowFile, slowName, "codex", t.Name())
	info, _ := os.Stat(slowName)
	if err != nil || latest.generation != initial.generation || latest.size != info.Size() {
		t.Fatalf("same-source watermark regressed: version=%+v err=%v", latest, err)
	}
}

func TestAITranscriptEmptyUpgradeWindowRetainsItsDeletionBoundary(t *testing.T) {
	client, home := transcriptTestClient(t)
	name := filepath.Join(home, "empty-window.jsonl")
	oldUser := `{"type":"user","uuid":"old-user","message":{"content":"old question"}}` + "\n"
	padding := `{"type":"progress","content":"` + strings.Repeat("x", 2*aiTranscriptColdStateScanBytes) + `"}` + "\n"
	assistant := `{"type":"assistant","uuid":"stream","message":{"content":"temporary progress"}}` + "\n"
	if err := os.WriteFile(name, []byte(oldUser+padding+assistant), 0600); err != nil {
		t.Fatal(err)
	}
	read, err := readAITranscriptTail(client, name, "claude", aiTranscriptColdStateScanBytes)
	if err != nil || len(read.messages) != 1 || read.windowStart != int64(len(oldUser)+len(padding)) {
		t.Fatalf("invalid source window: %+v %v", read, err)
	}
	cached := cachedAITranscript{path: name, size: read.size, consumed: read.consumed, modified: read.modified,
		messages: read.messages, generation: read.generation, windowStart: read.windowStart, before: read.before}
	appendRawTranscript(t, name, []string{`{"type":"assistant","uuid":"stream","message":{"stop_reason":"tool_use","content":"temporary progress"}}`})
	cached, err = refreshAITranscript(context.Background(), client, cached, "claude")
	if err != nil || len(cached.messages) != 0 || cached.windowStart != read.windowStart {
		t.Fatalf("empty window lost its authoritative deletion range: %+v %v", cached, err)
	}
	snapshot := aiTranscriptSnapshotForCached(cached)
	if !snapshot.HasMore || snapshot.Before == "" || snapshot.WindowStart > int64(len(oldUser)+len(padding)) {
		t.Fatal("empty update would retain the old assistant or discard earlier user history")
	}
}
