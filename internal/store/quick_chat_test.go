package store

import (
	"database/sql"
	"errors"
	"testing"
)

func TestQuickChatRevisionAndOwnership(t *testing.T) {
	s := testStore(t)
	for _, id := range []string{"alice", "bob"} {
		if err := s.CreateUser(id, id, "hash", "user"); err != nil {
			t.Fatal(err)
		}
	}
	chat, err := s.QuickChat("alice")
	if err != nil || chat.Revision != 0 || chat.Messages == nil {
		t.Fatalf("initial: %+v %v", chat, err)
	}
	chat.Messages = append(chat.Messages, QuickChatMessage{ID: "m", Role: "user", Content: "hello"})
	stale := chat
	if err := s.SaveQuickChat("alice", &chat); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveQuickChat("alice", &stale); !errors.Is(err, ErrQuickChatConflict) {
		t.Fatalf("stale insert: %v", err)
	}
	stale = chat
	chat.Messages[0].Content = "updated"
	if err := s.SaveQuickChat("alice", &chat); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveQuickChat("alice", &stale); !errors.Is(err, ErrQuickChatConflict) {
		t.Fatalf("stale update: %v", err)
	}
	got, err := s.QuickChat("alice")
	if err != nil || got.Revision != 2 || got.Messages[0].Content != "updated" {
		t.Fatalf("read: %+v %v", got, err)
	}
	other, err := s.QuickChat("bob")
	if err != nil || len(other.Messages) != 0 {
		t.Fatalf("leaked conversation: %+v %v", other, err)
	}
	if err := s.AddQuickChatImage("alice", QuickChatImage{ID: "img", Name: "photo", MIME: "image/png"}, "clipboard/file.png"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.QuickChatImage("bob", "img"); err == nil {
		t.Fatal("leaked image")
	}
}

func TestQuickChatMultipleConversationsAndDeletion(t *testing.T) {
	s := testStore(t)
	for _, id := range []string{"alice", "bob"} {
		if err := s.CreateUser(id, id, "hash", "user"); err != nil {
			t.Fatal(err)
		}
	}
	a := QuickChat{ID: "a", Title: "会话一", Messages: []QuickChatMessage{{ID: "a1", Role: "user", Content: "private a"}}}
	b := QuickChat{ID: "b", Title: "会话二", Messages: []QuickChatMessage{{ID: "b1", Role: "user", Content: "private b"}}}
	if err := s.SaveQuickChat("alice", &a); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveQuickChat("alice", &b); err != nil {
		t.Fatal(err)
	}
	got, err := s.QuickChat("alice", "a")
	if err != nil || got.Messages[0].Content != "private a" {
		t.Fatalf("a: %+v %v", got, err)
	}
	if _, err := s.QuickChat("bob", "a"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("foreign conversation: %v", err)
	}
	list, err := s.QuickChats("alice")
	if err != nil || len(list) != 2 || list[0].ID != "b" || list[0].MessageCount != 1 {
		t.Fatalf("list: %+v %v", list, err)
	}
	other, err := s.QuickChats("bob")
	if err != nil || len(other) != 0 {
		t.Fatalf("foreign list: %+v %v", other, err)
	}
	if err := s.DeleteQuickChat("alice", "a", 0); !errors.Is(err, ErrQuickChatConflict) {
		t.Fatal("stale delete accepted")
	}
	if err := s.DeleteQuickChat("bob", "a", a.Revision); !errors.Is(err, ErrQuickChatConflict) {
		t.Fatal("foreign delete accepted")
	}
	if err := s.DeleteQuickChat("alice", "a", a.Revision); err != nil {
		t.Fatal(err)
	}
	got, err = s.QuickChat("alice", "b")
	if err != nil || got.Messages[0].Content != "private b" {
		t.Fatalf("other chat changed: %+v %v", got, err)
	}
}

func TestQuickChatLegacyMigrationRunsOnce(t *testing.T) {
	s := testStore(t)
	if err := s.CreateUser("alice", "alice", "hash", "user"); err != nil {
		t.Fatal(err)
	}
	raw := `{"revision":7,"model":"old-model","messages":[{"id":"old","role":"user","content":"历史消息"}]}`
	if _, err := s.DB.Exec(`INSERT INTO quick_chats(user_id,revision,content_json) VALUES(?,?,?)`, "alice", 7, raw); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`DELETE FROM system_settings WHERE key='quick_chat_multi_migrated'`); err != nil {
		t.Fatal(err)
	}
	if err := s.migrate(); err != nil {
		t.Fatal(err)
	}
	chat, err := s.QuickChat("alice", "legacy-alice")
	if err != nil || chat.Revision != 7 || chat.Model != "old-model" || len(chat.Messages) != 1 || chat.Messages[0].Content != "历史消息" {
		t.Fatalf("migration: %+v %v", chat, err)
	}
	if err := s.DeleteQuickChat("alice", chat.ID, chat.Revision); err != nil {
		t.Fatal(err)
	}
	if err := s.migrate(); err != nil {
		t.Fatal(err)
	}
	list, err := s.QuickChats("alice")
	if err != nil || len(list) != 0 {
		t.Fatalf("deleted legacy chat resurrected: %+v %v", list, err)
	}
}
