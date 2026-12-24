package fabric

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/store"
)

// defaultDedupTTL is the idempotency window used when Config.DedupTTL is zero.
const defaultDedupTTL = 5 * time.Minute

// maxHandlerRetries is the number of handler attempts before a message is
// dropped. It matches the retry budget of the model providers.
const maxHandlerRetries = 3

// fabric is the default Fabric implementation over a Transport and Registry.
type fabric struct {
	st    store.Store
	reg   Registry
	tr    Transport
	dedup time.Duration
	lease time.Duration
	// machine is the machine this fabric registers sessions for; keys
	// signs what it sends (PRD-014).
	machine  string
	keys     *Keys
	ownsTr   bool
	observer *observedRegistry

	mu     sync.Mutex
	closed bool
	recv   []Subscription // live Receive subscriptions, closed on Close
}

// New constructs a Fabric. cfg.Transport selects the transport: "memory"
// (default) or "nats". st provides durable registrations, leases and
// idempotency claims.
func New(cfg Config, st store.Store) (Fabric, error) {
	if st == nil {
		return nil, errors.New("fabric: store is required")
	}
	lease := cfg.LeaseTTL
	if lease <= 0 {
		lease = defaultLeaseTTL
	}
	dedup := cfg.DedupTTL
	if dedup <= 0 {
		dedup = defaultDedupTTL
	}
	// Reset a negative queue before applying the default.
	maxQueue := cfg.MaxQueue
	if maxQueue < 0 {
		maxQueue = 0
	}
	if maxQueue <= 0 {
		maxQueue = defaultMaxQueue
	}

	var tr Transport
	owns := true
	switch {
	case cfg.SharedTransport != nil:
		tr, owns = cfg.SharedTransport, false
	case cfg.Transport == "" || cfg.Transport == "memory":
		tr = NewMemoryTransport(MaxQueue(maxQueue))
	case cfg.Transport == "nats":
		natsTR, err := NewNATSTransport(cfg.NATSURL, cfg.MachineID)
		if err != nil {
			return nil, err
		}
		tr = natsTR
	default:
		return nil, errs.Errorf("fabric: unknown transport %q (want memory or nats)", cfg.Transport)
	}

	machine := cfg.MachineID
	if machine == "" {
		machine = "machine-local"
	}
	obs := &observedRegistry{Registry: NewRegistry(st, cfg.MachineID, lease), machine: machine}
	f := &fabric{
		st:       st,
		reg:      obs,
		tr:       tr,
		dedup:    dedup,
		lease:    lease,
		machine:  machine,
		keys:     cfg.Keys,
		ownsTr:   owns,
		observer: obs,
	}
	return f, nil
}

// Send validates m, enforces expiry and hop limits, claims idempotency,
// resolves the destination and publishes. A duplicate returns nil: it is
// acknowledged and dropped before any routing side effect.
func (f *fabric) Send(ctx context.Context, m *core.Message) error {
	if err := f.checkOpen(); err != nil {
		return err
	}
	if m == nil {
		return errors.New("fabric: send: nil message")
	}
	if m.Hops > core.MaxHops {
		return errs.Errorf("%w: %d > %d", ErrHopLimit, m.Hops, core.MaxHops)
	}
	if err := m.Validate(); err != nil {
		return errs.Errorf("fabric: send: invalid envelope: %w", err)
	}
	if !m.Delivery.ExpiresAt.IsZero() && !time.Now().Before(m.Delivery.ExpiresAt) {
		return errs.Errorf("%w: expires_at %s", ErrExpired, m.Delivery.ExpiresAt.UTC().Format(time.RFC3339))
	}

	key := m.IdempotencyKey
	if key == "" {
		key = m.MessageID
	}
	// A dry run routes nowhere, so it must not burn the idempotency claim.
	if m.Delivery.DryRun {
		return nil
	}

	fresh, err := f.st.ClaimIdempotency(ctx, key, f.dedup)
	if err != nil {
		return errs.Errorf("fabric: send: claim idempotency %q: %w", key, err)
	}
	if !fresh {
		return nil
	}

	var ep core.Endpoint
	if m.Destination.SessionID == "" && m.Destination.AgentID == "" {
		// Machine inbox: requests that create sessions there.
		ep = core.Endpoint{Transport: f.tr.Name(), Subject: core.MachineSubject(m.Destination.MachineID)}
	} else {
		ep, _, err = f.reg.Resolve(ctx, m.Destination)
		switch {
		case err == nil:
		case errors.Is(err, ErrNoRoute) && m.Destination.MachineID != "":
			// The session's lease lapsed (it is idle), but its machine
			// is named: that machine's inbox consumer acts for it.
			ep = core.Endpoint{Transport: f.tr.Name(), Subject: core.MachineSubject(m.Destination.MachineID)}
		default:
			return errs.Errorf("fabric: send: %w", err)
		}
	}
	if err := f.stamp(m); err != nil {
		return errs.Errorf("fabric: send: %w", err)
	}
	if err := f.tr.Publish(ctx, ep, m); err != nil {
		return errs.Errorf("fabric: send: publish to %q: %w", ep.Subject, err)
	}
	return nil
}

