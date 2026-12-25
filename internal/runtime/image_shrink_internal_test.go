package runtime

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	goruntime "runtime"
	"strings"
	"testing"
)

// quarters is a picture with a colour in each quarter: red, green, blue and
// nothing, which is transparent.
func quarters(w, h int) *image.NRGBA {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i, c := range []color.NRGBA{{255, 0, 0, 255}, {0, 255, 0, 255}, {0, 0, 255, 255}} {
		x, y := i%2*w/2, i/2*h/2
		draw.Draw(m, image.Rect(x, y, x+(w+1)/2, y+(h+1)/2), image.NewUniform(c), image.Point{}, draw.Src)
	}
	return m
}

func encoded(t testing.TB, m image.Image, kind string) []byte {
	t.Helper()
	var b bytes.Buffer
	var err error
	switch kind {
	case "png":
		err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, m)
	case "jpeg":
		err = jpeg.Encode(&b, m, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// corners says which colours the quarters of a picture have, row by row.
func corners(t *testing.T, data []byte) string {
	t.Helper()
	m, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	out, b := "", m.Bounds()
	for i := range 4 {
		r, g, bl, a := m.At(b.Dx()/4+i%2*b.Dx()/2, b.Dy()/4+i/2*b.Dy()/2).RGBA()
		switch {
		case a < 0x100:
			out += "-"
		case r > 0xe000 && g > 0xe000 && bl > 0xe000:
			out += "w"
		case r > 0xe000:
			out += "r"
		case g > 0xe000:
			out += "g"
		case bl > 0xe000:
			out += "b"
		default:
			out += "?"
		}
	}
	return out
}

// withExif puts how the camera was held behind the start of a JPEG file.
func withExif(data []byte, turned byte) []byte {
	ifd := append([]byte("Exif\x00\x00MM\x00*\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00"), turned, 0, 0, 0, 0, 0, 0)
	part := binary.BigEndian.AppendUint16([]byte{0xff, 0xd8, 0xff, 0xe1}, uint16(len(ifd)+2))
	return append(append(part, ifd...), data[2:]...)
}

func TestLargePicturesAreMadeSmaller(t *testing.T) {
	noise := image.NewRGBA(image.Rect(0, 0, 1400, 1000))
	r := rand.New(rand.NewPCG(1, 2))
	for i := range noise.Pix {
		noise.Pix[i] = byte(r.Uint32()) | byte(255*(i%4/3))
	}
	photo := encoded(t, quarters(8200, 200), "jpeg")
	for name, c := range map[string]struct {
		data             []byte
		kind, look, from string
		w, h             int
	}{
		"png":               {encoded(t, quarters(9000, 100), "png"), "image/png", "rgb-", "9000×100, ", 2576, 28},
		"jpeg":              {photo, "image/jpeg", "rgbw", "8200×200, ", 2576, 62},
		"jpeg, held right":  {withExif(photo, 6), "image/jpeg", "brwg", "8200×200, ", 62, 2576},
		"jpeg, held left":   {withExif(photo, 8), "image/jpeg", "gwrb", "8200×200, ", 62, 2576},
		"jpeg, upside":      {withExif(photo, 3), "image/jpeg", "wbgr", "8200×200, ", 2576, 62},
		"png of many bytes": {append(encoded(t, noise, "png"), make([]byte, 3)...), "image/jpeg", "", "1400×1000, ", 1400, 1000},
	} {
		out, ref, err := fitImage(c.data)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if ref.MediaType != c.kind || ref.Width != c.w || ref.Height != c.h || !strings.HasPrefix(ref.From, c.from) || len(out) > MaxImageBytes || ref.Bytes != len(out) {
			t.Errorf("%s: %+v, %d bytes", name, ref, len(out))
		}
		if look := ""; c.look != "" {
			// JPEG has no transparency; the encoder of the test paints black.
			if look = corners(t, out); strings.ReplaceAll(look, "?", "w") != c.look {
				t.Errorf("%s looks like %s, want %s", name, look, c.look)
			}
		}
		if !strings.Contains(ref.String(), "made smaller; it was "+c.from) {
			t.Errorf("%s: the model reads %q", name, ref)
		}
		if again, same, err := fitImage(out); err != nil || !bytes.Equal(again, out) || same.From != "" {
			t.Errorf("%s: changed again: %+v %v", name, same, err)
		}
	}
	// One within the limits stays as it is.
	small := encoded(t, quarters(3000, 30), "png")
	if out, ref, err := fitImage(small); err != nil || ref.From != "" || !bytes.Equal(out, small) {
		t.Errorf("a small one: %+v %v", ref, err)
	}
}

// pngHeader is the start of a PNG file of that size: enough to be refused.
func pngHeader(w, h uint32, depth byte) []byte {
	b := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR")
	b = binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(b, w), h)
	b = append(b, depth, 6, 0, 0, 0)
	return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b[12:]))
}

