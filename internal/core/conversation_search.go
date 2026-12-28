package core

// Problems of a conversation that could not be searched.
const (
	SearchUnreadable = "unreadable" // its transcript is damaged or cannot be read
	SearchMissing    = "missing"    // this server has no transcript of it
)

// SearchLine is one line of the answer to POST /v1/sessions/search
// (PRD-077): a match, a problem, the progress, or the end.
type SearchLine struct {
	SessionID string `json:"session_id,omitempty"`
	Role      string `json:"role,omitempty"`
	Text      string `json:"text,omitempty"`
	Problem   string `json:"problem,omitempty"`
	Searched  int    `json:"searched,omitempty"`
	Bytes     int64  `json:"bytes,omitempty"`
	Done      bool   `json:"done,omitempty"`
}

// SessionDetails is what a list of conversations shows beside a title (POST
// /v1/sessions/details).
type SessionDetails struct {
	SessionID  string `json:"session_id"`
	Title      string `json:"title,omitempty"`
	TitleAuto  bool   `json:"title_auto,omitempty"`
	Branch     string `json:"branch,omitempty"`
	Background bool   `json:"background,omitempty"`
	Bytes      int64  `json:"bytes,omitempty"` // of its transcript
}
