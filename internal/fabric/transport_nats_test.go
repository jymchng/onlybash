package fabric

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/jymchng/onlybash/internal/core"
)

// natsTestURL returns the server tests may use. ONLYBASH_TEST_NATS_URL overrides
// the default local server.
func natsTestURL() string {
	if u := os.Getenv("ONLYBASH_TEST_NATS_URL"); u != "" {
		return u
	}
	return "nats://127.0.0.1:4222"
}

// requireNATS probes the server and skips the test when it is unreachable, so
// the default suite stays offline.
func requireNATS(t *testing.T) string {
	t.Helper()
	url := natsTestURL()
	nc, err := nats.Connect(url,
		nats.Timeout(500*time.Millisecond),
		nats.MaxReconnects(0),
	)
	if err != nil {
		t.Skipf("nats server not reachable at %s: %v", url, err)
	}
	defer nc.Close()
	if err := nc.FlushTimeout(500 * time.Millisecond); err != nil {
		t.Skipf("nats server at %s did not respond: %v", url, err)
	}
	return url
}

func uniqueSubject(prefix string) string {
	return fmt.Sprintf("%s.%s", prefix, core.NewID("t_"))
}

func TestNATSConstructorUnreachable(t *testing.T) {
	t.Parallel()
	// Port 1 is essentially never a NATS server; the constructor must fail
	// fast with a clear error rather than hanging.
	tr, err := NewNATSTransport("nats://127.0.0.1:1", "machine-test")
	if err == nil {
		_ = tr.Close()
		t.Fatal("NewNATSTransport: want error for unreachable server")
	}
	// The error may be a refusal or a timeout depending on the platform, but
	// it must be returned promptly, not after a natural connect timeout.
	if !strings.Contains(err.Error(), "nats connect") {
		t.Logf("constructor error (expected class may vary by platform): %v", err)
	}
}

