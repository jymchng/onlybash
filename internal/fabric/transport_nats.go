package fabric

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

const (
	// natsDialTimeout bounds the constructor's dial so an unreachable server
	// fails fast with a clear error instead of hanging.
	natsDialTimeout = 2 * time.Second
	// natsOpTimeout bounds individual request/reply operations.
	natsOpTimeout = 5 * time.Second
	// natsStreamName is the JetStream stream holding durable fabric messages.
	natsStreamName = "ONLYBASH_FABRIC"
	// natsInboxPrefix matches every session inbox subject.
	natsInboxPrefix = "agent.session."
	// natsMachinePrefix matches every machine inbox subject (PRD-014).
	natsMachinePrefix = "agent.machine."
	// natsDurableSuffix marks the subject that durable messages are published
	// to. Durable traffic therefore never reaches core-NATS inbox
	// subscribers, and best-effort traffic never enters the work queue.
	natsDurableSuffix = ".durable"
	// natsConsumerAckWait is how long the server waits for an ack before
	// redelivery; the fabric handler itself retries in-process first.
	natsConsumerAckWait = 30 * time.Second
	// natsPullWait is how long one request for a durable message stays open,
	// and natsPullPause the time after one that failed.
	natsPullWait  = 30 * time.Second
	natsPullPause = 250 * time.Millisecond
)

// natsTransport is a Transport backed by a NATS connection.
//
// Durable messages (delivery.mode "durable") addressed to a session inbox are
// published to agent.session.<id>.inbox.durable, stored in a work-queue
// stream and consumed by an explicit-ack pull consumer. Everything else uses
// core NATS pub/sub, which is at-most-once.
type natsTransport struct {
	conn *nats.Conn
	js   nats.JetStreamContext // the package nats.go/jetstream would be 0.5 MB more

	mu       sync.Mutex
	subs     map[*natsSubscription]struct{}
	closed   bool
	streamOK bool // the work-queue stream has been created at least once
}

// NewNATSTransport dials url and returns a NATS-backed Transport. It fails
// fast (bounded dial timeout, then a flush) with a clear error if the server
// is unreachable or refuses the connection. machineID names the client in
// server diagnostics.
func NewNATSTransport(url, machineID string) (Transport, error) {
	if strings.TrimSpace(url) == "" {
		url = nats.DefaultURL
	}
	conn, err := nats.Connect(url,
		nats.Name("onlybash-fabric/"+machineID),
		nats.Timeout(natsDialTimeout),
		nats.MaxReconnects(-1),
		nats.ReconnectWait(250*time.Millisecond),
	)
	if err != nil {
		return nil, errs.Errorf("fabric: nats connect %q: %w", url, err)
	}
	if err := conn.FlushTimeout(natsDialTimeout); err != nil {
		conn.Close()
		return nil, errs.Errorf("fabric: nats server %q did not respond: %w", url, err)
	}

	t := &natsTransport{
		conn: conn,
		subs: make(map[*natsSubscription]struct{}),
	}

	// JetStream is optional: servers without it still serve best-effort
	// traffic. Probe the account so a missing JetStream is known up front
	// rather than surfacing as a confusing error on the first durable send.
	if js, err := conn.JetStream(); err == nil {
		probeCtx, cancel := context.WithTimeout(context.Background(), natsDialTimeout)
		if _, err := js.AccountInfo(nats.Context(probeCtx)); err != nil {
			if !errors.Is(err, nats.ErrJetStreamNotEnabled) &&
				!errors.Is(err, nats.ErrJetStreamNotEnabledForAccount) {
				// A transient failure: keep JetStream and retry lazily.
				t.js = js
			}
		} else {
			t.js = js
		}
		cancel()
	}
	return t, nil
}

// ensureStream creates the durable work-queue stream if it is missing. The
// first successful creation is cached; the stream is idempotently maintained
// by the server afterwards.
func (t *natsTransport) ensureStream(ctx context.Context) error {
	if t.js == nil {
		return errJetStreamUnavailable
	}
	t.mu.Lock()
	ok := t.streamOK
	t.mu.Unlock()
	if ok {
		return nil
	}
	stream := &nats.StreamConfig{
		Name:        natsStreamName,
		Description: "OnlyBash distributed agent session fabric",
		Subjects:    []string{natsInboxPrefix + "*.inbox" + natsDurableSuffix, natsMachinePrefix + "*.inbox" + natsDurableSuffix},
		Retention:   nats.WorkQueuePolicy,
		Discard:     nats.DiscardOld,
		MaxAge:      24 * time.Hour,
		MaxMsgs:     1_000_000,
		Duplicates:  5 * time.Minute,
		Storage:     nats.FileStorage,
	}
	_, err := t.js.UpdateStream(stream, nats.Context(ctx))
	if errors.Is(err, nats.ErrStreamNotFound) {
		_, err = t.js.AddStream(stream, nats.Context(ctx))
	}
	if err != nil {
		if errors.Is(err, nats.ErrJetStreamNotEnabled) ||
			errors.Is(err, nats.ErrJetStreamNotEnabledForAccount) {
			return errs.Errorf("%w: %v", errJetStreamUnavailable, err)
		}
		return errs.Errorf("fabric: ensure nats stream: %w", err)
	}
	t.mu.Lock()
	t.streamOK = true
	t.mu.Unlock()
	return nil
}

