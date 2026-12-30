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
		out := obj{"pinned": o["pinned"] == true, "archived": o["archived"] == true, "title": o["title"], "model": o["model"], "provider": "standin", "models": []string{"standin-1", "standin-1-large", hostile}, "efforts": []string{"low", "medium", "high", "xhigh", "max"}, "effort": "high", "most": obj{"standin-1-large": "xhigh"},
			"cost":    obj{"turns": 12, "tokens": 1204311, "usd": 1.834, "unpriced": 311},
			"context": obj{"tokens": 48200, "compacts": 155000, "window": 200000, "parts": []obj{{"name": "System prompt", "tokens": 4100}, {"name": "System tools", "tokens": 9700}, {"name": "Messages", "tokens": 34400}}}}
		if id == "ses_hostile" {
			out["cannot_send"], out["cost"] = "This conversation runs without permission checks.", obj{"turns": 1, "tokens": 90}
		}
		reply(w, 200, out)
	case "POST /web/sessions/ID/list":
		o := s.find(s.sessions, "session_id", id)
		for _, k := range []string{"pinned", "archived"} {
			if v, ok := body[k]; ok {
				o[k] = v
			}
		}
		reply(w, 200, obj{"pinned": o["pinned"] == true, "archived": o["archived"] == true})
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
	case "GET /web/sessions/ID/commands":
		reply(w, 200, obj{"commands": []obj{
			{"name": "/compact", "does": "Summarise the Conversation to Free Context", "hint": "[instructions]", "act": "compact"},
			{"name": "/permissions", "does": "Show the Permission Rules in Effect", "aliases": []string{"/allowed-tools"}, "act": "terminal"},
			{"name": "/clear", "does": "Start a New Conversation", "aliases": []string{"/reset", "/new"}, "act": "new"},
			{"name": "/context", "does": "Show What Fills the Context and What Would Help", "act": "about"},
			{"name": "/btw", "does": "Ask a Side Question Without Adding It to the Conversation", "hint": "[question]", "act": "btw"},
			{"name": "/recap", "does": "Recap Where This Conversation Stands", "act": "recap"},
			{"name": "/release", "does": "Writes the notes of a release " + hostile, "hint": "<version>", "act": "send"},
		}})
	case "POST /web/sessions/ID/compact":
		reply(w, 200, obj{"before": 48200, "after": 2100, "messages": []string{}})
	case "POST /web/sessions/ID/aside":
		if body["recap"] == true {
			reply(w, 200, obj{"answer": "The notes for 2.4 are written; the tag is missing."})
		} else {
			reply(w, 200, obj{"answer": "**Yes**, since 2.1. " + hostile})
		}
	case "POST /web/sessions/ID/files":
		files := []string{}
		for _, f := range []string{"internal/", "internal/upload.go", "internal/upload_test.go", "my notes.txt", "README.md", hostile} {
			if strings.Contains(strings.ToLower(f), strings.ToLower(body["query"].(string))) {
				files = append(files, f)
			}
		}
		reply(w, 200, obj{"files": files})
	case "GET /web/sessions/ID/plan":
		out := obj{"todos": []obj{}}
		if id == "ses_done" {
			out = obj{"plan": "# Notes\n\n1. Read `docs/changes.md`\n2. " + hostile, "answer": "approved", "todos": []obj{
				{"content": "Read what changed", "status": "completed"}, {"content": "Ask about " + hostile, "status": "pending", "owner": "scout"}}}
		}
		reply(w, 200, out)
	case "GET /web/sessions/ID/rewind":
		prompts := []obj{{"task_id": "tsk_ses_done", "text": "Write the release notes for 2.4.", "files": 1, "insertions": 3, "deletions": 1, "can_restore_files": true},
			{"task_id": "tsk_second", "text": "Now " + hostile, "files": 2, "insertions": 9, "deletions": 0, "can_restore_files": true},
			{"task_id": "tsk_third", "text": "And a third", "files": 0, "insertions": 0, "deletions": 0, "can_restore_files": false, "reason": "the snapshot is gone"}}
		if id != "ses_done" {
			prompts = []obj{}
		}
		reply(w, 200, obj{"prompts": prompts, "can_undo": true})
	case "POST /web/sessions/ID/rewind":
		out := obj{"scope": body["scope"], "conversation": "unchanged", "restored": []string{}, "deleted": []string{}, "kept": []obj{}, "failed": []obj{}}
		if body["scope"] != "files" && body["undo"] != true {
			out["conversation"] = "cut"
			if body["task_id"] == "tsk_ses_done" {
				out["conversation"] = "new_session"
			}
		}
		if body["scope"] != "conversation" {
			out["tree"], out["restored"], out["deleted"] = "tree-1", []string{"docs/changes.md"}, []string{"docs/" + hostile}
			out["kept"] = []obj{{"path": "README.md", "reason": "edited_since"}}
		}
		if body["dry_run"] != true {
			if body["confirmed"] != true || body["scope"] != "conversation" && body["tree"] != "tree-1" {
				s.fail(w, 409, "confirm_required", "Going back needs a second yes.")
				return true
			}
			if out["conversation"] == "cut" {
				out["input"] = "Now " + hostile
			}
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
