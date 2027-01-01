// Package web serves the browser UI (docs/web.md): the page, signing in, and a
// short list of what a browser may do. It stands between browsers and the
// daemon, whose control key it keeps to itself. What is not on the list is
// refused, also what the daemon learns to do later.
package web

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// Options are what a Server needs.
type Options struct {
	Reach   Reach
	TLS     *tls.Config // nil without its own certificate
	API     *client.Client
	Devices *Devices
	Page    http.Handler // the page and its files, at /
	Version string
	// Allowed says why the server may not run (the setting disableWebUI). It is
	// asked again while it runs. Optional.
	Allowed func() error
	// MayStart says why browsers may not begin conversations; without it they
	// may not. It is asked at each request.
	MayStart func() error
	// Commands are the terminal's, in the order of its menu.
	Commands []Command
}

// Server is the browser UI's server.
type Server struct {
	o          Options
	api        *client.Client
	cookie     string
	mux        *http.ServeMux
	streams    streams
	news       news
	sending    sending
	entered    entered
	pictures   pictures
	bad        *rate         // sign-ins with a wrong code, by address
	strange    *rate         // requests without a session, by address
	busy       *rate         // requests of a device
	begins     *rate         // conversations that a device began
	differs    chan struct{} // one reads changes at a time
	differWait time.Duration
	searches   chan struct{} // one searches at a time
	searchTime time.Duration
	lists      lists
	asides     chan struct{} // two are answered at a time
	every      time.Duration // watchEvery, when it was made
}

// requestTime bounds one request to the daemon.
const requestTime = 30 * time.Second

// New builds the server. o.Reach must have passed Check.
func New(o Options) *Server {
	_, port, _ := net.SplitHostPort(o.Reach.Addr)
	s := &Server{o: o, api: o.API, cookie: "onlybash_web_" + port, mux: http.NewServeMux(), every: watchEvery, differs: make(chan struct{}, 1), asides: make(chan struct{}, 2), differWait: 5 * time.Second,
		searches: make(chan struct{}, 1), searchTime: searchTime,
		bad: newRate(10), strange: newRate(120), busy: newRate(1200), begins: newRate(5)}
	s.begins.per = 10 * time.Minute
	s.pictures = pictures{kept: map[string]*picture{}, busy: map[string]bool{}, slots: make(chan struct{}, picturesAtOnce), life: pictureLife}
	s.news.first = make(chan struct{}, 1)
	s.routes()
	return s
}

type handler func(w http.ResponseWriter, r *http.Request) error

// routes is everything that a browser can do.
func (s *Server) routes() {
	s.mux.HandleFunc("POST /web/sign-in", s.signIn)

	s.handle("GET /web/me", nil, func(w http.ResponseWriter, r *http.Request) error {
		answer(w, http.StatusOK, map[string]any{"device": deviceOf(r).Name, "version": s.o.Version, "new_conversations": s.mayStart() == nil})
		return nil
	})
	s.handle("POST /web/sign-out", nil, s.signOut)
	s.handle("POST /web/sessions/{id}/send", nil, s.send)
	s.handle("GET /web/folders", nil, s.folders)
	s.handle("POST /web/conversations", nil, s.begin)
	s.handle("POST "+picturesPath, nil, s.addPicture)
	s.handle("GET /web/sessions/{id}/about", []string{"new"}, s.about)
	s.handle("POST /web/sessions/{id}/list", nil, s.arrange)
	s.handle("POST /web/sessions/{id}/title", nil, s.rename)
	s.handle("POST /web/sessions/{id}/model", nil, s.setModel)
	s.handle("GET /web/sessions/{id}/plan", nil, s.plan)
	s.handle("POST /web/sessions/{id}/files", nil, s.files)
	s.handle("GET /web/sessions/{id}/commands", []string{"new"}, s.commands)
	s.handleFor(compactWait, "POST /web/sessions/{id}/compact", nil, s.compact)
	s.handleFor(client.AsideWait+requestTime, "POST /web/sessions/{id}/aside", nil, s.aside)
	s.handle("GET /web/sessions/{id}/rewind", nil, s.rewindable)
	s.handle("POST /web/sessions/{id}/rewind", nil, s.rewind)
	s.handle("POST /web/search", nil, s.search)
	s.handle("GET /web/sessions/{id}/changes", []string{"path"}, s.changes)

	page := []string{"limit", "after", "order"}
	s.handle("GET /v1/sessions", page, s.sessions)
	s.handle("GET /v1/sessions/{id}", nil, s.session)
	s.handle("GET /v1/sessions/{id}/transcript", []string{"tail", "offset", "limit"}, s.transcript)
	s.handle("GET /v1/tasks", append(page, "session_id", "state", "roots", "latest_per_session"), s.tasks)
	s.handle("GET /v1/tasks/{id}", nil, s.task)
	s.handle("GET /v1/tasks/{id}/events/stream", []string{"after_seq"}, s.taskStream)
	s.handle("GET /v1/events/stream", []string{"session_id"}, s.notices)
	s.handle("GET /v1/approvals", []string{"state", "task_id", "session_id"}, s.approvals)

	s.handle("POST /v1/tasks/{id}/cancel", nil, s.cancel)
	s.handle("POST /v1/approvals/{id}/answer", nil, s.answer)
	s.handle("POST /v1/approvals/{id}/decision", nil, s.decide)
	s.handle("POST /v1/approvals/{id}/hold", nil, s.hold)

	refused := func(w http.ResponseWriter, _ *http.Request) error { return notAllowed() }
	s.handle("/v1/", nil, refused)
	s.handle("/web/", nil, refused)
}