// Deliver routes m to dest, filling Destination when the caller left it empty.
func (f *fabric) Deliver(ctx context.Context, dest core.Party, m *core.Message) error {
	if m == nil {
		return errors.New("fabric: deliver: nil message")
	}
	if m.Destination.SessionID == "" && m.Destination.AgentID == "" {
		m.Destination = dest
	}
	return f.Send(ctx, m)
}

// Receive subscribes sessionID's inbox and wraps h with bounded retries: up
// to 3 attempts on error, then the message is dropped.
func (f *fabric) Receive(ctx context.Context, sessionID string, h Handler) (Subscription, error) {
	if err := f.checkOpen(); err != nil {
		return nil, err
	}
	if sessionID == "" {
		return nil, errors.New("fabric: receive: session id is required")
	}
	if h == nil {
		return nil, errors.New("fabric: receive: nil handler")
	}
	sub, err := f.tr.Subscribe(ctx, core.Endpoint{Subject: core.SubjectFor(sessionID)}, retryHandler(h))
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		_ = sub.Unsubscribe()
		return nil, ErrClosed
	}
	f.recv = append(f.recv, sub)
	f.mu.Unlock()
	return &trackedSubscription{f: f, inner: sub}, nil
}

// Publish broadcasts m on subject. Broadcasts are best-effort by nature; the
// call still validates the envelope and enforces hop/expiry rules.
func (f *fabric) Publish(ctx context.Context, subject string, m *core.Message) error {
	if err := f.checkOpen(); err != nil {
		return err
	}
	if subject == "" {
		return errors.New("fabric: publish: subject is required")
	}
	if m == nil {
		return errors.New("fabric: publish: nil message")
	}
	if m.Hops > core.MaxHops {
		return errs.Errorf("%w: %d > %d", ErrHopLimit, m.Hops, core.MaxHops)
	}
	if err := m.Validate(); err != nil {
		return errs.Errorf("fabric: publish: invalid envelope: %w", err)
	}
	if !m.Delivery.ExpiresAt.IsZero() && !time.Now().Before(m.Delivery.ExpiresAt) {
		return errs.Errorf("%w: expires_at %s", ErrExpired, m.Delivery.ExpiresAt.UTC().Format(time.RFC3339))
	}
	if err := f.stamp(m); err != nil {
		return errs.Errorf("fabric: publish %q: %w", subject, err)
	}
	if err := f.tr.Publish(ctx, core.Endpoint{Subject: subject}, m); err != nil {
		return errs.Errorf("fabric: publish %q: %w", subject, err)
	}
	return nil
}

// SubscribeBroadcast subscribes to a broadcast subject, including wildcard
// forms such as "agent.task.*".
func (f *fabric) SubscribeBroadcast(ctx context.Context, subject string, h Handler) (Subscription, error) {
	if err := f.checkOpen(); err != nil {
		return nil, err
	}
	if subject == "" {
		return nil, errors.New("fabric: subscribe broadcast: subject is required")
	}
	if h == nil {
		return nil, errors.New("fabric: subscribe broadcast: nil handler")
	}
	return f.tr.Subscribe(ctx, core.Endpoint{Subject: subject}, retryHandler(h))
}

// stamp names this machine as the source's when the sender left it empty
// and signs the envelope when keys are configured and it is not signed yet.
func (f *fabric) stamp(m *core.Message) error {
	if m.Source.MachineID == "" {
		m.Source.MachineID = f.machine
	}
	if m.Auth == nil {
		return f.keys.Sign(m)
	}
	return nil
}

// ReceiveMachine subscribes this machine's inbox with the same bounded
// retries as Receive.
func (f *fabric) ReceiveMachine(ctx context.Context, h Handler) (Subscription, error) {
	if err := f.checkOpen(); err != nil {
		return nil, err
	}
	if h == nil {
		return nil, errors.New("fabric: receive machine: nil handler")
	}
	sub, err := f.tr.Subscribe(ctx, core.Endpoint{Subject: core.MachineSubject(f.machine)}, retryHandler(h))
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		_ = sub.Unsubscribe()
		return nil, ErrClosed
	}
	f.recv = append(f.recv, sub)
	f.mu.Unlock()
	return &trackedSubscription{f: f, inner: sub}, nil
}

// MachineID is the machine this fabric registers sessions for.
func (f *fabric) MachineID() string { return f.machine }

// Keys is the signing keys (nil when envelopes are not signed).
func (f *fabric) Keys() *Keys { return f.keys }

