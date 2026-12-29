package runtime

// Pictures over the limits are made smaller (card P29): a photo of a phone or
// a screenshot of a large display. GIF and WebP pictures are not: Go's
// standard library has no WebP, and reading GIF would add 25 KB for little.

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"runtime/debug"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/errs"
)

const (
	// MaxPictureBytes is how large a file may be that is made smaller.
	MaxPictureBytes = 32 << 20
	// maxDecodedBytes bounds the memory one picture takes meanwhile: a small
	// file can hold a huge picture. It is enough for 50 megapixels of PNG,
	// more of a JPEG photo.
	maxDecodedBytes = 200 << 20
	// shrunkSide is the longest side afterwards. The providers make what is
	// larger smaller themselves, so more pixels would show the model nothing.
	shrunkSide = 2576
)

// shrinking lets one picture at a time take the memory.
var shrinking sync.Mutex

// tooLarge is why a picture over the limits cannot be made smaller here, nil
// when it can. over is what describeImage says.
func tooLarge(data []byte, ref ImageRef, over error) error {
	switch {
	case ref.Width <= 0 || ref.Height <= 0:
		return over
	case ref.MediaType == "image/webp" || ref.MediaType == "image/gif":
		why, _, _ := strings.Cut(over.Error(), ";")
		return errs.Errorf("%s, and only PNG and JPEG images are made smaller here; %s", why, smallerCopy)
	case len(data) > MaxPictureBytes || decodedBytes(data, ref) > maxDecodedBytes:
		return errs.Errorf("the image is too large to be made smaller here (%d×%d, %s); %s", ref.Width, ref.Height, humanBytes(ref.Bytes), smallerCopy)
	case damaged(data, ref):
		return over
	}
	return nil
}

// fitImage describes data, a picture, and makes it smaller when it is over
// the limits; ref.From then says what it was. out is what to keep and send.
func fitImage(data []byte) (out []byte, ref ImageRef, err error) {
	ref, err = describeImage(data)
	if err == nil {
		return data, ref, nil
	}
	if err := tooLarge(data, ref, err); err != nil {
		return nil, ref, err
	}
	was := fmt.Sprintf("%d×%d, %s", ref.Width, ref.Height, humanBytes(ref.Bytes))
	if out, err = shrink(data, ref); err != nil {
		return nil, ref, errs.Errorf("the image is too large and cannot be made smaller: %w; %s", err, smallerCopy)
	}
	if ref, err = describeImage(out); err != nil {
		return nil, ref, err
	}
	ref.From = was
	return out, ref, nil
}

// decodedBytes is about what decoding takes, from the header alone.
func decodedBytes(data []byte, ref ImageRef) int64 {
	px := int64(ref.Width) * int64(ref.Height)
	if px > maxDecodedBytes {
		return px // more of it would not fit in the number
	}
	switch ref.MediaType {
	case "image/png":
		n := px * 4
		if len(data) > 28 {
			if data[24] == 16 {
				n = px * 8
			}
			if data[28] != 0 { // interlaced: the passes are pictures too
				n *= 2
			}
		}
		return n
	}
	if frame, _ := jpegHeader(data); frame != 0xc0 && frame != 0xc1 {
		return px * 15 // progressive: it keeps the coefficients until the end
	}
	return px * 3
}

// jpegHeader is the kind of the first frame, and how the camera was held
// (Exif orientation, 1 to 8; 1 when it says nothing).
func jpegHeader(data []byte) (frame byte, turned int) {
	be := binary.BigEndian
	turned = 1
	for i := 2; i+4 <= len(data) && data[i] == 0xff; {
		m := data[i+1]
		if m == 0xff { // padding
			i++
			continue
		}
		if m >= 0xc0 && m <= 0xcf && m != 0xc4 && m != 0xc8 && m != 0xcc {
			return m, turned
		}
		n := max(2, int(be.Uint16(data[i+2:])))
		if part := data[i+4 : min(len(data), max(i+4, i+2+n))]; m == 0xe1 && bytes.HasPrefix(part, []byte("Exif\x00\x00")) {
			turned = exifTurn(part[6:])
		}
		i += 2 + n
	}
	return 0, turned
}

