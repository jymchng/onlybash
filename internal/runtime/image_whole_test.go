package runtime

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/png"
	"testing"
)

// A damaged PNG is not sent: it was, and the provider refused the
// conversation from then on.
func TestDamagedPNG(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 40, 40))); err != nil {
		t.Fatal(err)
	}
	good := b.Bytes()
	if err := CheckImage(good); err != nil {
		t.Fatal(err)
	}
	if err := CheckImage(append(bytes.Clone(good), "more"...)); err != nil {
		t.Errorf("something after the end: %v", err)
	}
	for n := range good {
		if CheckImage(good[:n]) == nil {
			t.Errorf("cut after %d of %d bytes", n, len(good))
		}
	}
	pixels := bytes.Index(good, []byte("IDAT"))
	broken := bytes.Clone(good)
	broken[pixels+6] ^= 0xff
	none := append(bytes.Clone(good[:pixels-4]), good[len(good)-12:]...)
	for name, data := range map[string][]byte{"a wrong byte": broken, "no pixels": none} {
		if CheckImage(data) == nil {
			t.Errorf("%s: taken", name)
		}
	}
	// One that a conversation has already is left out of the requests.
	dir := t.TempDir()
	for name, data := range map[string][]byte{"good": good, "": broken} {
		sum := sha256.Sum256(data)
		ref := ImageRef{SHA256: hex.EncodeToString(sum[:]), MediaType: "image/png", Width: 40, Height: 40, Bytes: len(data)}
		if err := storeImage(dir, ref, data); err != nil {
			t.Fatal(err)
		}
		if _, _, ok := loadImage(dir, ref); ok != (name == "good") {
			t.Errorf("%q: sent %t", name, ok)
		}
	}
}
