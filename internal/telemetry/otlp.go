package telemetry

// The part of OTLP that is needed, written by hand (docs/monitoring.md says
// why). A request is built once as a tree of numbered and named fields and
// then written as protobuf or as OTLP's JSON.

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// field is one field of a protobuf message: its number, and its name in JSON.
type field struct {
	num  int
	name string
	v    any // message, []message, string, bool, float64, fixed, integer or enum
}

type (
	message []field
	fixed   uint64 // fixed64
	integer int64  // int64
	enum    int
)

// Attr is an attribute. V is a string, bool, int64, int or float64.
type Attr struct {
	K string
	V any
}

func attributes(num int, attrs []Attr) field {
	list := make([]message, 0, len(attrs))
	for _, a := range attrs {
		list = append(list, message{{1, "key", a.K}, {2, "value", anyValue(a.V)}})
	}
	return field{num, "attributes", list}
}

func anyValue(v any) message {
	switch v := v.(type) {
	case bool:
		return message{{2, "boolValue", v}}
	case int:
		return message{{3, "intValue", integer(v)}}
	case int64:
		return message{{3, "intValue", integer(v)}}
	case float64:
		return message{{4, "doubleValue", v}}
	}
	s, _ := v.(string)
	return message{{1, "stringValue", s}}
}

// appendProto writes m in protobuf's wire format.
func appendProto(b []byte, m message) []byte {
	const varint, bits64, bytes = 0, 1, 2
	tag := func(num, wire int) { b = binary.AppendUvarint(b, uint64(num)<<3|uint64(wire)) }
	put := func(num int, data []byte) {
		tag(num, bytes)
		b = append(binary.AppendUvarint(b, uint64(len(data))), data...)
	}
	for _, f := range m {
		switch v := f.v.(type) {
		case message:
			put(f.num, appendProto(nil, v))
		case []message:
			for _, one := range v {
				put(f.num, appendProto(nil, one))
			}
		case string:
			put(f.num, []byte(strings.ToValidUTF8(v, "\uFFFD")))
		case bool:
			tag(f.num, varint)
			if v {
				b = append(b, 1)
			} else {
				b = append(b, 0)
			}
		case integer:
			tag(f.num, varint)
			b = binary.AppendUvarint(b, uint64(v))
		case enum:
			tag(f.num, varint)
			b = binary.AppendUvarint(b, uint64(v))
		case fixed:
			tag(f.num, bits64)
			b = binary.LittleEndian.AppendUint64(b, uint64(v))
		case float64:
			tag(f.num, bits64)
			b = binary.LittleEndian.AppendUint64(b, math.Float64bits(v))
		}
	}
	return b
}

// appendJSON writes m as OTLP's JSON: 64-bit integers are strings and enums
// are numbers.
func appendJSON(b []byte, m message) []byte {
	b = append(b, '{')
	for i, f := range m {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(strconv.AppendQuote(b, f.name), ':')
		switch v := f.v.(type) {
		case message:
			b = appendJSON(b, v)
		case []message:
			b = append(b, '[')
			for i, one := range v {
				if i > 0 {
					b = append(b, ',')
				}
				b = appendJSON(b, one)
			}
			b = append(b, ']')
		case integer:
			b = strconv.AppendQuote(b, strconv.FormatInt(int64(v), 10))
		case fixed:
			b = strconv.AppendQuote(b, strconv.FormatUint(uint64(v), 10))
		case enum:
			b = strconv.AppendInt(b, int64(v), 10)
		default: // string, bool, float64
			text, _ := json.Marshal(v)
			b = append(b, text...)
		}
	}
	return append(b, '}')
}
