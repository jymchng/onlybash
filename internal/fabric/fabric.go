// Package fabric implements the Distributed Agent Session Fabric (DASF):
// location-transparent, at-least-once messaging between agent sessions,
// with durable delivery, heartbeats and lease-based discovery.
package fabric

import (
	"context"
	"errors"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// Errors surfaced by the fabric.
var (
	ErrNoRoute   = errors.New("no route to destination")
	ErrExpired   = errors.New("message expired")
	ErrQueueFull = errors.New("transport queue full")
	ErrClosed    = errors.New("fabric closed")
	ErrHopLimit  = errors.New("delegation hop limit exceeded")
)

// Handler receives an inbound message. Implementations must be idempotent;
// the fabric guarantees at-least-once delivery.
type Handler func(ctx context.Context, m *core.Message) error

// Transport is a pluggable message transport (in-process, NATS, UDS, gRPC).
type Transport interface {
	// Name identifies the transport ("memory", "nats", "uds", "grpc").
	Name() string
	// Publish sends a message to the destination endpoint.
	Publish(ctx context.Context, e core.Endpoint, m *core.Message) error
	// Subscribe registers a handler for messages addressed to a session inbox.
	Subscribe(ctx context.Context, e core.Endpoint, h Handler) (Subscription, error)
	// Close releases transport resources.
	Close() error
}

// Subscription is a live handler registration.
type Subscription interface {
	// Unsubscribe stops delivery of messages to the handler.
	Unsubscribe() error
}

// Registry resolves a session or agent identity to a live endpoint.
type Registry interface {
	// Register advertises a session endpoint with a lease.
	Register(ctx context.Context, s *core.Session, leaseTTL time.Duration) error
	// Heartbeat extends a session lease.
	Heartbeat(ctx context.Context, sessionID string, ttl time.Duration) error
	// Unregister removes a session registration.
	Unregister(ctx context.Context, sessionID string) error
	// Resolve returns the endpoint for a session (by ID) or agent (by ID).
	// For an agent it returns the best live session.
	Resolve(ctx context.Context, dest core.Party) (core.Endpoint, *core.Session, error)
	// Sweep expires stale registrations and returns expired session IDs.
	Sweep(ctx context.Context, now time.Time) ([]string, error)
	// List returns live sessions.
	List(ctx context.Context) ([]*core.Session, error)
}

// Fabric routes AMP messages across transports with location transparency.
type Fabric interface {
	// Send delivers a message, resolving the destination and selecting a
	// transport. It returns once the message is accepted for delivery.
	Send(ctx context.Context, m *core.Message) error
	// Deliver is the local convenience form used by the SDK:
	// fabric.Deliver(ctx, dest, msg).
	Deliver(ctx context.Context, dest core.Party, m *core.Message) error
	// Receive subscribes the current session to its inbox.
	Receive(ctx context.Context, sessionID string, h Handler) (Subscription, error)
	// Publish broadcasts a message on the given subject to all subscribers.
	Publish(ctx context.Context, subject string, m *core.Message) error
	// SubscribeBroadcast subscribes to a broadcast subject.
	SubscribeBroadcast(ctx context.Context, subject string, h Handler) (Subscription, error)
	// Heartbeat keeps this session's registration alive.
	Heartbeat(ctx context.Context, sessionID string) error
	Registry() Registry
	// ReceiveMachine subscribes to this machine's inbox
	// (core.MachineSubject): requests that create sessions here (PRD-014).
	ReceiveMachine(ctx context.Context, h Handler) (Subscription, error)
	// MachineID is the machine this fabric registers sessions for.
	MachineID() string
	// Keys is the cluster's signing keys (nil: envelopes are not signed).
	Keys() *Keys
	// Transport names the transport ("memory", "nats").
	Transport() string
	// OnRegistration calls fn after a session is registered (true) or
	// unregistered (false) through Registry(), so a server can consume
	// the inboxes of the sessions it hosts.
	OnRegistration(fn func(s *core.Session, registered bool))
	Close() error
}

// Config configures a Fabric.
type Config struct {
	MachineID string
	Transport string // "memory" | "nats"
	NATSURL   string
	LeaseTTL  time.Duration
	MaxQueue  int
	DedupTTL  time.Duration
	// Keys signs every envelope Send and Publish write and is what inbox
	// consumers verify against (PRD-014). Nil: unsigned.
	Keys *Keys
	// SharedTransport, when set, is used instead of building one from
	// Transport (tests: two fabrics on one in-process transport). The
	// fabric does not close it.
	SharedTransport Transport
}