type deviceKey struct{}

func deviceOf(r *http.Request) Device {
	d, _ := r.Context().Value(deviceKey{}).(Device)
	return d
}

// handle serves pattern to a browser that is signed in. params are the only
// ones that its query may have.
func (s *Server) handle(pattern string, params []string, h handler) {
	s.handleFor(requestTime, pattern, params, h)
}

// handleFor is handle for what can take longer than a request to the daemon
// may otherwise.
func (s *Server) handleFor(limit time.Duration, pattern string, params []string, h handler) {
	known := map[string]bool{}
	for _, p := range params {
		known[p] = true
	}
	stream := strings.HasSuffix(pattern, "/stream")
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		c, _ := r.Cookie(s.cookie)
		if c == nil {
			c = &http.Cookie{}
		}
		d, ok, err := s.o.Devices.find(c.Value, r.Header.Get(KeyHeader))
		if err != nil { // no 401: the page would throw its key away
			slog.Warn("web: who is signed in", "err", err)
			fail(w, refuse(http.StatusServiceUnavailable, "devices", "The list of signed-in browsers cannot be read now. Try again; onlybash doctor says more."))
			return
		}
		if !ok {
			if wait := s.strange.allow(address(r)); wait > 0 {
				fail(w, slowDown(wait))
				return
			}
			fail(w, refuse(http.StatusUnauthorized, "signed_out", "This browser is not signed in. For an address to sign in with: onlybash web link"))
			return
		}
		if wait := s.busy.allow(d.ID); wait > 0 {
			fail(w, slowDown(wait))
			return
		}
		if id := r.PathValue("id"); id != "" && !validID(id) {
			fail(w, refuse(http.StatusNotFound, "not_found", "There is nothing with this id."))
			return
		}
		for name, v := range r.URL.Query() {
			if !known[name] || len(v) != 1 || len(v[0]) > 1000 {
				fail(w, refuse(http.StatusBadRequest, "invalid_request", "The parameter "+strconv.Quote(name)+" cannot be used here."))
				return
			}
		}
		ctx := context.WithValue(r.Context(), deviceKey{}, d)
		if !stream {
			var cancel context.CancelFunc
			limit := limit
			if limit > requestTime {
				_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(limit + requestTime))
			}
			if r.URL.Path == picturesPath {
				limit += pictureTime
			}
			ctx, cancel = context.WithTimeout(ctx, limit)
			defer cancel()
		}
		if err := h(w, r.WithContext(ctx)); err != nil {
			fail(w, err)
		}
	})
}

