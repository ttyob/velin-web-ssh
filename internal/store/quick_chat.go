package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

type QuickChatImage struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	MIME string `json:"mime"`
}
type QuickChatMessage struct {
	ID          string           `json:"id"`
	Role        string           `json:"role"`
	Content     string           `json:"content"`
	Reasoning   string           `json:"reasoning"`
	Images      []QuickChatImage `json:"images"`
	Status      string           `json:"status"`
	TotalTokens int              `json:"totalTokens"`
}
type QuickChat struct {
	ID              string             `json:"id"`
	Title           string             `json:"title"`
	CreatedAt       string             `json:"createdAt"`
	UpdatedAt       string             `json:"updatedAt"`
	Revision        int64              `json:"revision"`
	Model           string             `json:"model"`
	ReasoningEffort string             `json:"reasoningEffort"`
	Messages        []QuickChatMessage `json:"messages"`
}

var ErrQuickChatConflict = errors.New("conversation changed; reload before sending")

type QuickChatSummary struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Model        string `json:"model"`
	Revision     int64  `json:"revision"`
	MessageCount int    `json:"messageCount"`
	CreatedAt    string `json:"createdAt"`
	UpdatedAt    string `json:"updatedAt"`
}

// The optional id preserves the existing Android single-chat API.
func (s *Store) QuickChat(userID string, ids ...string) (QuickChat, error) {
	id := ""
	if len(ids) > 0 {
		id = ids[0]
	}
	explicit := id != ""
	if !explicit {
		id = "legacy-" + userID
	}
	value := QuickChat{ID: id, Title: "新对话", Messages: []QuickChatMessage{}}
	var raw string
	var revision int64
	var title, created, updated string
	err := s.DB.QueryRow(`SELECT revision,title,created_at,updated_at,content_json FROM quick_chat_conversations WHERE user_id=? AND id=?`, userID, id).Scan(&revision, &title, &created, &updated, &raw)
	if errors.Is(err, sql.ErrNoRows) && !explicit {
		return value, nil
	}
	if err != nil {
		return value, err
	}
	err = json.Unmarshal([]byte(raw), &value)
	value.ID = id
	value.Title = title
	value.Revision = revision
	value.CreatedAt = created
	value.UpdatedAt = updated
	if value.Messages == nil {
		value.Messages = []QuickChatMessage{}
	}
	return value, err
}
func (s *Store) SaveQuickChat(userID string, value *QuickChat) error {
	if value.ID == "" {
		value.ID = "legacy-" + userID
	}
	if value.Title == "" {
		value.Title = "新对话"
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	created := value.CreatedAt
	if created == "" {
		created = now
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var result sql.Result
	if value.Revision == 0 {
		result, err = s.DB.Exec(`INSERT INTO quick_chat_conversations(id,user_id,title,revision,content_json,created_at,updated_at) VALUES(?,?,?,1,?,?,?) ON CONFLICT(id) DO NOTHING`, value.ID, userID, value.Title, string(raw), created, now)
	} else {
		result, err = s.DB.Exec(`UPDATE quick_chat_conversations SET revision=revision+1,title=?,content_json=?,updated_at=? WHERE user_id=? AND id=? AND revision=?`, value.Title, string(raw), now, userID, value.ID, value.Revision)
	}
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrQuickChatConflict
	}
	value.Revision++
	value.CreatedAt = created
	value.UpdatedAt = now
	return nil
}
func (s *Store) QuickChats(userID string) ([]QuickChatSummary, error) {
	rows, err := s.DB.Query(`SELECT id,title,revision,created_at,updated_at,coalesce(json_extract(content_json,'$.model'),''),coalesce(json_array_length(content_json,'$.messages'),0) FROM quick_chat_conversations WHERE user_id=? ORDER BY updated_at DESC,id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []QuickChatSummary{}
	for rows.Next() {
		var item QuickChatSummary
		if err = rows.Scan(&item.ID, &item.Title, &item.Revision, &item.CreatedAt, &item.UpdatedAt, &item.Model, &item.MessageCount); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}
func (s *Store) DeleteQuickChat(userID, id string, revision int64) error {
	result, err := s.DB.Exec(`DELETE FROM quick_chat_conversations WHERE user_id=? AND id=? AND revision=?`, userID, id, revision)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrQuickChatConflict
	}
	return nil
}
func (s *Store) AddQuickChatImage(userID string, image QuickChatImage, path string) error {
	_, err := s.DB.Exec(`INSERT INTO quick_chat_images(id,user_id,name,mime,path) VALUES(?,?,?,?,?)`, image.ID, userID, image.Name, image.MIME, path)
	return err
}
func (s *Store) QuickChatImage(userID, id string) (QuickChatImage, string, error) {
	image := QuickChatImage{ID: id}
	var path string
	err := s.DB.QueryRow(`SELECT name,mime,path FROM quick_chat_images WHERE user_id=? AND id=?`, userID, id).Scan(&image.Name, &image.MIME, &path)
	return image, path, err
}