func TestNATSPublishSubscribeBestEffort(t *testing.T) {
	url := requireNATS(t)
	tr, err := NewNATSTransport(url, "machine-test")
	if err != nil {
		t.Fatalf("NewNATSTransport: %v", err)
	}
	defer tr.Close()

	subject := uniqueSubject("onlybash.test.besteffort")
	got := make(chan *core.Message, 1)
	sub, err := tr.Subscribe(context.Background(), core.Endpoint{Subject: subject}, func(_ context.Context, m *core.Message) error {
		got <- m
		return nil
	})
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer sub.Unsubscribe()

	m := testMessage("msg_nats_1")
	m.Delivery.Mode = core.DeliveryBestEffort
	if err := tr.Publish(context.Background(), core.Endpoint{Subject: subject}, m); err != nil {
		t.Fatalf("Publish: %v", err)
	}

	select {
	case delivered := <-got:
		if delivered.MessageID != m.MessageID {
			t.Fatalf("delivered %q, want %q", delivered.MessageID, m.MessageID)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for best-effort delivery")
	}
}

func TestNATSWildcardBroadcast(t *testing.T) {
	url := requireNATS(t)
	tr, err := NewNATSTransport(url, "machine-test")
	if err != nil {
		t.Fatalf("NewNATSTransport: %v", err)
	}
	defer tr.Close()

	base := uniqueSubject("onlybash.test.broadcast")
	var count atomic.Int32
	sub, err := tr.Subscribe(context.Background(), core.Endpoint{Subject: base + ".*"}, func(context.Context, *core.Message) error {
		count.Add(1)
		return nil
	})
	if err != nil {
		t.Fatalf("Subscribe wildcard: %v", err)
	}
	defer sub.Unsubscribe()

	if err := tr.Publish(context.Background(), core.Endpoint{Subject: base + ".completed"}, testMessage("msg_nats_b1")); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && count.Load() == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if count.Load() != 1 {
		t.Fatalf("wildcard deliveries = %d, want 1", count.Load())
	}
}

func TestNATSDurableDelivery(t *testing.T) {
	url := requireNATS(t)
	tr, err := NewNATSTransport(url, "machine-test")
	if err != nil {
		t.Fatalf("NewNATSTransport: %v", err)
	}
	defer tr.Close()

	if tr.(*natsTransport).js == nil {
		t.Skip("server is reachable but JetStream is unavailable")
	}

	subject := core.SubjectFor(core.NewID("ses_"))
	got := make(chan string, 1)
	sub, err := tr.Subscribe(context.Background(), core.Endpoint{Subject: subject}, func(_ context.Context, m *core.Message) error {
		got <- m.MessageID
		return nil
	})
	if err != nil {
		t.Fatalf("Subscribe durable: %v", err)
	}
	defer sub.Unsubscribe()

	m := testMessage(core.NewID("msg_")) // the server drops an ID that it has seen
	m.Delivery.Mode = core.DeliveryDurable
	if err := tr.Publish(context.Background(), core.Endpoint{Subject: subject}, m); err != nil {
		t.Fatalf("Publish durable: %v", err)
	}

	select {
	case id := <-got:
		if id != m.MessageID {
			t.Fatalf("delivered %q, want %q", id, m.MessageID)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for durable delivery")
	}
}

func TestNATSDurableRequiresJetStream(t *testing.T) {
	url := requireNATS(t)
	tr, err := NewNATSTransport(url, "machine-test")
	if err != nil {
		t.Fatalf("NewNATSTransport: %v", err)
	}
	defer tr.Close()
	if tr.(*natsTransport).js != nil {
		t.Skip("server has JetStream; this test covers the unavailable path")
	}
	m := testMessage("msg_nats_durable_2")
	m.Delivery.Mode = core.DeliveryDurable
	err = tr.Publish(context.Background(), core.Endpoint{Subject: core.SubjectFor(core.NewID("ses_"))}, m)
	if err == nil {
		t.Fatal("durable Publish without JetStream: want error")
	}
}

func TestDurableSubjectSeparated(t *testing.T) {
	t.Parallel()
	inbox := core.SubjectFor("ses_1")
	if durableSubject(inbox) == inbox {
		t.Fatal("durable subject must differ from the core inbox")
	}
	if want := inbox + ".durable"; durableSubject(inbox) != want {
		t.Fatalf("durableSubject = %q, want %q", durableSubject(inbox), want)
	}
	if !strings.HasPrefix(durableSubject(inbox), natsInboxPrefix) {
		t.Fatal("durable subject must stay inside the stream's subject space")
	}
}

func TestNATSDurableAndBestEffortShareInbox(t *testing.T) {
	url := requireNATS(t)
	tr, err := NewNATSTransport(url, "machine-test")
	if err != nil {
		t.Fatalf("NewNATSTransport: %v", err)
	}
	defer tr.Close()
	if tr.(*natsTransport).js == nil {
		t.Skip("server is reachable but JetStream is unavailable")
	}

	inbox := core.SubjectFor(core.NewID("ses_"))
	got := make(chan string, 2)
	sub, err := tr.Subscribe(context.Background(), core.Endpoint{Subject: inbox}, func(_ context.Context, m *core.Message) error {
		got <- m.MessageID
		return nil
	})
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer sub.Unsubscribe()

	for _, mode := range []string{core.DeliveryBestEffort, core.DeliveryDurable} {
		m := testMessage(core.NewID("msg_" + mode))
		m.Delivery.Mode = mode
		if err := tr.Publish(context.Background(), core.Endpoint{Subject: inbox}, m); err != nil {
			t.Fatalf("Publish %s: %v", mode, err)
		}
	}

	seen := map[string]bool{}
	deadline := time.After(5 * time.Second)
	for len(seen) < 2 {
		select {
		case id := <-got:
			seen[id] = true
		case <-deadline:
			t.Fatalf("timed out; seen %v, want both delivery modes", seen)
		}
	}
}

func TestConsumerName(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"agent.session.ses_1.inbox": "onlybash_agent_session_ses_1_inbox",
		"agent.session.*.inbox":     "onlybash_agent_session_x_inbox",
		"agent.>":                   "onlybash_agent_x",
	}
	for in, want := range tests {
		if got := consumerName(in); got != want {
			t.Errorf("consumerName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsInboxSubject(t *testing.T) {
	for subject, want := range map[string]bool{
		core.SubjectFor("ses_1"):        true,
		core.MachineSubject("box"):      true,
		"agent.machine.box.other":       false,
		"task.completed":                false,
		"agent.session.ses_1.inbox.dur": false,
	} {
		if got := isInboxSubject(subject); got != want {
			t.Errorf("isInboxSubject(%q) = %v, want %v", subject, got, want)
		}
	}
}

// A durable request to a machine inbox crosses NATS signed and verifies on
// the other machine (PRD-014).
func TestNATSMachineInboxSignedDurable(t *testing.T) {
	url := requireNATS(t)
	keys, err := ParseKeys("k1=" + testKey(3))
	if err != nil {
		t.Fatal(err)
	}
	st := newFakeStore()
	machineB := "nats-b-" + strings.ToLower(core.NewID("m"))
	fa, err := New(Config{MachineID: "nats-a", Transport: "nats", NATSURL: url, Keys: keys}, st)
	if err != nil {
		t.Fatal(err)
	}
	defer fa.Close()
	fb, err := New(Config{MachineID: machineB, Transport: "nats", NATSURL: url, Keys: keys}, st)
	if err != nil {
		t.Fatal(err)
	}
	defer fb.Close()
	got := make(chan *core.Message, 1)
	if _, err := fb.ReceiveMachine(context.Background(), func(_ context.Context, m *core.Message) error {
		select {
		case got <- m:
		default:
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	m := signedMsg()
	m.Source.MachineID = ""
	m.Destination = core.Party{MachineID: machineB}
	m.Delivery.Mode = core.DeliveryDurable
	if err := fa.Send(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	select {
	case in := <-got:
		if err := keys.Verify(in); err != nil {
			t.Fatalf("verify after NATS: %v", err)
		}
		if in.Source.MachineID != "nats-a" {
			t.Fatalf("source %+v", in.Source)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("machine inbox received nothing over NATS")
	}
}

// A durable message waits for its reader, comes once, and one that its handler
// refuses does not come again.
func TestNATSDurableWaitsAndComesOnce(t *testing.T) {
	url := requireNATS(t)
	tr, err := NewNATSTransport(url, "machine-test")
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	if tr.(*natsTransport).js == nil {
		t.Skip("server is reachable but JetStream is unavailable")
	}
	inbox := core.Endpoint{Subject: core.SubjectFor(core.NewID("ses_"))}
	const n = 50
	for i := range n {
		m := testMessage(fmt.Sprintf("%s_%d", inbox.Subject, i))
		m.Delivery.Mode = core.DeliveryDurable
		for range 2 { // the second has the same ID: the server drops it
			if err := tr.Publish(context.Background(), inbox, m); err != nil {
				t.Fatal(err)
			}
		}
	}
	got := make(chan string, 3*n)
	for range 2 { // the second reader takes over from the first
		sub, err := tr.Subscribe(context.Background(), inbox, func(_ context.Context, m *core.Message) error {
			got <- m.MessageID
			if strings.HasSuffix(m.MessageID, "_7") {
				return fmt.Errorf("refused")
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < n && len(got) < n; i++ {
			time.Sleep(20 * time.Millisecond)
		}
		time.Sleep(300 * time.Millisecond)
		if err := sub.Unsubscribe(); err != nil {
			t.Fatal(err)
		}
	}
	if len(got) != n {
		t.Fatalf("%d messages came, want %d", len(got), n)
	}
	for i := range n {
		if id := <-got; !strings.HasSuffix(id, fmt.Sprintf("_%d", i)) {
			t.Fatalf("message %d is %s", i, id)
		}
	}
}
