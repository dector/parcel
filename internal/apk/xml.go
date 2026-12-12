package apk

import (
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	stringPoolType = 0x0001
	xmlType        = 0x0003
	startNamespace = 0x0100
	endNamespace   = 0x0101
	startElement   = 0x0102
	endElement     = 0x0103
	cdata          = 0x0104
	resourceMap    = 0x0180

	androidNamespace = "http://schemas.android.com/apk/res/android"
)

var (
	u16 = binary.LittleEndian.Uint16
	u32 = binary.LittleEndian.Uint32

	errXML = errors.New("malformed binary XML")
)

type chunk struct {
	kind   uint16
	header int
	data   []byte
}

func readChunk(b []byte) (chunk, error) {
	if len(b) < 8 {
		return chunk{}, errXML
	}
	header, size := int(u16(b[2:])), u32(b[4:])
	if header < 8 || size < uint32(header) || uint64(size) > uint64(len(b)) || header%4 != 0 || size%4 != 0 {
		return chunk{}, errXML
	}
	return chunk{u16(b), header, b[:size]}, nil
}

type xmlName struct {
	ns, name uint32
}

func readName(b []byte) xmlName { return xmlName{u32(b), u32(b[4:])} }

func (n xmlName) valid(p stringPool) bool { return p.optional(n.ns) && p.valid(n.name) }

func parseManifest(b []byte) (Manifest, error) {
	outer, err := readChunk(b)
	if err != nil || outer.kind != xmlType || len(outer.data) != len(b) {
		return Manifest{}, errors.New("expected Android binary XML")
	}
	b = outer.data[outer.header:]
	poolChunk, err := readChunk(b)
	if err != nil || poolChunk.kind != stringPoolType {
		return Manifest{}, errStringPool
	}
	p, err := parseStringPool(poolChunk)
	if err != nil {
		return Manifest{}, err
	}
	b = b[len(poolChunk.data):]
	// The optional resource map is positional. Metadata is identified by its
	// XML name and namespace rather than by resource IDs.
	if len(b) >= 8 && u16(b) == resourceMap {
		c, err := readChunk(b)
		if err != nil || (len(c.data)-c.header)/4 > len(p.offsets)/4 {
			return Manifest{}, errXML
		}
		b = b[len(c.data):]
	}

	var m Manifest
	var seenRoot bool
	var elements []xmlName
	type namespace struct {
		binding xmlName // prefix and URI, not an element name
		depth   int
	}
	var namespaces []namespace
	for len(b) != 0 {
		c, err := readChunk(b)
		if err != nil || c.header < 16 || len(c.data)-c.header < 8 || !p.optional(u32(c.data[12:])) {
			return Manifest{}, errXML
		}
		b = b[len(c.data):]
		ext := c.data[c.header:]
		switch c.kind {
		case startNamespace, endNamespace:
			n := readName(ext)
			if !n.valid(p) {
				return Manifest{}, errXML
			}
			binding := namespace{n, len(elements)}
			if c.kind == startNamespace {
				namespaces = append(namespaces, binding)
			} else if len(namespaces) == 0 || namespaces[len(namespaces)-1] != binding {
				return Manifest{}, errXML
			} else {
				namespaces = namespaces[:len(namespaces)-1]
			}
		case startElement:
			n := readName(ext)
			if !n.valid(p) {
				return Manifest{}, errXML
			}
			attrs, stride, err := attributes(ext)
			if err != nil {
				return Manifest{}, err
			}
			root := len(elements) == 0
			if root {
				name, err := p.text(n.name, len("manifest"))
				if err != nil || seenRoot || n.ns != noString || name != "manifest" {
					return Manifest{}, errors.New("expected a single unnamespaced manifest root")
				}
				seenRoot = true
			}
			var metadata rootMetadata
			for len(attrs) > 0 {
				attr := attrs[:stride]
				attrs = attrs[stride:]
				n := readName(attr)
				if !n.valid(p) || !p.optional(u32(attr[8:])) || !validValue(p, attr[12:20]) {
					return Manifest{}, errXML
				}
				if root {
					if err := metadata.read(p, n, attr[15], u32(attr[16:])); err != nil {
						return Manifest{}, err
					}
				}
			}
			if root {
				m, err = metadata.manifest()
				if err != nil {
					return Manifest{}, err
				}
			}
			elements = append(elements, n)
		case endElement:
			depth := len(elements)
			if depth == 0 || elements[depth-1] != readName(ext) ||
				(len(namespaces) != 0 && namespaces[len(namespaces)-1].depth >= depth) {
				return Manifest{}, errXML
			}
			elements = elements[:depth-1]
		case cdata:
			if len(elements) == 0 || len(ext) < 12 || !p.valid(u32(ext)) || !validValue(p, ext[4:12]) {
				return Manifest{}, errXML
			}
		default:
			return Manifest{}, fmt.Errorf("unexpected binary XML chunk %#04x", c.kind)
		}
	}
	if !seenRoot || len(elements) != 0 || len(namespaces) != 0 {
		return Manifest{}, errXML
	}
	return m, nil
}