// validID keeps an id from being anything else in a path of the daemon.
func validID(id string) bool {
	return id != "" && len(id) <= 200 && id != "." && id != ".." && !strings.ContainsFunc(id, func(r rune) bool {
		return (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && !strings.ContainsRune("-_:.", r)
	})
}

// address is where a request comes from, for the limits only. Behind a proxy
// that is the proxy: what it says of others could be anybody's words.
func address(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil {
		return network(ip)
	}
	return host
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctl := http.NewResponseController(w)
	_ = ctl.SetWriteDeadline(time.Now().Add(pictureTime + requestTime)) // a stream sets its own
	if r.ContentLength != 0 {                                           // a body that never ends holds nothing up
		_ = ctl.SetReadDeadline(time.Now().Add(requestTime))
	}
	h := w.Header()
	calls.SetHeader(h, "X-Content-Type-Options", "nosniff")
	calls.SetHeader(h, "X-Frame-Options", "DENY")
	calls.SetHeader(h, "Referrer-Policy", "no-referrer")
	calls.SetHeader(h, "Cross-Origin-Opener-Policy", "same-origin")
	calls.SetHeader(h, "Cross-Origin-Resource-Policy", "same-origin")
	// The page's own handler sets the policy of its files instead.
	calls.SetHeader(h, "Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	if p := s.o.Reach.guard(r); p != nil {
		fail(w, p)
		return
	}
	if !isAPI(r.URL.Path) {
		s.o.Page.ServeHTTP(w, r)
		return
	}
	s.mux.ServeHTTP(w, r)
}

// Serve answers on l until ctx ends, or the settings forbid it.
func (s *Server) Serve(ctx context.Context, l net.Listener) error {
	if t, ok := l.Addr().(*net.TCPAddr); s.o.Reach.Cert == nil && s.o.Reach.Proxy == "" && (!ok || !t.IP.IsLoopback()) {
		return errors.New("this address can be reached from other computers") // whatever the name said
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	defer s.pictures.drop(func(_ string, x *picture) bool { return !x.taken })
	srv := &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 16 << 10,
		TLSConfig: s.o.TLS, BaseContext: func(net.Listener) context.Context { return ctx },
		ErrorLog: slog.NewLogLogger(slog.Default().Handler(), slog.LevelDebug)}
	go s.news.follow(ctx, s.api)
	go s.watch(ctx, cancel)
	context.AfterFunc(ctx, func() {
		end, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		if srv.Shutdown(end) != nil {
			_ = srv.Close()
		}
	})
	l = limitConns(l, maxConns, s.o.Reach.Proxy == "")
	var err error
	if s.o.TLS != nil {
		err = srv.ServeTLS(l, "", "")
	} else {
		err = srv.Serve(l)
	}
	if why := context.Cause(ctx); why != nil && !errors.Is(why, context.Canceled) {
		return why
	}
	if ctx.Err() != nil || errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// watchEvery is how soon a sign-out or a changed setting ends what is open.
var watchEvery = time.Second

func (s *Server) watch(ctx context.Context, stop context.CancelCauseFunc) {
	t := time.NewTicker(s.every)
	defer t.Stop()
	for n := 0; ; n++ {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.streams.check(s.o.Devices.signedIn)
		s.pictures.check(s.o.Devices.signedIn)
		if s.o.Allowed != nil && n%10 == 0 {
			if err := s.o.Allowed(); err != nil {
				stop(err)
			}
		}
	}
}

func (s *Server) signIn(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code    string `json:"code"`
		Attempt string `json:"attempt"` // the page's own secret for this try
	}
	err := decode(w, r, &in)
	if err == nil {
		err = checkAttempt(in.Attempt)
	}
	if err == nil && (r.Header.Get(KeyHeader) == "" || r.URL.RawQuery != "") {
		err = refuse(http.StatusBadRequest, "invalid_request", "The header "+KeyHeader+" is missing.")
	}
	if err != nil {
		fail(w, err)
		return
	}
	d, cookie, key, err := s.entered.signIn(s.o.Devices, in.Code, in.Attempt, deviceName(r.UserAgent()))
	if errors.Is(err, errBadCode) {
		// A right code is never held up, so a flood keeps nobody out.
		if wait := s.bad.allow(address(r)); wait > 0 {
			fail(w, slowDown(wait))
			return
		}
		fail(w, refuse(http.StatusUnauthorized, "bad_code", "This address is not good any more: it works once, for five minutes. For a new one: onlybash web link"))
		return
	}
	if err != nil {
		slog.Warn("web: sign in", "err", err)
		fail(w, refuse(http.StatusInternalServerError, "internal", "Signing in did not work: "+err.Error()))
		return
	}
	http.SetCookie(w, s.newCookie(cookie, int(deviceLife/time.Second)))
	answer(w, http.StatusOK, map[string]string{"key": key, "device": d.Name})
}

func (s *Server) newCookie(value string, age int) *http.Cookie {
	return &http.Cookie{Name: s.cookie, Value: value, Path: "/", MaxAge: age, HttpOnly: true, Secure: s.o.Reach.secure(), SameSite: http.SameSiteStrictMode}
}

func (s *Server) signOut(w http.ResponseWriter, r *http.Request) error {
	if err := decode(w, r, &struct{}{}); err != nil {
		return err
	}
	if _, err := s.o.Devices.forget(deviceOf(r).ID); err != nil {
		slog.Warn("web: sign out", "err", err)
		return refuse(http.StatusInternalServerError, "internal", "This browser is still signed in: the list of signed-in browsers could not be changed.")
	}
	s.streams.check(s.o.Devices.signedIn)
	s.pictures.check(s.o.Devices.signedIn)
	http.SetCookie(w, s.newCookie("", -1))
	answer(w, http.StatusNoContent, nil)
	return nil
}

// deviceName is what a browser says it is, in our words: its own could say
// anything.
func deviceName(agent string) string {
	of := func(names ...string) string {
		for i := 0; i < len(names); i += 2 {
			if strings.Contains(agent, names[i]) {
				return names[i+1]
			}
		}
		return ""
	}
	browser := of("Firefox/", "Firefox", "FxiOS/", "Firefox", "Edg", "Edge", "OPR/", "Opera", "SamsungBrowser/", "Samsung Internet", "CriOS/", "Chrome", "Chrome/", "Chrome", "Safari/", "Safari")
	system := of("iPhone", "iPhone", "iPad", "iPad", "Android", "Android", "CrOS", "ChromeOS", "Windows", "Windows", "Macintosh", "Mac", "Linux", "Linux")
	switch {
	case browser == "" && system == "":
		return "A browser"
	case browser == "" || system == "":
		return browser + system
	}
	return browser + " on " + system
}

func (s *Server) sessions(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Sessions []*core.Session `json:"sessions"`
		Next     string          `json:"next_cursor"`
	}
	if err := s.list(r, "/v1/sessions", &in); err != nil {
		return err
	}
	out := make([]session, len(in.Sessions))
	for i, x := range in.Sessions {
		out[i] = viewSession(x)
	}
	answerPage(w, "sessions", out, in.Next)
	return nil
}

