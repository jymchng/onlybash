package fabric

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

// Envelope authentication (PRD-014). A cluster shares one or more HMAC keys
// (ONLYBASH_FABRIC_KEYS); a server signs every envelope it sends with the
// first key and accepts a signature under any listed key, so a key rotates by
// adding the new key first on every server, then removing the old one.

var (
	// ErrUnsigned is an envelope without auth where keys are configured.
	ErrUnsigned = errors.New("envelope is not signed")
	// ErrBadSignature is an envelope whose signature does not verify, or
	// that names a key this server does not have.
	ErrBadSignature = errors.New("envelope signature does not verify")
)

// minKeyBytes is the shortest key accepted: 128 bits.
const minKeyBytes = 16

// Keys is a cluster's signing keys, the first one signing.
type Keys struct {
	ids  []string
	keys map[string][]byte
}

// ParseKeys reads ONLYBASH_FABRIC_KEYS: comma- or space-separated
// key_id=base64 pairs, the signing key first. An empty value is no keys.
func ParseKeys(raw string) (*Keys, error) {
	fields := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' || r == ';' })
	if len(fields) == 0 {
		return nil, nil
	}
	k := &Keys{keys: map[string][]byte{}}
	for _, f := range fields {
		id, b64, ok := strings.Cut(f, "=")
		id = strings.TrimSpace(id)
		if !ok || id == "" {
			return nil, errs.Errorf("fabric keys: %q is not key_id=base64", f)
		}
		secret, err := decodeKey(b64)
		if err != nil {
			return nil, errs.Errorf("fabric keys: key %q: %w", id, err)
		}
		if len(secret) < minKeyBytes {
			return nil, errs.Errorf("fabric keys: key %q is %d bytes; use at least %d (openssl rand -base64 32)", id, len(secret), minKeyBytes)
		}
		if _, dup := k.keys[id]; dup {
			return nil, errs.Errorf("fabric keys: key id %q is listed twice", id)
		}
		k.ids = append(k.ids, id)
		k.keys[id] = secret
	}
	return k, nil
}

// decodeKey accepts standard or URL base64, padded or not.
func decodeKey(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			return b, nil
		}
	}
	return nil, errors.New("not base64")
}

// Enabled reports whether k holds any key.
func (k *Keys) Enabled() bool { return k != nil && len(k.ids) > 0 }

// SigningKeyID is the id of the key Sign uses.
func (k *Keys) SigningKeyID() string {
	if !k.Enabled() {
		return ""
	}
	return k.ids[0]
}

// IDs lists the key ids, the signing key first.
func (k *Keys) IDs() []string {
	if k == nil {
		return nil
	}
	return append([]string(nil), k.ids...)
}

// Sign sets m.Auth to a signature under the signing key. It is a no-op
// without keys.
func (k *Keys) Sign(m *core.Message) error {
	if !k.Enabled() {
		return nil
	}
	if err := normalizePayload(m); err != nil {
		return err
	}
	sig, err := k.mac(k.ids[0], m)
	if err != nil {
		return err
	}
	m.Auth = &core.Auth{KeyID: k.ids[0], Sig: sig}
	return nil
}

// Verify checks m.Auth against the key it names.
func (k *Keys) Verify(m *core.Message) error {
	if !k.Enabled() {
		return nil
	}
	if m.Auth == nil || m.Auth.Sig == "" {
		return ErrUnsigned
	}
	if _, ok := k.keys[m.Auth.KeyID]; !ok {
		return errs.Errorf("%w: unknown key %q", ErrBadSignature, m.Auth.KeyID)
	}
	want, err := k.mac(m.Auth.KeyID, m)
	if err != nil {
		return err
	}
	if !hmac.Equal([]byte(want), []byte(m.Auth.Sig)) {
		return ErrBadSignature
	}
	return nil
}

// normalizePayload gives m.Payload the shape it has after a JSON round
// trip (structs become maps, numbers float64), so the signer covers the
// same bytes the receiver re-encodes.
func normalizePayload(m *core.Message) error {
	if len(m.Payload) == 0 {
		return nil
	}
	b, err := json.Marshal(m.Payload)
	if err != nil {
		return errs.Errorf("fabric: payload: %w", err)
	}
	var p map[string]any
	if err := json.Unmarshal(b, &p); err != nil {
		return errs.Errorf("fabric: payload: %w", err)
	}
	m.Payload = p
	return nil
}

func (k *Keys) mac(id string, m *core.Message) (string, error) {
	body, err := m.CanonicalBytes()
	if err != nil {
		return "", errs.Errorf("fabric: canonical envelope: %w", err)
	}
	h := hmac.New(sha256.New, k.keys[id])
	h.Write(body)
	return base64.StdEncoding.EncodeToString(h.Sum(nil)), nil
}
