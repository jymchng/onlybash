package fabric

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

func testKey(b byte) string {
	return base64.StdEncoding.EncodeToString([]byte(strings.Repeat(string(rune('a'+b)), 32)))
}

func signedMsg() *core.Message {
	return &core.Message{
		ProtocolVersion: core.ProtocolVersion,
		MessageID:       core.NewID(core.PrefixMessage),
		Source:          core.Party{SessionID: "ses_a", MachineID: "m-a"},
		Destination:     core.Party{MachineID: "m-b"},
		Type:            core.MsgDelegationRequest,
		Payload:         map[string]any{"prompt": "hi", "n": 3, "nested": struct{ B, A int }{1, 2}},
		Timestamp:       core.Now(),
	}
}

func TestParseKeys(t *testing.T) {
	k, err := ParseKeys("k2=" + testKey(1) + ", k1=" + testKey(2))
	if err != nil {
		t.Fatal(err)
	}
	if k.SigningKeyID() != "k2" || len(k.IDs()) != 2 {
		t.Fatalf("ids %v signing %q", k.IDs(), k.SigningKeyID())
	}
	if k, err := ParseKeys("  "); err != nil || k.Enabled() {
		t.Fatalf("empty: %v %v", k, err)
	}
	for _, bad := range []string{"nokey", "=" + testKey(1), "k=!!!", "k=" + base64.StdEncoding.EncodeToString([]byte("short")), "k=" + testKey(1) + ",k=" + testKey(2)} {
		if _, err := ParseKeys(bad); err == nil {
			t.Errorf("ParseKeys(%q) accepted", bad)
		}
	}
}

// The signature survives the wire: sign, encode, decode, verify.
func TestSignVerifyRoundTrip(t *testing.T) {
	k, _ := ParseKeys("k1=" + testKey(1))
	m := signedMsg()
	if err := k.Sign(m); err != nil {
		t.Fatal(err)
	}
	b, _ := m.Marshal()
	got, err := core.UnmarshalMessage(b)
	if err != nil {
		t.Fatal(err)
	}
	if err := k.Verify(got); err != nil {
		t.Fatalf("verify after round trip: %v", err)
	}
	got.Payload["prompt"] = "rm -rf /"
	if err := k.Verify(got); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("tampered payload: %v, want ErrBadSignature", err)
	}
	got.Auth = nil
	if err := k.Verify(got); !errors.Is(err, ErrUnsigned) {
		t.Fatalf("unsigned: %v, want ErrUnsigned", err)
	}
}

// TestKeyRotation: a server with the new key first still accepts envelopes
// signed with the old key while both are listed, and refuses them once the
// old key is removed.
func TestKeyRotation(t *testing.T) {
	old, _ := ParseKeys("old=" + testKey(1))
	both, _ := ParseKeys("new=" + testKey(2) + ",old=" + testKey(1))
	onlyNew, _ := ParseKeys("new=" + testKey(2))

	m := signedMsg()
	_ = old.Sign(m)
	if err := both.Verify(m); err != nil {
		t.Fatalf("old-signed envelope during rotation: %v", err)
	}
	if err := onlyNew.Verify(m); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("old key removed: %v, want ErrBadSignature", err)
	}
	m2 := signedMsg()
	_ = both.Sign(m2)
	if m2.Auth.KeyID != "new" {
		t.Fatalf("signs with %q, want the first key", m2.Auth.KeyID)
	}
	if err := onlyNew.Verify(m2); err != nil {
		t.Fatal(err)
	}
}

// Send stamps the source machine and signs; a machine-only destination goes
// to the machine inbox.
func TestSendSignsAndRoutesToMachineInbox(t *testing.T) {
	k, _ := ParseKeys("k1=" + testKey(1))
	tr := NewMemoryTransport()
	st := newFakeStore()
	fa, err := New(Config{MachineID: "m-a", SharedTransport: tr, Keys: k}, st)
	if err != nil {
		t.Fatal(err)
	}
	fb, err := New(Config{MachineID: "m-b", SharedTransport: tr, Keys: k}, st)
	if err != nil {
		t.Fatal(err)
	}
	defer fa.Close()
	defer fb.Close()
	var got *core.Message
	if _, err := fb.ReceiveMachine(context.Background(), func(_ context.Context, m *core.Message) error {
		got = m
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	m := signedMsg()
	m.Source.MachineID = ""
	if err := fa.Send(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if got == nil {
		t.Fatal("machine inbox received nothing")
	}
	if got.Source.MachineID != "m-a" || got.Auth == nil || got.Auth.KeyID != "k1" {
		t.Fatalf("source %+v auth %+v", got.Source, got.Auth)
	}
	if err := k.Verify(got); err != nil {
		t.Fatal(err)
	}
}

// OnRegistration sees registrations made through Registry().
func TestOnRegistration(t *testing.T) {
	f, err := New(Config{MachineID: "m-a"}, newFakeStore())
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var seen []string
	f.OnRegistration(func(s *core.Session, reg bool) {
		if reg {
			seen = append(seen, "+"+s.ID+"@"+s.MachineID)
		} else {
			seen = append(seen, "-"+s.ID)
		}
	})
	ctx := context.Background()
	s := &core.Session{ID: "ses_1", AgentID: "agt_1", Status: core.SessionRunning, LeaseExpiry: core.Now().Add(time.Minute)}
	if err := f.Registry().Register(ctx, s, time.Minute); err != nil {
		t.Fatal(err)
	}
	_ = f.Registry().Unregister(ctx, "ses_1")
	if strings.Join(seen, " ") != "+ses_1@m-a -ses_1" {
		t.Fatalf("seen %v", seen)
	}
	if err := UpdateSessionStatus(ctx, f.Registry(), "ses_x", core.SessionIdle); err != nil && err.Error() == "fabric: registry does not support status updates" {
		t.Fatal("status updates lost behind the observer")
	}
}
