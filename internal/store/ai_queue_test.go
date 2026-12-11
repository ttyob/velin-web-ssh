package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func queueStoreFixture(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	for _, u := range []string{"owner", "other"} {
		if err = s.CreateUser(u, u, "hash", "user"); err != nil {
			t.Fatal(err)
		}
	}
	return s
}
func queueTask(id string) AIPromptTask {
	return AIPromptTask{ID: id, Text: "do work", CLI: "claude", Directory: "/project", Record: "conversation.jsonl"}
}
func TestAIPromptIdempotencySurvivesEditsDeletionAndHistoryWindow(t *testing.T) {
	s := queueStoreFixture(t)
	original := queueTask("idempotent-task")
	q, err := s.EnqueueAIPrompt("owner", "s", original, false)
	if err != nil {
		t.Fatal(err)
	}
	revision := q.Revision
	q, err = s.EnqueueAIPrompt("owner", "s", original, false)
	if err != nil || q.Revision != revision {
		t.Fatal("POST retry changed queue", err)
	}
	q, err = s.ChangeAIQueue("owner", "s", q.Revision, func(q *AIQueue) error { q.Tasks[0].Text = "edited"; q.Tasks[0].Status = "canceled"; return nil })
	if err != nil {
		t.Fatal(err)
	}
	q, err = s.EnqueueAIPrompt("owner", "s", original, false)
	if err != nil || q.Tasks[0].Text != "edited" || q.Tasks[0].Status != "canceled" {
		t.Fatal("retry resurrected/overwrote task", q, err)
	}
	different := original
	different.Text = "different"
	if _, err = s.EnqueueAIPrompt("owner", "s", different, false); !errors.Is(err, ErrAIQueueConflict) {
		t.Fatal("id collision accepted", err)
	}
	for i := 0; i < 65; i++ {
		task := queueTask(fmt.Sprintf("history-%03d", i))
		q, err = s.EnqueueAIPrompt("owner", "s", task, false)
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.ChangeAIQueue("owner", "s", -1, func(q *AIQueue) error {
			for i := range q.Tasks {
				if q.Tasks[i].Status == "queued" {
					q.Tasks[i].Status = "sent"
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.EnqueueAIPrompt("owner", "s", original, false); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = s.DB.QueryRow(`SELECT COUNT(*) FROM ai_prompt_tasks WHERE id=?`, original.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal("lost tombstone", count, err)
	}
}
func TestAIQueueConcurrentEnqueueAndOwnership(t *testing.T) {
	s := queueStoreFixture(t)
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.EnqueueAIPrompt("owner", "s", queueTask("same-task"), false)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	q, _ := s.AIQueue("owner", "s")
	if len(q.Tasks) != 1 {
		t.Fatal("duplicate", q)
	}
	other, _ := s.AIQueue("other", "s")
	if len(other.Tasks) != 0 {
		t.Fatal("cross-user read")
	}
	if _, err := s.ChangeAIQueue("owner", "s", q.Revision-1, func(*AIQueue) error { return nil }); !errors.Is(err, ErrAIQueueConflict) {
		t.Fatal("stale mutation accepted")
	}
	for i := 0; i < 9; i++ {
		if _, err := s.EnqueueAIPrompt("owner", "s", queueTask(fmt.Sprint("task-", i)), false); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.EnqueueAIPrompt("owner", "s", queueTask("eleventh-task"), false); err == nil {
		t.Fatal("queue limit ignored")
	}
}
func TestAIQueueRestartRecoveryAndPausedImport(t *testing.T) {
	s := queueStoreFixture(t)
	if _, err := s.EnqueueAIPrompt("owner", "paused", queueTask("legacy-task"), true); err != nil {
		t.Fatal(err)
	}
	q, err := s.EnqueueAIPrompt("owner", "active", queueTask("new-task"), false)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.ChangeAIQueue("owner", "active", q.Revision, func(q *AIQueue) error { q.Tasks[0].Status = "dispatching"; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if err = s.RecoverAIQueues(); err != nil {
		t.Fatal(err)
	}
	recovered, _ := s.AIQueue("owner", "active")
	if !recovered.Paused || recovered.Tasks[0].Status != "unknown" {
		t.Fatal("uncertain task retried", recovered)
	}
	due, err := s.DueAIQueues(time.Now().UnixMilli())
	if err != nil || len(due) != 0 {
		t.Fatal("paused queue eligible", due, err)
	}
}

func TestAIQueuePersistsAcrossDatabaseReopen(t *testing.T) {
	name := filepath.Join(t.TempDir(), "persist.db")
	s, err := Open(name)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.CreateUser("owner", "owner", "hash", "user"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.EnqueueAIPrompt("owner", "session", queueTask("persistent-task"), false); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = s.RecoverAIQueues(); err != nil {
		t.Fatal(err)
	}
	q, err := s.AIQueue("owner", "session")
	if err != nil || len(q.Tasks) != 1 || q.Tasks[0].Status != "queued" || q.Paused {
		t.Fatal(q, err)
	}
}
