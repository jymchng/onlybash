package client

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
)

// endless answers with a JSON list that never ends.
func endless(t *testing.T, piece string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		many := strings.Repeat(piece, 64<<10/len(piece)+1)
		if _, err := io.WriteString(w, `{"tasks":[`); err != nil {
			return
		}
		for r.Context().Err() == nil {
			if _, err := io.WriteString(w, many); err != nil {
				return
			}
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// A host that sends without end filled the memory of the daemon that reads it.
func TestEndlessAnswerOfAHost(t *testing.T) {
	for name, piece := range map[string]string{
		"objects": "{},",
		"values":  "null,",
		"text":    `{"id":"` + strings.Repeat("x", 60<<10) + `"},`,
	} {
		srv := endless(t, piece)
		c := New(srv.URL, WithAnswerLimit(FollowedHost))
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		_, err := c.ListTasks(t.Context(), nil)
		runtime.ReadMemStats(&after)
		var big *TooLargeError
		if !errors.As(err, &big) {
			t.Fatalf("%s: %v", name, err)
		}
		// All that was ever allocated, so what is held at once is less.
		if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; mb > 400 {
			t.Errorf("%s: %d MB allocated", name, mb)
		} else {
			t.Logf("%s: %d MB allocated: %v", name, mb, err)
		}
	}
}

func TestAnswerWithinTheLimit(t *testing.T) {
	// Brackets in a text are no objects, however the reads cut it.
	const text = `{"a":"{[,\\\"{{{","b":[1,2]}`
	c := New("http://127.0.0.1:1", WithAnswerLimit(AnswerLimit{Bytes: 100, Objects: 1, Values: 4}))
	got, err := io.ReadAll(c.answer(iotestOneByte{strings.NewReader(text)}))
	if err != nil || string(got) != text {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := io.ReadAll(c.answer(strings.NewReader(`[{},{}]`))); err == nil || !strings.Contains(err.Error(), "over 1 objects") {
		t.Errorf("two objects: %v", err)
	}
	here := New("http://127.0.0.1:1")
	if r := strings.NewReader(""); here.answer(r) != io.Reader(r) {
		t.Error("the server of this computer has a limit")
	}
	if _, ok := here.Rebase("/v1/remote/hosts/box").answer(strings.NewReader("")).(*boundedAnswer); !ok {
		t.Error("a host through the daemon has none")
	}
}

type iotestOneByte struct{ r io.Reader }

func (o iotestOneByte) Read(p []byte) (int, error) { return o.r.Read(p[:1]) }