// list fetches a page with the browser's query, which handle has checked.
func (s *Server) list(r *http.Request, path string, out any) error {
	q := map[string]string{"slim": "true", "limit": "50"}
	for k, v := range r.URL.Query() {
		q[k] = v[0]
	}
	if n, err := strconv.Atoi(q["limit"]); err != nil || n < 1 || n > 200 {
		return refuse(http.StatusBadRequest, "invalid_request", "limit must be 1 to 200.")
	}
	return s.api.Page(r.Context(), path, q, out)
}

func answerPage(w http.ResponseWriter, name string, rows any, next string) {
	out := map[string]any{name: rows}
	if next != "" {
		out["next_cursor"] = next
	}
	answer(w, http.StatusOK, out)
}

func (s *Server) session(w http.ResponseWriter, r *http.Request) error {
	sess, err := s.api.GetSession(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	tasks, err := s.turns(r.Context(), sess.ID)
	if err != nil {
		return err
	}
	v := viewSession(sess)
	v.PermissionMode = sess.PermissionMode
	_, v.CannotSend = maySend(sess, tasks)
	answer(w, http.StatusOK, v)
	return nil
}

func (s *Server) transcript(w http.ResponseWriter, r *http.Request) error {
	const most = 200
	q := map[string]string{}
	for k, v := range r.URL.Query() {
		n, err := strconv.Atoi(v[0])
		if err != nil || n < 0 || k != "offset" && (n < 1 || n > most) {
			return refuse(http.StatusBadRequest, "invalid_request", k+" is not a number that can be used here; at most 200 entries are sent at once.")
		}
		q[k] = v[0]
	}
	if q["tail"] == "" && q["limit"] == "" {
		if q["offset"] == "" {
			q["tail"] = "50"
		} else {
			q["limit"] = "50"
		}
	}
	var in struct {
		Entries []stored `json:"entries"`
		Total   int      `json:"total"`
		Offset  int      `json:"offset"`
	}
	if err := s.api.Page(r.Context(), "/v1/sessions/"+r.PathValue("id")+"/transcript", q, &in); err != nil {
		return err
	}
	out := make([]entry, len(in.Entries))
	for i := range in.Entries {
		out[i] = viewEntry(&in.Entries[i])
	}
	answer(w, http.StatusOK, map[string]any{"entries": out, "total": in.Total, "offset": in.Offset})
	return nil
}

func (s *Server) tasks(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Tasks []*core.Task `json:"tasks"`
		Next  string       `json:"next_cursor"`
	}
	if err := s.list(r, "/v1/tasks", &in); err != nil {
		return err
	}
	out := make([]task, len(in.Tasks))
	for i, t := range in.Tasks {
		out[i] = viewTask(t)
	}
	answerPage(w, "tasks", out, in.Next)
	return nil
}

