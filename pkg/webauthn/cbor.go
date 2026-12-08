package webauthn

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"unicode/utf8"
)

const (
	maxCBORInput         = 65536
	maxCBORDepth         = 8
	maxCBORCollectionLen = 256
)

// MapEntry holds a single CBOR map key-value pair.
type MapEntry struct {
	Key   any
	Value any
}

// Map represents a decoded CBOR map supporting both text-string and integer keys (as used in WebAuthn and COSE).
type Map struct {
	Entries []MapEntry
}

// GetString returns the value associated with a text-string key.
func (m *Map) GetString(key string) (any, bool) {
	if m == nil {
		return nil, false
	}
	for _, e := range m.Entries {
		if s, ok := e.Key.(string); ok && s == key {
			return e.Value, true
		}
	}
	return nil, false
}

// GetInt returns the value associated with a signed integer key.
func (m *Map) GetInt(key int64) (any, bool) {
	if m == nil {
		return nil, false
	}
	for _, e := range m.Entries {
		if n, ok := asInt64(e.Key); ok && n == key {
			return e.Value, true
		}
	}
	return nil, false
}

func asInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case uint64:
		if n <= math.MaxInt64 {
			return int64(n), true
		}
		return 0, false
	default:
		return 0, false
	}
}

// DecodeFirst decodes a single RFC 8949 CBOR data item from the prefix of data and returns the item and bytes consumed.
func DecodeFirst(data []byte) (any, int, error) {
	if len(data) == 0 {
		return nil, 0, errors.New("cbor: empty input")
	}
	if len(data) > maxCBORInput {
		return nil, 0, errors.New("cbor: input exceeds maximum allowed size")
	}
	d := &cborDecoder{buf: data}
	val, err := d.decode(0)
	if err != nil {
		return nil, 0, err
	}
	return val, d.pos, nil
}

// DecodeExact decodes a single RFC 8949 CBOR data item and verifies no trailing bytes remain.
func DecodeExact(data []byte) (any, error) {
	val, n, err := DecodeFirst(data)
	if err != nil {
		return nil, err
	}
	if n != len(data) {
		return nil, fmt.Errorf("cbor: unexpected %d trailing bytes", len(data)-n)
	}
	return val, nil
}

type cborDecoder struct {
	buf []byte
	pos int
}

func (d *cborDecoder) readUint(addInfo byte) (uint64, error) {
	switch {
	case addInfo < 24:
		return uint64(addInfo), nil
	case addInfo == 24:
		if d.pos+1 > len(d.buf) {
			return 0, errors.New("cbor: truncated 1-byte argument")
		}
		v := uint64(d.buf[d.pos])
		d.pos++
		return v, nil
	case addInfo == 25:
		if d.pos+2 > len(d.buf) {
			return 0, errors.New("cbor: truncated 2-byte argument")
		}
		v := uint64(binary.BigEndian.Uint16(d.buf[d.pos : d.pos+2]))
		d.pos += 2
		return v, nil
	case addInfo == 26:
		if d.pos+4 > len(d.buf) {
			return 0, errors.New("cbor: truncated 4-byte argument")
		}
		v := uint64(binary.BigEndian.Uint32(d.buf[d.pos : d.pos+4]))
		d.pos += 4
		return v, nil
	case addInfo == 27:
		if d.pos+8 > len(d.buf) {
			return 0, errors.New("cbor: truncated 8-byte argument")
		}
		v := binary.BigEndian.Uint64(d.buf[d.pos : d.pos+8])
		d.pos += 8
		return v, nil
	case addInfo == 31:
		return 0, errors.New("cbor: indefinite-length items are not supported")
	default:
		return 0, fmt.Errorf("cbor: invalid additional info %d", addInfo)
	}
}