func exifTurn(b []byte) int {
	if len(b) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.BigEndian
	if b[0] == 'I' {
		order = binary.LittleEndian
	}
	at := int64(order.Uint32(b[4:]))
	if at+2 > int64(len(b)) {
		return 1
	}
	for e := b[at+2:]; len(e) >= 12; e = e[12:] {
		if order.Uint16(e) == 0x112 {
			if v := int(order.Uint16(e[8:])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
		if order.Uint16(e) > 0x112 { // they are in order
			return 1
		}
	}
	return 1
}

// shrink decodes data and writes a picture within the limits.
func shrink(data []byte, ref ImageRef) (_ []byte, err error) {
	shrinking.Lock()
	defer shrinking.Unlock()
	defer func() {
		// A decoder that a damaged file makes panic must not end the daemon.
		if v := recover(); v != nil {
			err = errs.Errorf("it is damaged")
		}
		if decodedBytes(data, ref) > 32<<20 {
			debug.FreeOSMemory()
		}
	}()
	var img image.Image
	turned := 1
	r := bytes.NewReader(data)
	switch ref.MediaType {
	case "image/png":
		img, err = png.Decode(r)
	case "image/jpeg":
		_, turned = jpegHeader(data)
		img, err = jpeg.Decode(r)
	}
	if err != nil {
		return nil, err
	}
	small := scaled(img, turned)
	img = nil
	var b bytes.Buffer
	if ref.MediaType != "image/jpeg" { // text and lines stay sharp
		writePNG(&b, small)
		if b.Len() <= MaxImageBytes {
			return b.Bytes(), nil
		}
		onWhite(small)
	}
	for _, quality := range []int{85, 60, 30} {
		b.Reset()
		if err := jpeg.Encode(&b, small, &jpeg.Options{Quality: quality}); err != nil {
			return nil, err
		}
		if b.Len() <= MaxImageBytes {
			return b.Bytes(), nil
		}
	}
	return nil, errs.Errorf("it stays over %s", humanBytes(MaxImageBytes))
}

// scaled is img with its longer side at most shrunkSide, turned upright. Each
// new pixel is the average of the area it covers.
func scaled(img image.Image, turned int) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	nw, nh := w, h
	if long := max(w, h); long > shrunkSide {
		nw, nh = max(1, w*shrunkSide/long), max(1, h*shrunkSide/long)
	}
	ow, oh := nw, nh
	if turned >= 5 {
		ow, oh = nh, nw
	}
	out := image.NewRGBA(image.Rect(0, 0, ow, oh))
	at := pixels(img)
	// One old pixel is nw wide and one new one w, so all shares are whole.
	sum, line := make([][4]uint64, nw), make([][4]uint64, nw)
	area := uint64(w) * uint64(h)
	flush := func(y int) {
		for x := range sum {
			i := out.PixOffset(place(turned, x, y, nw, nh))
			for c := range 4 {
				out.Pix[i+c] = uint8((sum[x][c] + area/2) / area >> 8)
			}
		}
		clear(sum)
	}
	for y := range h {
		clear(line)
		for x := range w {
			p := at(b.Min.X+x, b.Min.Y+y)
			v := [4]uint64{uint64(p.R), uint64(p.G), uint64(p.B), uint64(p.A)}
			for from, to := x*nw, (x+1)*nw; from < to; {
				cell := from / w
				end := min(to, (cell+1)*w)
				for c := range 4 {
					line[cell][c] += v[c] * uint64(end-from)
				}
				from = end
			}
		}
		for from, to := y*nh, (y+1)*nh; from < to; {
			cell := from / h
			end := min(to, (cell+1)*h)
			for x := range line {
				for c := range 4 {
					sum[x][c] += line[x][c] * uint64(end-from)
				}
			}
			if from = end; end == (cell+1)*h {
				flush(cell)
			}
		}
	}
	return out
}

// pixels reads img without an allocation for each pixel.
func pixels(img image.Image) func(x, y int) color.RGBA64 {
	if p, ok := img.(image.RGBA64Image); ok {
		return p.RGBA64At
	}
	return func(x, y int) color.RGBA64 { return color.RGBA64Model.Convert(img.At(x, y)).(color.RGBA64) }
}

// place is where the pixel x, y of a w×h picture belongs once it is upright.
func place(turned, x, y, w, h int) (int, int) {
	switch turned {
	case 2:
		return w - 1 - x, y
	case 3:
		return w - 1 - x, h - 1 - y
	case 4:
		return x, h - 1 - y
	case 5:
		return y, x
	case 6:
		return h - 1 - y, x
	case 7:
		return h - 1 - y, w - 1 - x
	case 8:
		return y, w - 1 - x
	}
	return x, y
}

// writePNG is a plain PNG encoder: the one of the standard library adds 28 KB
// for the kinds of pictures that are none here.
func writePNG(b *bytes.Buffer, m *image.RGBA) {
	be := binary.BigEndian
	w, h := m.Rect.Dx(), m.Rect.Dy()
	chunk := func(kind string, write func()) {
		at := b.Len()
		b.WriteString("\x00\x00\x00\x00" + kind)
		write()
		data := b.Bytes()[at:]
		be.PutUint32(data, uint32(len(data)-8))
		sum := crc32.ChecksumIEEE(data[4:])
		b.Write(be.AppendUint32(nil, sum))
	}
	b.WriteString("\x89PNG\r\n\x1a\n")
	chunk("IHDR", func() {
		b.Write(be.AppendUint32(be.AppendUint32(nil, uint32(w)), uint32(h)))
		b.WriteString("\x08\x06\x00\x00\x00") // 8 bits, RGBA
	})
	chunk("IDAT", func() {
		z := zlib.NewWriter(b)
		line := make([]byte, 1+4*w)
		line[0] = 1 // each byte less the one of the pixel before
		for y := range h {
			var last [4]byte
			for i, p := range m.Pix[y*m.Stride:][:4*w] {
				if a := m.Pix[y*m.Stride+i|3]; a != 0 && i&3 != 3 { // PNG has the colours without their share
					p = byte(min(255, (int(p)*255+int(a)/2)/int(a)))
				}
				line[1+i], last[i&3] = p-last[i&3], p
			}
			_, _ = z.Write(line)
		}
		_ = z.Close()
	})
	chunk("IEND", func() {})
}

// onWhite fills what is transparent, which JPEG has not.
func onWhite(m *image.RGBA) {
	for i := 0; i < len(m.Pix); i += 4 {
		rest := 255 - m.Pix[i+3]
		for c := range 4 {
			m.Pix[i+c] += rest
		}
	}
}