// Name identifies the transport.
func (t *natsTransport) Name() string { return "nats" }

// Publish routes m to the endpoint subject. Durable messages require
// JetStream and are acknowledged before Publish returns.
func (t *natsTransport) Publish(ctx context.Context, e core.Endpoint, m *core.Message) error {
	if m == nil {
		return errors.New("fabric: nats transport: nil message")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	subject := endpointSubject(e)
	if subject == "" {
		return errors.New("fabric: nats transport: endpoint subject is required")
	}
	data, err := m.Marshal()
	if err != nil {
		return errs.Errorf("fabric: nats transport: marshal message: %w", err)
	}

	// Only session and machine inboxes have a work-queue stream; broadcasts always use
	// core NATS regardless of the requested mode.
	inbox := isInboxSubject(subject)
	if m.Delivery.Mode == core.DeliveryDurable && inbox {
		if t.js == nil {
			return errors.New("fabric: nats transport: durable delivery requires jetstream")
		}
		if _, ok := ctx.Deadline(); !ok {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, natsOpTimeout)
			defer cancel()
		}
		if err := t.ensureStream(ctx); err != nil {
			return err
		}
		if _, err := t.js.Publish(durableSubject(subject), data, nats.MsgId(m.MessageID), nats.Context(ctx)); err != nil {
			return errs.Errorf("fabric: nats publish durable %q: %w", subject, err)
		}
		return nil
	}

	if err := t.conn.Publish(subject, data); err != nil {
		return errs.Errorf("fabric: nats publish %q: %w", subject, err)
	}
	return nil
}

// Subscribe registers h on the endpoint subject. Exact and wildcard subjects
// are supported. A handler context derived from ctx controls Unsubscribe and
// Close, not individual handler invocation.
func (t *natsTransport) Subscribe(ctx context.Context, e core.Endpoint, h Handler) (Subscription, error) {
	if h == nil {
		return nil, errors.New("fabric: nats transport: nil handler")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	subject := endpointSubject(e)
	if subject == "" {
		return nil, errors.New("fabric: nats transport: subject is required")
	}

	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil, ErrClosed
	}
	t.mu.Unlock()

	sub := &natsSubscription{t: t, subject: subject, stop: make(chan struct{})}

	// A session inbox subscription draws from two paths: core NATS for
	// best-effort messages and a JetStream work-queue consumer for durable
	// ones. Broadcast subjects have no stream, so core NATS is the only path.
	if isInboxSubject(subject) && t.js != nil {
		durable, err := t.consumeDurable(ctx, durableSubject(subject), h)
		switch {
		case err == nil:
			sub.durable = durable
		case errors.Is(err, errJetStreamUnavailable):
			// No JetStream: the core subscription below still handles
			// best-effort traffic.
		default:
			return nil, err
		}
	}

	nsub, err := t.conn.Subscribe(subject, func(msg *nats.Msg) {
		incoming, err := core.UnmarshalMessage(msg.Data)
		if err != nil {
			return
		}
		_ = h(context.Background(), incoming)
	})
	if err != nil {
		if sub.durable != nil {
			_ = sub.durable.Unsubscribe()
		}
		return nil, errs.Errorf("fabric: nats subscribe %q: %w", subject, err)
	}
	sub.core = nsub
	t.track(sub)
	go sub.stopOnCancel(ctx)
	return sub, nil
}

// isInboxSubject reports whether subject is a session or machine inbox,
// the subjects with a durable work queue.
func isInboxSubject(subject string) bool {
	return strings.HasSuffix(subject, ".inbox") &&
		(strings.HasPrefix(subject, natsInboxPrefix) || strings.HasPrefix(subject, natsMachinePrefix))
}

// durableSubject is where durable inbox traffic is published and consumed.
func durableSubject(inbox string) string { return inbox + natsDurableSuffix }

var errJetStreamUnavailable = errors.New("fabric: jetstream unavailable")

