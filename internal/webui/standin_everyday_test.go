package webui

import (
	"net/http"
	"strings"
)

// everyday answers what a day of use needs: the search, and about one
// conversation.
func (s *standIn) everyday(w http.ResponseWriter, route, id string, body obj) bool {
	switch route {
	case "POST /web/search":
		s.search(w, strings.ToLower(body["query"].(string)))
	case "GET /web/sessions/ID/about":
		o := s.find(s.sessions, "session_id", id)
		if o == nil {
			s.fail(w, 404, "not_found", "There is no such conversation.")
			return true
		}
		out := obj{"title": o["title"], "model": o["model"], "provider": "standin", "models": []string{"standin-1", "standin-1-large", hostile}, "efforts": []string{"low", "medium", "high", "xhigh", "max"}, "effort": "high",
			"cost": obj{"turns": 12, "tokens": 1204311, "usd": 1.834, "unpriced": 311}}
		if id == "ses_hostile" {
			out["cannot_send"], out["cost"] = "This conversation runs without permission checks.", obj{"turns": 1, "tokens": 90}
		}
		reply(w, 200, out)
	case "POST /web/sessions/ID/title":
		s.find(s.sessions, "session_id", id)["title"] = body["title"]
		reply(w, 200, obj{"title": body["title"]})
	case "POST /web/sessions/ID/model":
		if body["model"] == "standin-1-large" && body["confirmed"] != true {
			s.fail(w, 409, "confirm_required", "A hook asks: use the large one?")
			return true
		}
		s.find(s.sessions, "session_id", id)["model"] = body["model"]
		reply(w, 200, obj{"model": body["model"], "messages": []string{"The hook has seen it."}})
	case "GET /web/sessions/ID/plan":
		out := obj{"todos": []obj{}}
		if id == "ses_done" {
			out = obj{"plan": "# Notes\n\n1. Read `docs/changes.md`\n2. " + hostile, "answer": "approved", "todos": []obj{
				{"content": "Read what changed", "status": "completed"}, {"content": "Ask about " + hostile, "status": "pending", "owner": "scout"}}}
		}
		reply(w, 200, out)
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