// What would take too much memory is refused by its header; nothing of it is
// decoded.
func TestPictureTooLargeToShrink(t *testing.T) {
	progressive := encoded(t, quarters(16, 16), "jpeg")
	i := bytes.Index(progressive, []byte{0xff, 0xc0})
	progressive[i+1] = 0xc2
	binary.BigEndian.PutUint16(progressive[i+5:], 5000)
	binary.BigEndian.PutUint16(progressive[i+7:], 8500)
	for name, c := range map[string]struct {
		data []byte
		want string
	}{
		"bomb":            {pngHeader(60_000, 60_000, 8), "too large to be made smaller here (60000×60000, "},
		"sides that wrap": {pngHeader(1<<31-1, 1<<31-1, 16), "too large to be made smaller"},
		"16 bits":         {pngHeader(9000, 4000, 16), "too large to be made smaller"},
		"progressive":     {progressive, "too large to be made smaller"},
		"many bytes":      {append(pngHeader(10, 10, 8), make([]byte, MaxPictureBytes)...), "too large to be made smaller"},
		"webp":            {webpOf("VP8X", 9000, 10), "limit is 8000 pixels a side, and only PNG and JPEG images are made smaller"},
		"gif":             {[]byte("GIF89a\x41\x1f\x05\x00\x00\x00"), "8001×5 and the limit is 8000 pixels a side, and only PNG and JPEG images"},
		"damaged":         {pngHeader(9000, 10, 8), "cannot be made smaller: "},
	} {
		var before, after goruntime.MemStats
		goruntime.ReadMemStats(&before)
		_, ref, err := fitImage(c.data)
		goruntime.ReadMemStats(&after)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %+v %v", name, ref, err)
		}
		if n := after.TotalAlloc - before.TotalAlloc; name != "damaged" && n > 1<<20 {
			t.Errorf("%s: %d bytes taken", name, n)
		}
	}
}

func FuzzShrink(f *testing.F) {
	f.Add(encoded(f, quarters(40, 30), "jpeg"))
	f.Add(withExif(encoded(f, quarters(40, 30), "jpeg"), 6))
	f.Fuzz(func(t *testing.T, data []byte) {
		ref := ImageRef{MediaType: imageKind(data), Bytes: len(data)}
		if ref.Width, ref.Height = imageSize(data); ref.Width > 0 && ref.Height > 0 && decodedBytes(data, ref) < 1<<20 {
			_, _ = shrink(data, ref)
		}
	})
}

// The standard library reads what writePNG wrote, pixel for pixel.
func TestWritePNG(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	pictures := map[string]func(i int) [4]byte{
		"empty rows": func(int) [4]byte { return [4]byte{} },
		"one colour": func(int) [4]byte { return [4]byte{200, 0, 255, 255} },
		"photo":      func(int) [4]byte { n := random.Uint32(); return [4]byte{byte(n), byte(n >> 8), byte(n >> 16), 255} },
		"see-through": func(i int) [4]byte { // each share of each colour
			a := i % 256
			return [4]byte{byte(random.IntN(a + 1)), byte(a), 0, byte(a)}
		},
		"some rows empty": func(i int) [4]byte {
			if i/256%2 == 0 {
				return [4]byte{}
			}
			return [4]byte{byte(i), byte(255 - i%256), 7, 255}
		},
	}
	for name, pixel := range pictures {
		for _, size := range []image.Point{{1, 1}, {1, 300}, {300, 1}, {256, 130}, {2576, 3}} {
			m := image.NewRGBA(image.Rectangle{Max: size})
			for i := 0; i < len(m.Pix); i += 4 {
				p := pixel(i / 4)
				copy(m.Pix[i:], p[:])
			}
			var b bytes.Buffer
			writePNG(&b, m)
			got, err := png.Decode(&b)
			if err != nil || got.Bounds() != m.Rect || b.Len() != 0 {
				t.Fatalf("%s %v: %v, %d bytes left", name, size, err, b.Len())
			}
			for i, back := 0, got.(*image.NRGBA).Pix; i < len(back); i += 4 {
				a := int(back[i+3])
				for c := range 3 { // PNG has the colours without their share
					back[i+c] = byte((int(back[i+c])*a + 127) / 255)
				}
				if !bytes.Equal(back[i:i+4], m.Pix[i:i+4]) {
					t.Fatalf("%s %v: pixel %d is %v, was %v", name, size, i/4, back[i:i+4], m.Pix[i:i+4])
				}
			}
		}
	}
}
