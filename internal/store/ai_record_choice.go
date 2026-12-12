package store

import "database/sql"

// AIRecordChoice is a user's display-only choice for one terminal process.
// It never changes the CLI process or redirects terminal input.
type AIRecordChoice struct {
	Process string
	Path    string
}

func (s *Store) initAIRecordChoices() error {
	_, err := s.DB.Exec(`CREATE TABLE IF NOT EXISTS ai_record_choices (
 user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 session_id TEXT NOT NULL REFERENCES terminal_sessions(id) ON DELETE CASCADE,
 process TEXT NOT NULL, path TEXT NOT NULL,
 PRIMARY KEY(user_id,session_id));`)
	return err
}

func (s *Store) AIRecordChoice(user, session string) (AIRecordChoice, error) {
	var choice AIRecordChoice
	err := s.DB.QueryRow(`SELECT process,path FROM ai_record_choices WHERE user_id=? AND session_id=?`, user, session).Scan(&choice.Process, &choice.Path)
	if err == sql.ErrNoRows {
		return choice, nil
	}
	return choice, err
}

func (s *Store) SaveAIRecordChoice(user, session string, choice AIRecordChoice) error {
	_, err := s.DB.Exec(`INSERT INTO ai_record_choices(user_id,session_id,process,path)
 SELECT user_id,id,?,? FROM terminal_sessions WHERE user_id=? AND id=?
 ON CONFLICT(user_id,session_id) DO UPDATE SET process=excluded.process,path=excluded.path`, choice.Process, choice.Path, user, session)
	return err
}
