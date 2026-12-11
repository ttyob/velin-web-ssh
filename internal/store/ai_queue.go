package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

var ErrAIQueueConflict = errors.New("队列已变化或任务正在投递，请刷新后重试")

type AIPromptAttachment struct {
	RemotePath string `json:"remotePath"`
	Label      string `json:"label"`
	IsImage    bool   `json:"isImage"`
}
type AIPromptTask struct {
	ID          string               `json:"id"`
	Text        string               `json:"text"`
	Attachments []AIPromptAttachment `json:"attachments"`
	CLI         string               `json:"cli"`
	Directory   string               `json:"directory"`
	Record      string               `json:"record"`
	Status      string               `json:"status"`
	Error       string               `json:"error"`
	CreatedAt   int64                `json:"createdAt"`
	UpdatedAt   int64                `json:"updatedAt"`
}

func (t AIPromptTask) Pending() bool {
	return t.Status == "queued" || t.Status == "dispatching" || t.Status == "failed" || t.Status == "unknown"
}

type AIQueue struct {
	UserID           string         `json:"-"`
	SessionID        string         `json:"sessionID"`
	Revision         int64          `json:"revision"`
	Paused           bool           `json:"paused"`
	Message          string         `json:"message"`
	Tasks            []AIPromptTask `json:"tasks"`
	WaitingSignature string         `json:"-"`
	WaitingSince     int64          `json:"-"`
}

// Queue metadata is separate from task tombstones. Idempotency survives history
// pagination, edits, deletion and process restarts.
func (s *Store) initAIQueue() error {
	_, err := s.DB.Exec(`CREATE TABLE IF NOT EXISTS ai_prompt_queues (
 user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE, session_id TEXT NOT NULL,
 revision INTEGER NOT NULL DEFAULT 0, paused INTEGER NOT NULL DEFAULT 0, message TEXT NOT NULL DEFAULT '',
 waiting_signature TEXT NOT NULL DEFAULT '',waiting_since INTEGER NOT NULL DEFAULT 0,next_at INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(user_id,session_id));
 CREATE TABLE IF NOT EXISTS ai_prompt_tasks (
 user_id TEXT NOT NULL,session_id TEXT NOT NULL,id TEXT NOT NULL,body TEXT NOT NULL,fingerprint TEXT NOT NULL,
 status TEXT NOT NULL,position INTEGER NOT NULL,created_at INTEGER NOT NULL,
 PRIMARY KEY(user_id,session_id,id),FOREIGN KEY(user_id,session_id) REFERENCES ai_prompt_queues(user_id,session_id) ON DELETE CASCADE);
 CREATE INDEX IF NOT EXISTS idx_ai_prompt_pending ON ai_prompt_tasks(user_id,session_id,status,position);`)
	return err
}

type aiQueueDB interface {
	QueryRow(string, ...any) *sql.Row
	Query(string, ...any) (*sql.Rows, error)
}

