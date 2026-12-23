package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// maxBodyBytes bounds request bodies.
const maxBodyBytes = 4 << 20 // 4 MiB

// decodeJSON strictly decodes a JSON request body into v.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	if ct := r.Header.Get("Content-Type"); ct != "" && !isJSON(ct) {
		return errBadRequest("content type must be application/json")
	}
	body := http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			return errBadRequest("request body is required")
		}
		return errBadRequest("invalid JSON: " + err.Error())
	}
	return nil
}

func isJSON(ct string) bool {
	// application/json, optionally with ; charset=utf-8
	const prefix = "application/json"
	return len(ct) >= len(prefix) && ct[:len(prefix)] == prefix
}

// apiError carries an HTTP status and a machine code.
type apiError struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
	// Usage is what a failed compaction used, if anything.
	Usage *runtime.CompactUsage `json:"usage,omitempty"`
}

func (e *apiError) Error() string { return e.Message }

func errBadRequest(msg string) *apiError {
	return &apiError{Status: http.StatusBadRequest, Code: "invalid_request", Message: msg}
}

func errNotFound(what string) *apiError {
	return &apiError{Status: http.StatusNotFound, Code: "not_found", Message: what + " not found"}
}

func errConflict(msg string) *apiError {
	return &apiError{Status: http.StatusConflict, Code: "conflict", Message: msg}
}

func errUnprocessable(msg string) *apiError {
	return &apiError{Status: http.StatusUnprocessableEntity, Code: "unprocessable", Message: msg}
}

// respondError maps an error to the wire format.
func respondError(w http.ResponseWriter, r *http.Request, err error) {
	reqID := middleware.GetReqID(r.Context())
	var ae *apiError
	switch {
	case errors.As(err, &ae):
		body := errorBody(ae.Code, ae.Message, reqID)
		if ae.Usage != nil {
			body["error"].(map[string]any)["usage"] = ae.Usage
		}
		writeJSON(w, ae.Status, body)
	case errors.Is(err, store.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorBody("not_found", err.Error(), reqID))
	case errors.Is(err, store.ErrConflict):
		writeJSON(w, http.StatusConflict, errorBody("conflict", err.Error(), reqID))
	case errors.Is(err, core.ErrInvalidTransition):
		writeJSON(w, http.StatusConflict, errorBody("invalid_transition", err.Error(), reqID))
	case errors.Is(err, store.ErrDuplicateIDemKey):
		writeJSON(w, http.StatusConflict, errorBody("duplicate", err.Error(), reqID))
	default:
		writeJSON(w, http.StatusInternalServerError, errorBody("internal", err.Error(), reqID))
	}
}

// pathID returns a URL path parameter.
func pathID(r *http.Request, name string) string { return chi.URLParam(r, name) }

// queryInt parses an integer query parameter: def when absent, and a 400 that
// names the parameter for junk, a negative value or one above max.
func queryInt(r *http.Request, name string, def, max int) (int, error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, errBadRequest(`parameter "` + name + `": must be an integer`)
	}
	if n < 0 {
		return 0, errBadRequest(`parameter "` + name + `": must not be negative`)
	}
	if n > max {
		return 0, errBadRequest(fmt.Sprintf(`parameter "%s": must be at most %d`, name, max))
	}
	return n, nil
}

// queryInt64 is queryInt for 64-bit values (event sequence numbers).
func queryInt64(r *http.Request, name string, def, max int64) (int64, error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def, nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0, errBadRequest(`parameter "` + name + `": must be an integer`)
	}
	if n < 0 {
		return 0, errBadRequest(`parameter "` + name + `": must not be negative`)
	}
	if n > max {
		return 0, errBadRequest(fmt.Sprintf(`parameter "%s": must be at most %d`, name, max))
	}
	return n, nil
}

// queryBool parses a boolean query parameter: def when absent, true or false
// otherwise.
func queryBool(r *http.Request, name string, def bool) (bool, error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def, nil
	}
	switch v {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, errBadRequest(`parameter "` + name + `": must be true or false`)
}

// queryString returns a string query parameter.
func queryString(r *http.Request, name string) string { return r.URL.Query().Get(name) }

// labelQuery parses repeated ?label=k=v values into a map. A later value for
// the same key wins.
func labelQuery(r *http.Request) (map[string]string, error) {
	vals := r.URL.Query()["label"]
	if len(vals) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(vals))
	for _, v := range vals {
		k, val, ok := strings.Cut(v, "=")
		if !ok || k == "" {
			return nil, errBadRequest(`parameter "label": must be k=v`)
		}
		out[k] = val
	}
	return out, nil
}

// slimObject renders v as a JSON object without the named fields, so a slim
// list truly omits them instead of sending zero values.
func slimObject(v any, drop ...string) (map[string]any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	for _, k := range drop {
		delete(m, k)
	}
	return m, nil
}

// reqID returns the request id or empty.
func reqID(r *http.Request) string { return middleware.GetReqID(r.Context()) }

// idempotencyKey returns the Idempotency-Key header.
func idempotencyKey(r *http.Request) string { return r.Header.Get("Idempotency-Key") }

// list responds with a single-key object such as {"agents": [...]}.
func list(w http.ResponseWriter, key string, items any) {
	writeJSON(w, http.StatusOK, map[string]any{key: items})
}