func attributes(ext []byte) ([]byte, int, error) {
	if len(ext) < 20 {
		return nil, 0, errXML
	}
	start, stride, count := int(u16(ext[8:])), int(u16(ext[10:])), int(u16(ext[12:]))
	if start < 20 || start > len(ext) || start%4 != 0 || stride < 20 || stride%4 != 0 || count > (len(ext)-start)/stride {
		return nil, 0, errXML
	}
	// The optional id, class and style indexes are one-based.
	for i := 14; i < 20; i += 2 {
		if int(u16(ext[i:])) > count {
			return nil, 0, errXML
		}
	}
	return ext[start : start+stride*count], stride, nil
}

const (
	typeNull             = 0x00
	typeReference        = 0x01
	typeAttribute        = 0x02
	typeString           = 0x03
	typeDynamicReference = 0x07
	typeDynamicAttribute = 0x08
	typeIntDec           = 0x10
	typeIntHex           = 0x11
)

func validValue(p stringPool, b []byte) bool {
	return u16(b) == 8 && b[2] == 0 && (b[3] != typeString || p.valid(u32(b[4:])))
}

type rootMetadata struct {
	packageID, versionName string
	minor, major           uint32
	seen                   uint8
}

const (
	seenPackage = 1 << iota
	seenCode
	seenMajor
	seenName
)

func (m *rootMetadata) read(p stringPool, n xmlName, kind byte, value uint32) error {
	name, err := p.text(n.name, len("versionCodeMajor"))
	if err != nil {
		return err
	}
	var flag uint8
	switch name {
	case "package":
		if n.ns != noString {
			return nil
		}
		flag = seenPackage
	case "versionCode", "versionCodeMajor", "versionName":
		if n.ns == noString {
			return nil
		}
		ns, err := p.text(n.ns, len(androidNamespace))
		if err != nil || ns != androidNamespace {
			return err
		}
		switch name {
		case "versionCode":
			flag = seenCode
		case "versionCodeMajor":
			flag = seenMajor
		case "versionName":
			flag = seenName
		}
	default:
		return nil
	}
	if m.seen&flag != 0 {
		return fmt.Errorf("duplicate manifest %s", name)
	}
	m.seen |= flag
	switch flag {
	case seenPackage:
		if kind != typeString {
			return errors.New("manifest package must be a string")
		}
		m.packageID, err = p.text(value, -1)
	case seenCode, seenMajor:
		if kind != typeIntDec && kind != typeIntHex {
			return fmt.Errorf("manifest %s must be an integer", name)
		}
		if flag == seenCode {
			m.minor = value
		} else {
			m.major = value
		}
	case seenName:
		switch kind {
		case typeString:
			m.versionName, err = p.text(value, -1)
		case typeNull, typeReference, typeAttribute, typeDynamicReference, typeDynamicAttribute:
			// Resource references need resource-table and configuration lookup.
		default:
			return errors.New("manifest versionName must be a string or resource reference")
		}
	}
	return err
}

func (m rootMetadata) manifest() (Manifest, error) {
	if !validPackageID(m.packageID) {
		return Manifest{}, errors.New("manifest package is missing or invalid")
	}
	if m.seen&seenCode == 0 || (m.major == 0 && int32(m.minor) <= 0) || int32(m.major) < 0 {
		return Manifest{}, errors.New("manifest versionCode is missing or not positive")
	}
	// With a major version, Android uses versionCode as the unsigned low word.
	code := int64(m.major)<<32 | int64(m.minor)
	return Manifest{PackageID: m.packageID, VersionCode: code, VersionName: m.versionName}, nil
}
