package runtime

import (
	"encoding/binary"
	"hash/crc32"
)

// damaged reports whether r, read from the header of data, is no picture that
// can be sent. Only of a PNG is it known in full.
func damaged(data []byte, r ImageRef) bool {
	return r.Width <= 0 || r.Height <= 0 || r.MediaType == "image/png" && !wholePNG(data)
}

// wholePNG reports whether the parts of a PNG that make the picture are all
// there and have their checksums. A provider refuses a damaged one, and with
// it every later request of the conversation.
func wholePNG(data []byte) bool {
	pixels := false
	for at := 8; at+12 <= len(data); {
		n := int64(binary.BigEndian.Uint32(data[at:]))
		if n > int64(len(data)-at-12) {
			return false
		}
		end := at + 8 + int(n)
		kind := string(data[at+4 : at+8])
		// A small first letter: decoders do without that part.
		if kind[0]&0x20 == 0 && crc32.ChecksumIEEE(data[at+4:end]) != binary.BigEndian.Uint32(data[end:]) {
			return false
		}
		switch kind {
		case "IDAT":
			pixels = true
		case "IEND":
			return pixels
		}
		at = end + 4
	}
	return false
}