// consumeDurable creates a work-queue pull consumer keyed by subject and
// takes its messages with explicit ack until the subscription ends. Consumers with the same filter
// subject compete for messages, which is the intended work-queue behaviour
// for a single session inbox.
func (t *natsTransport) consumeDurable(ctx context.Context, subject string, h Handler) (*nats.Subscription, error) {
	if t.js == nil {
		return nil, errJetStreamUnavailable
	}
	cctx, cancel := context.WithTimeout(ctx, natsOpTimeout)
	defer cancel()
	if err := t.ensureStream(cctx); err != nil {
		if errors.Is(err, errJetStreamUnavailable) {
			return nil, err
		}
		// A transient error should not silently downgrade durability.
		return nil, err
	}

	name := consumerName(subject)
	// The server creates the consumer when there is none.
	_, err := t.js.UpdateConsumer(natsStreamName, &nats.ConsumerConfig{
		Name:          name,
		Durable:       name,
		AckPolicy:     nats.AckExplicitPolicy,
		DeliverPolicy: nats.DeliverAllPolicy,
		FilterSubject: subject,
		AckWait:       natsConsumerAckWait,
		MaxDeliver:    -1,
		MaxAckPending: 1024,
	}, nats.Context(cctx))
	if err != nil {
		return nil, errs.Errorf("fabric: nats durable consumer %q: %w", subject, err)
	}

	sub, err := t.js.PullSubscribe(subject, name, nats.Bind(natsStreamName, name))
	if err != nil {
		return nil, errs.Errorf("fabric: nats consume %q: %w", subject, err)
	}
	go takeDurable(sub, h)
	return sub, nil
}

// takeDurable hands the messages of sub to h, one after the other. One is asked
// for at a time, so none waits here while its time for an ack runs out.
func takeDurable(sub *nats.Subscription, h Handler) {
	for {
		msgs, err := sub.Fetch(1, nats.MaxWait(natsPullWait))
		if !sub.IsValid() {
			return // unsubscribed, or the connection was closed
		}
		if err != nil && !errors.Is(err, nats.ErrTimeout) {
			time.Sleep(natsPullPause) // no connection, or the server is not ready
		}
		for _, msg := range msgs {
			incoming, err := core.UnmarshalMessage(msg.Data)
			if err == nil {
				err = h(context.Background(), incoming)
			}
			if err != nil {
				// Retry is owned by the handler wrapper; remaining failures are
				// terminated so the work queue does not poison-pill.
				_ = msg.Term()
				continue
			}
			_ = msg.Ack()
		}
	}
}

func (t *natsTransport) track(s *natsSubscription) {
	t.mu.Lock()
	t.subs[s] = struct{}{}
	t.mu.Unlock()
}

func (t *natsTransport) untrack(s *natsSubscription) {
	t.mu.Lock()
	delete(t.subs, s)
	t.mu.Unlock()
}

// Close stops all subscriptions and closes the connection.
func (t *natsTransport) Close() error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil
	}
	t.closed = true
	subs := make([]*natsSubscription, 0, len(t.subs))
	for s := range t.subs {
		subs = append(subs, s)
	}
	t.subs = make(map[*natsSubscription]struct{})
	t.mu.Unlock()

	for _, s := range subs {
		_ = s.Unsubscribe()
	}
	if t.conn != nil {
		if err := t.conn.FlushTimeout(natsDialTimeout); err != nil && !errors.Is(err, nats.ErrConnectionClosed) {
			t.conn.Close()
			return errs.Errorf("fabric: nats close: %w", err)
		}
		t.conn.Close()
	}
	return nil
}

// natsSubscription is one NATS handler registration.
type natsSubscription struct {
	_       [0]func()
	t       *natsTransport
	subject string
	core    *nats.Subscription
	durable *nats.Subscription
	stop    chan struct{}
	once    sync.Once
}

// Unsubscribe drains the registration. It is safe to call multiple times.
func (s *natsSubscription) Unsubscribe() error {
	s.shutdown()
	s.t.untrack(s)
	if s.durable != nil {
		_ = s.durable.Unsubscribe()
	}
	if s.core != nil {
		if err := s.core.Unsubscribe(); err != nil && !errors.Is(err, nats.ErrBadSubscription) {
			return errs.Errorf("fabric: nats unsubscribe %q: %w", s.subject, err)
		}
	}
	return nil
}

func (s *natsSubscription) shutdown() {
	s.once.Do(func() { close(s.stop) })
}

func (s *natsSubscription) stopOnCancel(ctx context.Context) {
	if ctx.Done() == nil {
		return
	}
	select {
	case <-ctx.Done():
		_ = s.Unsubscribe()
	case <-s.stop:
	}
}

// consumerName derives a stable consumer name for a subject. Consumer names
// may not contain dots, so they are encoded away.
func consumerName(subject string) string {
	var b strings.Builder
	b.WriteString("onlybash_")
	for _, r := range subject {
		switch r {
		case '.':
			b.WriteByte('_')
		case '>', '*', ' ', '/', '\\':
			b.WriteByte('x')
		default:
			b.WriteRune(r)
		}
	}
	name := b.String()
	if len(name) > 240 {
		name = name[:240]
	}
	return name
}

var _ Transport = (*natsTransport)(nil)
var _ Subscription = (*natsSubscription)(nil)