func (s *Server) task(w http.ResponseWriter, r *http.Request) error {
	t, err := s.api.GetTask(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	answer(w, http.StatusOK, viewTask(t))
	return nil
}

func (s *Server) approvals(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	if st := q.Get("state"); st != "" && st != core.ApprovalPending {
		return refuse(http.StatusBadRequest, "invalid_request", "state can only be pending.")
	}
	as, err := s.api.ListApprovals(r.Context(), q.Get("task_id"), core.ApprovalPending)
	if err != nil {
		return err
	}
	out := []approval{}
	for _, a := range as {
		if id := q.Get("session_id"); id == "" || a.SessionID == id {
			out = append(out, viewApproval(a))
		}
	}
	answer(w, http.StatusOK, map[string]any{"approvals": out})
	return nil
}

func (s *Server) cancel(w http.ResponseWriter, r *http.Request) error {
	if err := decode(w, r, &struct{}{}); err != nil {
		return err
	}
	id := r.PathValue("id")
	if err := s.api.CancelTask(r.Context(), id); err != nil {
		return err
	}
	return s.task(w, r)
}

// pending is the approval id that waits for an answer.
func (s *Server) pending(r *http.Request) (*core.Approval, error) {
	as, err := s.api.ListApprovals(r.Context(), "", core.ApprovalPending)
	if err != nil {
		return nil, err
	}
	for _, a := range as {
		if a.ID == r.PathValue("id") {
			return a, nil
		}
	}
	return nil, refuse(http.StatusConflict, "conflict", "This is answered already, here or elsewhere.")
}

// by names the browser in an answer. The daemon gives some names a meaning.
func by(r *http.Request) string { return "browser: " + deviceOf(r).Name }

func (s *Server) answer(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Answers   map[string]string `json:"answers"`
		Comment   string            `json:"comment"`
		Confirmed bool              `json:"confirmed"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	a, err := s.pending(r)
	if err != nil {
		return err
	}
	out, asks, err := answers(a, in.Answers, in.Comment)
	if err != nil {
		return err
	}
	if asks != "" && !in.Confirmed {
		return refuse(http.StatusConflict, "confirm_required", asks)
	}
	if err := s.api.AnswerFrom(r.Context(), a.ID, by(r), out, in.Comment); err != nil {
		return err
	}
	answer(w, http.StatusOK, map[string]string{"approval_id": a.ID, "state": core.ApprovalApproved})
	return nil
}

func (s *Server) decide(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Decision string `json:"decision"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if in.Decision != core.ApprovalDenied {
		return notOffered()
	}
	a, err := s.pending(r)
	if err != nil {
		return err
	}
	if err := s.api.DecideApproval(r.Context(), a.ID, core.ApprovalDenied, by(r)); err != nil {
		return err
	}
	answer(w, http.StatusOK, map[string]string{"approval_id": a.ID, "state": core.ApprovalDenied})
	return nil
}

func (s *Server) hold(w http.ResponseWriter, r *http.Request) error {
	if err := decode(w, r, &struct{}{}); err != nil {
		return err
	}
	if err := s.api.HoldQuestion(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	answer(w, http.StatusNoContent, nil)
	return nil
}
