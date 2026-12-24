package fabric

import (
	"context"
	"errors"
	"path"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

// defaultMaxQueue is the per-subscription queue depth used when the caller
// does not configure one.
const defaultMaxQueue = 256

// MemoryOption configures the in-process transport.
type MemoryOption func(*memoryTransport)

// MaxQueue sets the per-subscription queue depth. Values <= 0 restore the
// default of 256.
func MaxQueue(n int) MemoryOption {
	return func(t *memoryTransport) {
		if n > 0 {
			t.maxQueue = n
		}
	}
}

// Async selects delivery mode. With async false (the default) handlers run
// synchronously in the publisher's goroutine, which makes tests deterministic.
// With async true every subscription drains a buffered queue on its own worker
// goroutine and Publish never blocks.
func Async(v bool) MemoryOption {
	return func(t *memoryTransport) { t.async = v }
}

// memoryTransport is an in-process Transport. Subscriptions are wildcard
// capable: exact subjects, NATS-style token wildcards ("*" for one token,
// ">" for one or more trailing tokens), a bare "*" matching everything, and
// token suffix wildcards such as "completed*".
type memoryTransport struct {
	mu       sync.RWMutex
	subs     map[*memorySubscription]struct{}
	maxQueue int
	async    bool
	closed   bool
}

// NewMemoryTransport returns an in-process Transport. It is intended for a
// single process (tests, the default server) and keeps everything in memory.
func NewMemoryTransport(opts ...MemoryOption) Transport {
	t := &memoryTransport{
		subs:     make(map[*memorySubscription]struct{}),
		maxQueue: defaultMaxQueue,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(t)
		}
	}
	return t
}

// Name identifies the transport.
func (t *memoryTransport) Name() string { return "memory" }

