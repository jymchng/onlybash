package runtime

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
)

func pngOf(t testing.TB, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// webpOf is a WebP header of one of its three kinds.
func webpOf(kind string, w, h int) []byte {
	b := make([]byte, 40)
	copy(b, "RIFF\x20\x00\x00\x00WEBP"+kind)
	le := binary.LittleEndian
	switch kind {
	case "VP8 ":
		copy(b[23:], "\x9d\x01\x2a")
		le.PutUint16(b[26:], uint16(w))
		le.PutUint16(b[28:], uint16(h))
	case "VP8L":
		b[20] = 0x2f
		le.PutUint32(b[21:], uint32(w-1)|uint32(h-1)<<14)
	case "VP8X":
		b[24], b[25], b[26] = byte(w-1), byte((w-1)>>8), byte((w-1)>>16)
		b[27], b[28], b[29] = byte(h-1), byte((h-1)>>8), byte((h-1)>>16)
	}
	return b
}

// S73-1: what the headers say, and what is refused.
func TestDescribeImage(t *testing.T) {
	var jpg, gi bytes.Buffer
	_ = jpeg.Encode(&jpg, image.NewGray(image.Rect(0, 0, 33, 21)), nil)
	_ = gif.Encode(&gi, image.NewGray(image.Rect(0, 0, 33, 21)), nil)
	exif := append([]byte("\xff\xd8\xff\xe1\x00\x10"+strings.Repeat("e", 14)), jpg.Bytes()[2:]...)
	for name, c := range map[string]struct {
		data []byte
		want string // the description, or part of the error
	}{
		"png":            {pngOf(t, 33, 21), "image/png, 33×21"},
		"jpeg":           {jpg.Bytes(), "image/jpeg, 33×21"},
		"jpeg with exif": {exif, "image/jpeg, 33×21"},
		"gif":            {gi.Bytes(), "image/gif, 33×21"},
		"webp lossy":     {webpOf("VP8 ", 33, 21), "image/webp, 33×21"},
		"webp lossless":  {webpOf("VP8L", 33, 21), "image/webp, 33×21"},
		"webp extended":  {webpOf("VP8X", 33, 21), "image/webp, 33×21"},
		"cut png":        {pngOf(t, 33, 21)[:20], "damaged"},
		"cut jpeg":       {jpg.Bytes()[:10], "damaged"},
		"cut webp":       {webpOf("VP8X", 33, 21)[:20], "damaged"},
		"too wide":       {pngOf(t, maxImageSide+1, 1), "limit is 8000 pixels"},
		"too big":        {append(pngOf(t, 3, 3), make([]byte, MaxImageBytes)...), "limit is 3750000"},
	} {
		ref, err := describeImage(c.data)
		got := ref.String()
		if err != nil {
			got = err.Error()
		}
		if !strings.Contains(got, c.want) || (err != nil) != (ref.SHA256 == "") {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	if k := imageKind([]byte("just text")); k != "" {
		t.Errorf("text is %s", k)
	}
}

func FuzzImageSize(f *testing.F) {
	f.Add(pngOf(f, 3, 3))
	f.Add([]byte("\xff\xd8\xff\xe1\x00\x00\xff\xff\xff\xc0\x00"))
	for _, k := range []string{"VP8 ", "VP8L", "VP8X"} {
		f.Add(webpOf(k, 3, 3))
	}
	f.Fuzz(func(t *testing.T, data []byte) { _, _ = describeImage(data) })
}

// imageState is a run over a transcript in a state folder of its own.
func imageState(t *testing.T) *runState {
	t.Helper()
	dir := t.TempDir()
	return &runState{ws: &Workspace{Memory: filepath.Join(dir, "memory")}, tr: NewTranscript("")}
}

func (st *runState) addImage(t *testing.T, data []byte) ImageRef {
	t.Helper()
	ref, err := describeImage(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := storeImage(imageDir(st.ws), ref, data); err != nil {
		t.Fatal(err)
	}
	st.tr.Append(TranscriptEntry{Role: model.RoleTool, Content: "{}", ToolCallID: "c", Images: []ImageRef{ref}})
	return ref
}

func (st *runState) messages() []model.Message {
	msgs := st.tr.ModelMessages()
	st.attachImages(msgs)
	return msgs
}

// S73-6: a reference opens only a copy with that very content.
func TestForgedImageReference(t *testing.T) {
	st := imageState(t)
	data := pngOf(t, 5, 5)
	good := st.addImage(t, data)
	secret := pngOf(t, 6, 6)
	outside := filepath.Join(filepath.Dir(imageDir(st.ws)), "secret")
	if err := os.WriteFile(outside, secret, 0o600); err != nil {
		t.Fatal(err)
	}
	put := func(name string, data []byte) {
		if err := os.WriteFile(filepath.Join(imageDir(st.ws), name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	swapped := strings.Repeat("a", 64)
	put(swapped, secret)
	size := len(secret)
	for name, ref := range map[string]ImageRef{
		"parent":    {SHA256: "../secret", Bytes: size},
		"absolute":  {SHA256: outside, Bytes: size},
		"empty":     {},
		"missing":   {SHA256: strings.Repeat("0", 64), Bytes: size},
		"swapped":   {SHA256: swapped, Bytes: size},
		"uppercase": {SHA256: strings.ToUpper(good.SHA256), Bytes: good.Bytes},
		"size":      {SHA256: good.SHA256, Bytes: 1},
	} {
		if _, _, ok := loadImage(imageDir(st.ws), ref); ok {
			t.Errorf("%s: opened", name)
		}
	}
	st.tr.Append(TranscriptEntry{Role: model.RoleTool, Content: "x", Images: []ImageRef{{SHA256: "../secret", Bytes: size, Width: -5, Height: 1 << 60}}})
	st.tr.Append(TranscriptEntry{Role: model.RoleAssistant, Content: "y", Images: []ImageRef{good}})
	st.tr.Append(TranscriptEntry{Role: model.RoleUser, Content: "z", Images: []ImageRef{good}})
	msgs := st.messages()
	if len(msgs[0].Images) != 1 || msgs[0].Images[0].Data != base64.StdEncoding.EncodeToString(data) || msgs[0].Images[0].MediaType != "image/png" {
		t.Errorf("the real image: %v", msgs[0])
	}
	if len(msgs[1].Images) != 0 || msgs[1].Content != "x\n"+ImageGoneText {
		t.Errorf("a forged one: %+v", msgs[1])
	}
	if len(msgs[2].Images) != 0 || len(msgs[3].Images) != 1 {
		t.Error("only tool results and prompts carry images")
	}
}

// S73-7: the 21st image drops ten, and the next nine drop no more.
func TestOldImagesAreDropped(t *testing.T) {
	st := imageState(t)
	for n := 1; n <= 31; n++ {
		st.addImage(t, pngOf(t, n, 1))
		dropped, sent := 0, 0
		for _, m := range st.messages() {
			dropped += strings.Count(m.Content, imageDroppedText)
			sent += len(m.Images)
		}
		want := 0
		switch {
		case n > 30:
			want = 20
		case n > 20:
			want = 10
		}
		if dropped != want || sent != n-want {
			t.Fatalf("%d images: %d dropped, %d sent, want %d dropped", n, dropped, sent, want)
		}
	}
	if len(st.images) != 11 {
		t.Errorf("%d images held in memory", len(st.images))
	}
	// Large ones reach the limit on bytes first; the newest always goes.
	big := ImageRef{Bytes: MaxImageBytes}
	if n := firstSentImage([]ImageRef{big, big, big, big}); n != 0 {
		t.Errorf("four of the largest: %d dropped", n)
	}
	if n := firstSentImage([]ImageRef{big, big, big, big, big}); n != 3 {
		t.Errorf("five of the largest: %d dropped", n)
	}
	if n := firstSentImage([]ImageRef{{Bytes: 1 << 40}}); n != 0 {
		t.Errorf("a single one: %d dropped", n)
	}
}

// S73-7: images count where bytes stand in for tokens, not in the file.
func TestImageEstimates(t *testing.T) {
	for _, c := range []struct{ w, h, want int }{{28, 28, 1}, {29, 28, 2}, {1280, 720, 46 * 26}, {8000, 8000, 4784}, {-1, 1 << 60, 286}} {
		if n := (ImageRef{Width: c.w, Height: c.h}).tokens(); n != c.want {
			t.Errorf("%d×%d: %d tokens, want %d", c.w, c.h, n, c.want)
		}
	}
	st := imageState(t)
	st.addImage(t, pngOf(t, 1280, 720))
	if n := st.tr.ImageBytes(); n != 4*46*26 {
		t.Errorf("ImageBytes = %d", n)
	}
	if n := st.tr.Size(); n > 600 {
		t.Errorf("an entry with an image takes %d bytes in the transcript", n)
	}
	// An image as the newest entry is weighed when compaction keeps some.
	entries := append([]TranscriptEntry{{Role: model.RoleUser, Content: "a"}, {Role: model.RoleAssistant, ToolCalls: []model.ToolCall{{ID: "c"}}}}, st.tr.Entries()...)
	if at := keepFrom(entries, 1000); at != 3 {
		t.Errorf("kept from %d: the image is worth more than 1000 tokens", at)
	}
	if at := keepFrom(entries, 1500); at > 1 {
		t.Errorf("kept from %d: there is room for the image", at)
	}
	if s := renderForSummary(st.tr.Entries()); strings.Contains(s, "sha256") || len(s) > 100 {
		t.Errorf("the summary request: %s", s)
	}
}

// A transcript with images is read back as it was written, by the fast path.
func TestTranscriptKeepsImages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "transcript.json")
	tr := NewTranscript(path)
	ref := ImageRef{SHA256: strings.Repeat("b", 64), MediaType: "image/png", Width: 1, Height: 2, Bytes: 3}
	tr.Append(TranscriptEntry{Role: model.RoleTool, Content: "r", Images: []ImageRef{ref, ref}})
	tr.Append(TranscriptEntry{Role: model.RoleUser, Content: "u"})
	if err := tr.Save(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if splitEntries(data, 2) == nil {
		t.Error("the file is not split without encoding it again")
	}
	back := NewTranscript(path)
	if err := back.Load(); err != nil {
		t.Fatal(err)
	}
	if e := back.Entries(); len(e) != 2 || len(e[0].Images) != 2 || e[0].Images[1] != ref || back.Size() != len(data) {
		t.Errorf("read back: %+v", e)
	}
}

func TestCopyImages(t *testing.T) {
	st := imageState(t)
	ref := st.addImage(t, pngOf(t, 4, 4))
	raw, _ := json.Marshal(st.tr.Entries())
	var entries []map[string]any
	_ = json.Unmarshal(raw, &entries)
	entries = append(entries, map[string]any{"role": "tool", "images": []any{map[string]any{"sha256": "../x"}}}, map[string]any{"role": "tool", "images": "no"})
	to := t.TempDir()
	if err := CopyImages(filepath.Dir(imageDir(st.ws)), to, entries); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := loadImage(filepath.Join(to, "images"), ref); !ok {
		t.Error("the image was not copied")
	}
}