// Transport names the transport.
func (f *fabric) Transport() string { return f.tr.Name() }

// OnRegistration adds a registration observer.
func (f *fabric) OnRegistration(fn func(s *core.Session, registered bool)) {
	f.observer.observe(fn)
}

// Heartbeat extends the registration lease of sessionID.
func (f *fabric) Heartbeat(ctx context.Context, sessionID string) error {
	if err := f.checkOpen(); err != nil {
		return err
	}
	return f.reg.Heartbeat(ctx, sessionID, f.lease)
}

// Registry exposes the registry for discovery and sweeps.
func (f *fabric) Registry() Registry { return f.reg }

// statusUpdater is implemented by registries that can mutate a session's
// lifecycle status (the default registry does).
type statusUpdater interface {
	UpdateStatus(ctx context.Context, sessionID string, status core.SessionStatus) error
}

// UpdateSessionStatus changes a registered session's status through r. It is
// a helper for runtime lifecycle code; routing only needs Registry. It
// returns ErrNoRoute when the session is unknown, and an error when the
// registry implementation cannot mutate status.
func UpdateSessionStatus(ctx context.Context, r Registry, sessionID string, status core.SessionStatus) error {
	u, ok := r.(statusUpdater)
	if !ok {
		return errors.New("fabric: registry does not support status updates")
	}
	return u.UpdateStatus(ctx, sessionID, status)
}

// Close unsubscribes Receive handlers, closes the transport and marks the
// fabric closed. It is idempotent.
func (f *fabric) Close() error {
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return nil
	}
	f.closed = true
	recv := f.recv
	f.recv = nil
	f.mu.Unlock()

	var firstErr error
	for _, s := range recv {
		if err := s.Unsubscribe(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if f.ownsTr {
		if err := f.tr.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (f *fabric) checkOpen() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return ErrClosed
	}
	return nil
}

func (f *fabric) forget(sub Subscription) {
	f.mu.Lock()
	for i, s := range f.recv {
		if s == sub {
			f.recv = append(f.recv[:i], f.recv[i+1:]...)
			break
		}
	}
	f.mu.Unlock()
}

// trackedSubscription removes itself from the fabric's live set when the
// caller unsubscribes.
type trackedSubscription struct {
	f     *fabric
	inner Subscription
	once  sync.Once
}

func (s *trackedSubscription) Unsubscribe() error {
	var err error
	s.once.Do(func() {
		// f.recv holds the inner subscriptions, not the wrappers.
		s.f.forget(s.inner)
		err = s.inner.Unsubscribe()
	})
	return err
}

// retryHandler runs h up to maxHandlerRetries times. The final error is
// swallowed: the message is dropped and at-least-once redelivery (when
// durable) or the caller's ordering decides what happens next.
func retryHandler(h Handler) Handler {
	return func(ctx context.Context, m *core.Message) error {
		var err error
		for attempt := 0; attempt < maxHandlerRetries; attempt++ {
			if cerr := ctxErr(ctx); cerr != nil {
				return cerr
			}
			err = h(ctx, m)
			if err == nil {
				return nil
			}
		}
		return nil
	}
}

// observedRegistry tells observers about registrations made through it.
type observedRegistry struct {
	Registry
	machine string
	mu      sync.Mutex
	fns     []func(*core.Session, bool)
}

func (r *observedRegistry) observe(fn func(*core.Session, bool)) {
	if fn == nil {
		return
	}
	r.mu.Lock()
	r.fns = append(r.fns, fn)
	r.mu.Unlock()
}

func (r *observedRegistry) notify(s *core.Session, registered bool) {
	r.mu.Lock()
	fns := make([]func(*core.Session, bool), len(r.fns))
	copy(fns, r.fns)
	r.mu.Unlock()
	for _, fn := range fns {
		fn(s, registered)
	}
}

func (r *observedRegistry) Register(ctx context.Context, s *core.Session, leaseTTL time.Duration) error {
	if err := r.Registry.Register(ctx, s, leaseTTL); err != nil {
		return err
	}
	if s != nil {
		cp := *s
		if cp.MachineID == "" {
			cp.MachineID = r.machine
		}
		r.notify(&cp, true)
	}
	return nil
}

func (r *observedRegistry) Unregister(ctx context.Context, sessionID string) error {
	err := r.Registry.Unregister(ctx, sessionID)
	r.notify(&core.Session{ID: sessionID}, false)
	return err
}

// UpdateStatus keeps the status updater of the wrapped registry reachable.
func (r *observedRegistry) UpdateStatus(ctx context.Context, sessionID string, status core.SessionStatus) error {
	u, ok := r.Registry.(statusUpdater)
	if !ok {
		return errors.New("fabric: registry does not support status updates")
	}
	return u.UpdateStatus(ctx, sessionID, status)
}

var _ Fabric = (*fabric)(nil)