// Publish delivers m to every matching subscription. Handler errors are
// returned from the first failing subscription; in the default synchronous
// mode each handler has already completed by the time Publish returns. A full
// subscription queue yields ErrQueueFull without blocking.
func (t *memoryTransport) Publish(ctx context.Context, e core.Endpoint, m *core.Message) error {
	if m == nil {
		return errors.New("fabric: memory transport: nil message")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	subject := endpointSubject(e)
	if subject == "" {
		return errors.New("fabric: memory transport: endpoint subject is required")
	}

	t.mu.RLock()
	if t.closed {
		t.mu.RUnlock()
		return ErrClosed
	}
	// Capture the delivery mode under the lock: async is set by Subscribe
	// while holding it, and the snapshot avoids a data race on the field.
	type target struct {
		sub   *memorySubscription
		async bool
	}
	subs := make([]target, 0, len(t.subs))
	for s := range t.subs {
		if subjectMatches(s.subject, subject) {
			subs = append(subs, target{sub: s, async: s.async})
		}
	}
	t.mu.RUnlock()

	var firstErr error
	for _, s := range subs {
		var err error
		if s.async {
			err = s.sub.enqueue(m)
		} else {
			err = s.sub.deliverSync(ctx, m)
		}
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// Subscribe registers h for endpoint subject e.Subject (or e.Address). The
// subject may contain wildcards so callers can subscribe to broadcast streams.
func (t *memoryTransport) Subscribe(ctx context.Context, e core.Endpoint, h Handler) (Subscription, error) {
	if h == nil {
		return nil, errors.New("fabric: memory transport: nil handler")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	subject := endpointSubject(e)
	if subject == "" {
		return nil, errors.New("fabric: memory transport: endpoint subject is required")
	}

	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil, ErrClosed
	}
	s := &memorySubscription{
		t:       t,
		subject: subject,
		handler: h,
		async:   t.async,
		stop:    make(chan struct{}),
	}
	if s.async {
		s.queue = make(chan *core.Message, t.maxQueue)
	} else {
		s.sem = make(chan struct{}, t.maxQueue)
	}
	t.subs[s] = struct{}{}
	t.mu.Unlock()

	if s.async {
		go s.run(ctx)
	}
	go s.stopOnCancel(ctx)
	return s, nil
}

// Close stops every subscription and releases the transport.
func (t *memoryTransport) Close() error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil
	}
	t.closed = true
	subs := make([]*memorySubscription, 0, len(t.subs))
	for s := range t.subs {
		subs = append(subs, s)
	}
	t.subs = make(map[*memorySubscription]struct{})
	t.mu.Unlock()

	for _, s := range subs {
		s.shutdown()
	}
	return nil
}

// memorySubscription is one handler registration.
type memorySubscription struct {
	t       *memoryTransport
	subject string
	handler Handler
	async   bool
	queue   chan *core.Message // async mode
	sem     chan struct{}      // sync mode: bounds concurrent in-flight calls
	stop    chan struct{}
	once    sync.Once
}

// enqueue is the async path: never blocks, ErrQueueFull when saturated.
func (s *memorySubscription) enqueue(m *core.Message) error {
	select {
	case <-s.stop:
		return nil
	case s.queue <- cloneMessage(m):
		return nil
	default:
		return errs.Errorf("%w: subject %q", ErrQueueFull, s.subject)
	}
}

// deliverSync runs the handler in the publisher goroutine while bounding
// in-flight calls with the queue depth. It never blocks: a saturated
// subscription yields ErrQueueFull.
func (s *memorySubscription) deliverSync(ctx context.Context, m *core.Message) error {
	select {
	case <-s.stop:
		return nil
	case s.sem <- struct{}{}:
	default:
		return errs.Errorf("%w: subject %q", ErrQueueFull, s.subject)
	}
	defer func() { <-s.sem }()
	return s.handler(ctx, cloneMessage(m))
}

func (s *memorySubscription) run(ctx context.Context) {
	for {
		select {
		case <-s.stop:
			return
		case m := <-s.queue:
			_ = s.handler(ctx, m)
		}
	}
}

// stopOnCancel unsubscribes when the subscription context is cancelled. The
// context is held by the goroutine only, never by the struct.
func (s *memorySubscription) stopOnCancel(ctx context.Context) {
	if ctx.Done() == nil {
		return
	}
	select {
	case <-ctx.Done():
		_ = s.Unsubscribe()
	case <-s.stop:
	}
}

// Unsubscribe removes the subscription. It is safe to call more than once.
func (s *memorySubscription) Unsubscribe() error {
	s.shutdown()
	s.t.mu.Lock()
	delete(s.t.subs, s)
	s.t.mu.Unlock()
	return nil
}

func (s *memorySubscription) shutdown() {
	s.once.Do(func() { close(s.stop) })
}

// endpointSubject picks the routing subject for an endpoint, falling back to
// its address for transports that only carry one field.
func endpointSubject(e core.Endpoint) string {
	if e.Subject != "" {
		return e.Subject
	}
	return e.Address
}

// ctxErr reports a cancelled or expired context. A nil context is valid and
// means "no cancellation".
func ctxErr(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	return ctx.Err()
}

// subjectMatches reports whether a published subject matches a subscription
// pattern.
func subjectMatches(pattern, subject string) bool {
	if pattern == subject {
		return true
	}
	if pattern == "*" {
		return true
	}
	pp := strings.Split(pattern, ".")
	sp := strings.Split(subject, ".")
	for i, tok := range pp {
		if tok == ">" {
			return len(sp) > i
		}
		if i >= len(sp) {
			return false
		}
		if tok == "*" {
			continue
		}
		if strings.HasSuffix(tok, "*") {
			if !strings.HasPrefix(sp[i], strings.TrimSuffix(tok, "*")) {
				return false
			}
			continue
		}
		if strings.Contains(tok, "*") {
			ok, err := path.Match(tok, sp[i])
			if err != nil || !ok {
				return false
			}
			continue
		}
		if tok != sp[i] {
			return false
		}
	}
	return len(pp) == len(sp)
}

// cloneMessage copies a message so subscribers never share mutable state.
// The payload is copied one level deep; payload values are expected to be
// JSON-decoded scalars or nested reference data.
func cloneMessage(m *core.Message) *core.Message {
	if m == nil {
		return nil
	}
	cp := *m
	if m.Payload != nil {
		cp.Payload = make(map[string]any, len(m.Payload))
		for k, v := range m.Payload {
			cp.Payload[k] = v
		}
	}
	return &cp
}

var _ Transport = (*memoryTransport)(nil)
var _ Subscription = (*memorySubscription)(nil)