func readAIQueue(db aiQueueDB, user, session string) (AIQueue, error) {
	q := AIQueue{UserID: user, SessionID: session, Tasks: []AIPromptTask{}}
	err := db.QueryRow(`SELECT revision,paused,message,waiting_signature,waiting_since FROM ai_prompt_queues WHERE user_id=? AND session_id=?`, user, session).Scan(&q.Revision, &q.Paused, &q.Message, &q.WaitingSignature, &q.WaitingSince)
	if errors.Is(err, sql.ErrNoRows) {
		return q, nil
	}
	if err != nil {
		return q, err
	}
	rows, err := db.Query(`SELECT body FROM ai_prompt_tasks WHERE user_id=? AND session_id=? ORDER BY CASE WHEN status IN ('queued','dispatching','failed','unknown') THEN 0 ELSE 1 END,CASE WHEN status IN ('queued','dispatching','failed','unknown') THEN position ELSE -created_at END LIMIT 60`, user, session)
	if err != nil {
		return q, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		var t AIPromptTask
		if err = rows.Scan(&raw); err != nil {
			return q, err
		}
		if err = json.Unmarshal([]byte(raw), &t); err != nil {
			return q, err
		}
		q.Tasks = append(q.Tasks, t)
	}
	return q, rows.Err()
}
func (s *Store) AIQueue(user, session string) (AIQueue, error) {
	return readAIQueue(s.DB, user, session)
}
func (s *Store) changeAIQueue(user, session string, fn func(*AIQueue, *sql.Tx) error) (AIQueue, error) {
	tx, err := s.DB.BeginTx(context.Background(), nil)
	if err != nil {
		return AIQueue{}, err
	}
	defer tx.Rollback()
	q, err := readAIQueue(tx, user, session)
	if err != nil {
		return q, err
	}
	if _, err = tx.Exec(`INSERT OR IGNORE INTO ai_prompt_queues(user_id,session_id) VALUES(?,?)`, user, session); err != nil {
		return q, err
	}
	before, _ := json.Marshal(q)
	previousSignature, previousSince := q.WaitingSignature, q.WaitingSince
	if err = fn(&q, tx); err != nil {
		return q, err
	}
	after, _ := json.Marshal(q)
	if bytes.Equal(before, after) && previousSignature == q.WaitingSignature && previousSince == q.WaitingSince {
		return q, nil
	}
	q.Revision++
	if _, err = tx.Exec(`UPDATE ai_prompt_queues SET revision=?,paused=?,message=?,waiting_signature=?,waiting_since=? WHERE user_id=? AND session_id=?`, q.Revision, q.Paused, q.Message, q.WaitingSignature, q.WaitingSince, user, session); err != nil {
		return q, err
	}
	for i, t := range q.Tasks {
		raw, e := json.Marshal(t)
		if e != nil {
			return q, e
		}
		// New task fingerprints are inserted by EnqueueAIPrompt; mutations never
		// replace them, so retrying the original POST cannot undo later edits.
		if _, err = tx.Exec(`UPDATE ai_prompt_tasks SET body=?,status=?,position=? WHERE user_id=? AND session_id=? AND id=?`, string(raw), t.Status, i, user, session, t.ID); err != nil {
			return q, err
		}
	}
	return q, tx.Commit()
}
func (s *Store) EnqueueAIPrompt(user, session string, t AIPromptTask, paused bool) (AIQueue, error) {
	if t.Attachments == nil {
		t.Attachments = []AIPromptAttachment{}
	}
	t.Status = "queued"
	t.Error = ""
	t.CreatedAt = 0
	t.UpdatedAt = 0
	raw, _ := json.Marshal(t)
	sum := sha256.Sum256(raw)
	fingerprint := hex.EncodeToString(sum[:])
	return s.changeAIQueue(user, session, func(q *AIQueue, tx *sql.Tx) error {
		var old string
		err := tx.QueryRow(`SELECT fingerprint FROM ai_prompt_tasks WHERE user_id=? AND session_id=? AND id=?`, user, session, t.ID).Scan(&old)
		if err == nil {
			if old != fingerprint {
				return fmt.Errorf("%w：任务 ID 已用于不同内容", ErrAIQueueConflict)
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		pending := 0
		for _, v := range q.Tasks {
			if v.Pending() {
				pending++
			}
		}
		if pending >= 10 {
			return errors.New("每个会话最多排队 10 条任务")
		}
		var userPending int
		if err = tx.QueryRow(`SELECT COUNT(*) FROM ai_prompt_tasks WHERE user_id=? AND status IN ('queued','dispatching','failed','unknown')`, user).Scan(&userPending); err != nil {
			return err
		}
		if userPending >= 100 {
			return errors.New("待处理任务过多，请先处理已有队列")
		}
		t.CreatedAt = time.Now().UnixMilli()
		t.UpdatedAt = t.CreatedAt
		if t.Attachments == nil {
			t.Attachments = []AIPromptAttachment{}
		}
		raw, _ = json.Marshal(t)
		if _, err = tx.Exec(`INSERT INTO ai_prompt_tasks(user_id,session_id,id,body,fingerprint,status,position,created_at) VALUES(?,?,?,?,?,'queued',?,?)`, user, session, t.ID, string(raw), fingerprint, pending, t.CreatedAt); err != nil {
			return err
		}
		// Pending tasks must stay ahead of history in both the UI and worker.
		index := 0
		for index < len(q.Tasks) && q.Tasks[index].Pending() {
			index++
		}
		q.Tasks = append(q.Tasks[:index], append([]AIPromptTask{t}, q.Tasks[index:]...)...)
		if paused {
			q.Paused = true
			q.Message = "旧本地任务已迁移，请确认后继续队列"
		}
		return nil
	})
}
func (s *Store) ChangeAIQueue(user, session string, revision int64, fn func(*AIQueue) error) (AIQueue, error) {
	return s.changeAIQueue(user, session, func(q *AIQueue, _ *sql.Tx) error {
		if revision >= 0 && revision != q.Revision {
			return ErrAIQueueConflict
		}
		return fn(q)
	})
}
func (s *Store) DueAIQueues(now int64) ([]AIQueue, error) {
	rows, err := s.DB.Query(`SELECT q.user_id,q.session_id FROM ai_prompt_queues q WHERE q.paused=0 AND q.next_at<=? AND EXISTS(SELECT 1 FROM ai_prompt_tasks t WHERE t.user_id=q.user_id AND t.session_id=q.session_id AND t.status IN ('queued','dispatching')) ORDER BY q.next_at LIMIT 16`, now)
	if err != nil {
		return nil, err
	}
	var keys [][2]string
	for rows.Next() {
		var k [2]string
		if err = rows.Scan(&k[0], &k[1]); err != nil {
			rows.Close()
			return nil, err
		}
		keys = append(keys, k)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	out := make([]AIQueue, 0, len(keys))
	for _, k := range keys {
		q, e := s.AIQueue(k[0], k[1])
		if e != nil {
			return nil, e
		}
		out = append(out, q)
	}
	return out, nil
}
func (s *Store) ScheduleAIQueue(user, session string, next int64) error {
	_, err := s.DB.Exec(`UPDATE ai_prompt_queues SET next_at=? WHERE user_id=? AND session_id=?`, next, user, session)
	return err
}
func (s *Store) RecoverAIQueues() error {
	// A process could have died after writing but before persisting 'sent'. Such
	// tasks are never retried automatically: exactly-once PTY delivery is impossible.
	rows, err := s.DB.Query(`SELECT user_id,session_id FROM ai_prompt_tasks WHERE status='dispatching' GROUP BY user_id,session_id`)
	if err != nil {
		return err
	}
	var keys [][2]string
	for rows.Next() {
		var k [2]string
		if err = rows.Scan(&k[0], &k[1]); err != nil {
			rows.Close()
			return err
		}
		keys = append(keys, k)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, k := range keys {
		_, err = s.ChangeAIQueue(k[0], k[1], -1, func(q *AIQueue) error {
			q.Paused = true
			q.Message = "服务重启前有任务投递结果未确认，请核对终端后处理"
			for i := range q.Tasks {
				if q.Tasks[i].Status == "dispatching" {
					q.Tasks[i].Status = "unknown"
					q.Tasks[i].Error = q.Message
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
