package webui

import (
	"net/http"
	"strings"
)

// everyday answers what a day of use needs: the search.
func (s *standIn) everyday(w http.ResponseWriter, route, _ string, body obj) bool {
	switch route {
	case "POST /web/search":
		s.search(w, strings.ToLower(body["query"].(string)))
	default:
		return false
	}
	return true
}

// older is a conversation that the list does not have.
var older = obj{"session_id": "ses_older", "title": "Ports of the test servers", "folder": "tools", "at": "2026-06-02T10:00:00Z"}

func (s *standIn) search(w http.ResponseWriter, words string) {
	found := []obj{}
	for _, x := range append(s.sessions[:len(s.sessions):len(s.sessions)], older) {
		id := x["session_id"].(string)
		f := obj{"session_id": id, "title": x["title"], "folder": "projects", "at": x["updated_at"]}
		if id == "ses_older" {
			f = older
		}
		if !strings.Contains(strings.ToLower(x["title"].(string)), words) {
			for _, e := range s.entries[id] {
				text, _ := e["content"].(string)
				for line := range strings.Lines(text) {
					if f["text"] == nil && e["role"] != "tool" && strings.Contains(strings.ToLower(line), words) {
						f["role"], f["text"] = e["role"], line
					}
				}
			}
			if f["text"] == nil {
				continue
			}
		}
		if len(found) < 50 {
			found = append(found, f)
		}
	}
	out := obj{"found": found, "searched": len(s.sessions) + 1}
	if words == "client" {
		out["more"], out["unread"] = true, 1
	}
	reply(w, http.StatusOK, out)
}
