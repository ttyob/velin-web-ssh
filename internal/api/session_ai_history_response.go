package api

import (
	"net/http"
	"path/filepath"
	"strings"
)

// Window metadata describes the covered source range, not the client's complete
// history. Dropping an old prefix from a bounded server cache is never a deletion.
func addAITranscriptWindow(response map[string]any, snapshot aiTranscriptSnapshot) {
	response["generation"] = snapshot.Generation
	response["windowStart"] = snapshot.WindowStart
	response["historyCursor"] = snapshot.Before
	response["hasMoreHistory"] = snapshot.HasMore
	response["catchingUp"] = snapshot.CatchingUp
}

func aiTranscriptReplaceScope(snapshot aiTranscriptSnapshot, generation string, sameRecord bool) string {
	if sameRecord && generation != "" && generation == snapshot.Generation && snapshot.WindowStart >= 0 {
		return "window"
	}
	return "all"
}

func writeAITranscriptHistoryPage(w http.ResponseWriter, r *http.Request, snapshot aiTranscriptSnapshot) {
	messages := snapshot.Messages
	if messages == nil {
		messages = []aiTranscriptMessage{}
	}
	response := map[string]any{
		"history": true, "record": filepath.Base(snapshot.Path),
		"count": len(messages), "messages": messages,
	}
	addAITranscriptWindow(response, snapshot)
	writeJSON(w, http.StatusOK, response)
}

func writeAIPendingStreamOrHistoryReset(w http.ResponseWriter, r *http.Request, cli, label, directory string) {
	if strings.TrimSpace(r.URL.Query().Get("before")) != "" {
		writeError(w, http.StatusConflict, "ai_history_reset", "当前 CLI 尚未提供原会话记录，请重新同步")
		return
	}
	writeAIPendingStream(w, cli, label, directory)
}

func aiHistorySourceMatches(r *http.Request, snapshot aiTranscriptSnapshot) bool {
	generation := strings.TrimSpace(r.URL.Query().Get("generation"))
	record := strings.TrimSpace(r.URL.Query().Get("record"))
	return (generation == "" || generation == snapshot.Generation) &&
		(record == "" || record == filepath.Base(snapshot.Path))
}