func (d *cborDecoder) decode(depth int) (any, error) {
	if depth > maxCBORDepth {
		return nil, errors.New("cbor: maximum nesting depth exceeded")
	}
	if d.pos >= len(d.buf) {
		return nil, errors.New("cbor: unexpected EOF")
	}
	ib := d.buf[d.pos]
	d.pos++
	major := ib >> 5
	addInfo := ib & 0x1f

	switch major {
	case 0: // unsigned integer
		u, err := d.readUint(addInfo)
		if err != nil {
			return nil, err
		}
		if u <= math.MaxInt64 {
			return int64(u), nil
		}
		return u, nil
	case 1: // negative integer (-1 - arg)
		u, err := d.readUint(addInfo)
		if err != nil {
			return nil, err
		}
		if u > math.MaxInt64 {
			return nil, errors.New("cbor: negative integer underflow")
		}
		return -1 - int64(u), nil
	case 2: // byte string
		n, err := d.readUint(addInfo)
		if err != nil {
			return nil, err
		}
		if n > uint64(len(d.buf)-d.pos) {
			return nil, errors.New("cbor: byte string length out of bounds")
		}
		out := make([]byte, int(n))
		copy(out, d.buf[d.pos:d.pos+int(n)])
		d.pos += int(n)
		return out, nil
	case 3: // UTF-8 text string
		n, err := d.readUint(addInfo)
		if err != nil {
			return nil, err
		}
		if n > uint64(len(d.buf)-d.pos) {
			return nil, errors.New("cbor: text string length out of bounds")
		}
		raw := d.buf[d.pos : d.pos+int(n)]
		if !utf8.Valid(raw) {
			return nil, errors.New("cbor: invalid UTF-8 text string")
		}
		d.pos += int(n)
		return string(raw), nil
	case 4: // array
		n, err := d.readUint(addInfo)
		if err != nil {
			return nil, err
		}
		if n > maxCBORCollectionLen {
			return nil, errors.New("cbor: array exceeds maximum length")
		}
		arr := make([]any, int(n))
		for i := 0; i < int(n); i++ {
			item, err := d.decode(depth + 1)
			if err != nil {
				return nil, err
			}
			arr[i] = item
		}
		return arr, nil
	case 5: // map
		n, err := d.readUint(addInfo)
		if err != nil {
			return nil, err
		}
		if n > maxCBORCollectionLen {
			return nil, errors.New("cbor: map exceeds maximum length")
		}
		m := &Map{Entries: make([]MapEntry, 0, int(n))}
		for i := 0; i < int(n); i++ {
			k, err := d.decode(depth + 1)
			if err != nil {
				return nil, err
			}
			v, err := d.decode(depth + 1)
			if err != nil {
				return nil, err
			}
			m.Entries = append(m.Entries, MapEntry{Key: k, Value: v})
		}
		return m, nil
	case 6: // semantic tag: consume tag number and decode tagged item
		if _, err := d.readUint(addInfo); err != nil {
			return nil, err
		}
		return d.decode(depth + 1)
	case 7: // simple values and floats
		switch {
		case addInfo == 20:
			return false, nil
		case addInfo == 21:
			return true, nil
		case addInfo == 22, addInfo == 23:
			return nil, nil
		case addInfo == 24:
			if d.pos+1 > len(d.buf) {
				return nil, errors.New("cbor: truncated simple value")
			}
			v := d.buf[d.pos]
			d.pos++
			return v, nil
		case addInfo == 25:
			if d.pos+2 > len(d.buf) {
				return nil, errors.New("cbor: truncated float16")
			}
			d.pos += 2
			return float64(0), nil
		case addInfo == 26:
			if d.pos+4 > len(d.buf) {
				return nil, errors.New("cbor: truncated float32")
			}
			bits := binary.BigEndian.Uint32(d.buf[d.pos : d.pos+4])
			d.pos += 4
			return float64(math.Float32frombits(bits)), nil
		case addInfo == 27:
			if d.pos+8 > len(d.buf) {
				return nil, errors.New("cbor: truncated float64")
			}
			bits := binary.BigEndian.Uint64(d.buf[d.pos : d.pos+8])
			d.pos += 8
			return math.Float64frombits(bits), nil
		default:
			return nil, fmt.Errorf("cbor: unsupported simple value %d", addInfo)
		}
	default:
		return nil, fmt.Errorf("cbor: unknown major type %d", major)
	}
}
