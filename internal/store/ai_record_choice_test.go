package store

import "testing"

func TestAIRecordChoicesAreScopedToOwnerAndTerminal(t *testing.T) {
	s := queueStoreFixture(t)
	for _, id := range []string{"terminal-a", "terminal-b"} {
		if err := s.SaveTerminal(TerminalSession{ID: id, UserID: "owner", Name: id, Status: "attached"}); err != nil {
			t.Fatal(err)
		}
	}
	a, b := AIRecordChoice{Process: "boot|11:100", Path: "record-a"}, AIRecordChoice{Process: "boot|22:200", Path: "record-b"}
	if err := s.SaveAIRecordChoice("owner", "terminal-a", a); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveAIRecordChoice("owner", "terminal-b", b); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveAIRecordChoice("other", "terminal-a", b); err != nil {
		t.Fatal(err)
	}
	got, err := s.AIRecordChoice("owner", "terminal-a")
	if err != nil || got != a {
		t.Fatalf("owner choice changed: %#v %v", got, err)
	}
	got, err = s.AIRecordChoice("owner", "terminal-b")
	if err != nil || got != b {
		t.Fatalf("terminal choices collided: %#v %v", got, err)
	}
	got, err = s.AIRecordChoice("other", "terminal-a")
	if err != nil || got.Path != "" {
		t.Fatalf("choice crossed users: %#v %v", got, err)
	}
}
