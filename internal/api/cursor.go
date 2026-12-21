package api

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jymchng/onlybash/internal/store"
)

// maxListLimit caps every list limit. A larger value is a 400 rather than a
// silent truncation.
const maxListLimit = 1000

// listQuery is the shared order and keyset cursor of a list request.
type listQuery struct {
	desc bool
	page *store.Page
}

// parseListQuery reads ?order=asc|desc and ?after=<cursor>. A cursor made
// under the other order is refused, because its comparison would skip or
// repeat rows.
func parseListQuery(r *http.Request) (listQuery, error) {
	var q listQuery
	switch order := r.URL.Query().Get("order"); order {
	case "", "asc":
	case "desc":
		q.desc = true
	default:
		return q, errBadRequest(`parameter "order": must be asc or desc`)
	}
	after := r.URL.Query().Get("after")
	if after == "" {
		return q, nil
	}
	page, desc, err := decodeCursor(after)
	if err != nil {
		return q, errBadRequest(`parameter "after": ` + err.Error())
	}
	if desc != q.desc {
		return q, errBadRequest(`parameter "after": the cursor belongs to order=` + orderName(desc))
	}
	q.page = page
	return q, nil
}

func orderName(desc bool) string {
	if desc {
		return "desc"
	}
	return "asc"
}

// cursorPayload is the cursor grammar: {t: created_at, i: id, o: "desc"}.
// o is omitted for the default ascending order, so a bare {t, i} cursor still
// decodes.
type cursorPayload struct {
	T string `json:"t"`
	I string `json:"i"`
	O string `json:"o,omitempty"`
}

// decodeCursor returns the keyset position and whether it was made under the
// descending order.
func decodeCursor(s string) (*store.Page, bool, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		// Accept a padded base64url cursor too.
		raw, err = base64.URLEncoding.DecodeString(s)
	}
	if err != nil {
		return nil, false, errors.New("must be a base64url cursor")
	}
	var c cursorPayload
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, false, errors.New("must be a base64url cursor")
	}
	at, err := time.Parse(time.RFC3339Nano, c.T)
	if err != nil || c.I == "" {
		return nil, false, errors.New("must be a base64url cursor")
	}
	return &store.Page{AfterCreatedAt: at, AfterID: c.I}, c.O == "desc", nil
}

func encodeCursor(at time.Time, id string, desc bool) string {
	c := cursorPayload{T: at.UTC().Format(time.RFC3339Nano), I: id}
	if desc {
		c.O = "desc"
	}
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

// nextCursor returns the cursor for the following page, or "" when the page
// is not full: a short page proves there is nothing more.
func nextCursor[T any](items []T, limit int, desc bool, key func(T) (time.Time, string)) string {
	if limit <= 0 || len(items) < limit {
		return ""
	}
	at, id := key(items[len(items)-1])
	return encodeCursor(at, id, desc)
}

// listPage writes {"<key>": items} and, when the page is full, next_cursor.
func listPage(w http.ResponseWriter, key string, items any, next string) {
	body := map[string]any{key: items}
	if next != "" {
		body["next_cursor"] = next
	}
	writeJSON(w, http.StatusOK, body)
}
