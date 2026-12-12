package apk

import (
	"errors"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const noString = 0xffffffff

var errStringPool = errors.New("malformed binary XML string pool")

type stringPool struct {
	offsets []byte
	data    []byte
	utf8    bool
}

func parseStringPool(c chunk) (stringPool, error) {
	if c.header < 28 {
		return stringPool{}, errStringPool
	}
	b := c.data
	count, styles := u32(b[8:]), u32(b[12:])
	start, styleStart := u32(b[20:]), u32(b[24:])
	tableEnd := uint64(c.header) + 4*(uint64(count)+uint64(styles))
	if tableEnd > uint64(start) || start > uint32(len(b)) || styles > count {
		return stringPool{}, errStringPool
	}
	end := uint32(len(b))
	if styles != 0 {
		if styleStart < start || styleStart > end || styleStart%4 != 0 {
			return stringPool{}, errStringPool
		}
		end = styleStart
	} else if styleStart != 0 {
		return stringPool{}, errStringPool
	}

	p := stringPool{b[c.header : c.header+4*int(count)], b[start:end], u32(b[16:])&0x100 != 0}
	for i := 0; i < len(p.offsets); i += 4 {
		off := u32(p.offsets[i:])
		if off >= uint32(len(p.data)) || (!p.utf8 && off%2 != 0) {
			return stringPool{}, errStringPool
		}
	}
	// Styles aren't used by manifest metadata. Check the offset table, but
	// don't read or interpret spans.
	for i := c.header + len(p.offsets); i < int(tableEnd); i += 4 {
		off := u32(b[i:])
		if off != noString && (off%4 != 0 || uint64(off)+12 > uint64(len(b))-uint64(end)) {
			return stringPool{}, errStringPool
		}
	}
	return p, nil
}

func (p stringPool) valid(index uint32) bool {
	return index < uint32(len(p.offsets)/4)
}

func (p stringPool) optional(index uint32) bool {
	return index == noString || p.valid(index)
}

// text returns an empty string when the encoded UTF-16 length exceeds maxUnits.
// A negative maxUnits decodes the whole string. The limit keeps lookups of
// fixed XML names cheap even when many attributes share a large pool entry.
func (p stringPool) text(index uint32, maxUnits int) (string, error) {
	if !p.valid(index) {
		return "", errStringPool
	}
	b := p.data[u32(p.offsets[4*int(index):]):]
	if p.utf8 {
		units, b := length8(b)
		size, b := length8(b)
		if units < 0 || size < 0 || size >= len(b) || b[size] != 0 || size > 3*units {
			return "", errStringPool
		}
		if maxUnits >= 0 && units > maxUnits {
			return "", nil
		}
		s := string(b[:size])
		for rest := s; rest != ""; {
			r, n := utf8.DecodeRuneInString(rest)
			if r == utf8.RuneError && n == 1 {
				return "", errStringPool
			}
			units--
			if r > 0xffff {
				units--
			}
			rest = rest[n:]
		}
		if units != 0 {
			return "", errStringPool
		}
		return s, nil
	}

	if len(b) < 2 {
		return "", errStringPool
	}
	units := uint32(u16(b))
	b = b[2:]
	if units&0x8000 != 0 {
		if len(b) < 2 {
			return "", errStringPool
		}
		units = (units&0x7fff)<<16 | uint32(u16(b))
		b = b[2:]
	}
	if uint64(units)*2+2 > uint64(len(b)) || u16(b[2*int(units):]) != 0 {
		return "", errStringPool
	}
	if maxUnits >= 0 && units > uint32(maxUnits) {
		return "", nil
	}
	var s strings.Builder
	for b = b[:2*int(units)]; len(b) > 0; {
		r := rune(u16(b))
		b = b[2:]
		if utf16.IsSurrogate(r) {
			if len(b) < 2 {
				return "", errStringPool
			}
			r = utf16.DecodeRune(r, rune(u16(b)))
			if r == utf8.RuneError {
				return "", errStringPool
			}
			b = b[2:]
		}
		s.WriteRune(r)
	}
	return s.String(), nil
}

func length8(b []byte) (int, []byte) {
	if len(b) == 0 {
		return -1, nil
	}
	if b[0]&0x80 == 0 {
		return int(b[0]), b[1:]
	}
	if len(b) < 2 {
		return -1, nil
	}
	return int(b[0]&0x7f)<<8 | int(b[1]), b[2:]
}
