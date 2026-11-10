// Legacy iroffer-dinoex statefile import.
//
// The upstream bot writes a binary "statefile" (magic "IRFR", network byte
// order, TLV items, trailing MD5). This file parses the subset of that format
// dinoga can represent (pack list + transfer counts + total bytes) into a
// dinoga state.File, then migrates the original to a *.bak and writes the JSON
// equivalent — the same drop-in flow as the iroffer.config migration.
package state

import (
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
)

const legacyStateMagic uint32 = 0x49524652 // "IRFR"

// Legacy statefile tags (subset dinoga imports). See original-dinoex/src/
// iroffer_statefile.c for the full enum.
const (
	legacyTagTotalSent = 0x202 // llint (upper<<32 | lower)

	legacyTagXDCCS        = 0xC00 // compound pack entry
	legacyTagXDCCSFile    = 0xC01
	legacyTagXDCCSDesc    = 0xC02
	legacyTagXDCCSGetS    = 0xC04
	legacyTagXDCCSMd5Info = 0xC07
)

// legacyHeaderLen is 8 (magic + version); a trailing MD5 occupies 16 bytes.
const legacyHeaderLen = 8
const legacyMD5Len = 16

// IsLegacy reports whether b looks like an iroffer binary statefile.
func IsLegacy(b []byte) bool {
	return len(b) >= legacyHeaderLen+legacyMD5Len &&
		binary.BigEndian.Uint32(b[:4]) == legacyStateMagic
}

// MigrateLegacy imports the iroffer binary statefile at path into a dinoga JSON
// statefile: it parses the binary format, renames the original to path+".bak",
// and writes the converted state.File back to path. It reports whether a
// migration happened.
func MigrateLegacy(path string) (bool, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	if !IsLegacy(b) {
		return false, nil
	}

	f, err := importLegacy(b)
	if err != nil {
		return false, err
	}
	if err := os.Rename(path, path+".bak"); err != nil {
		return false, err
	}
	if err := Save(path, f); err != nil {
		return false, err
	}
	return true, nil
}

// importLegacy parses an iroffer binary statefile (including its magic, version
// and trailing MD5, which is verified).
func importLegacy(b []byte) (*File, error) {
	if !IsLegacy(b) {
		return nil, errors.New("state: not an iroffer statefile")
	}
	payload := b[:len(b)-legacyMD5Len]
	want := md5.Sum(payload)
	if !bytes.Equal(want[:], b[len(b)-legacyMD5Len:]) {
		return nil, errors.New("state: iroffer statefile appears corrupt (md5 mismatch)")
	}

	// Skip magic + version.
	d := &legacyDecoder{b: payload[legacyHeaderLen:]}

	f := &File{Resume: map[string]int64{}}
	for d.off < len(d.b) {
		tag, length, err := d.itemHeader()
		if err != nil {
			return nil, err
		}
		body, err := d.body(length)
		if err != nil {
			return nil, err
		}

		switch tag {
		case legacyTagTotalSent:
			if v, ok := legacyUint64(body); ok {
				f.TotalSent = int64(v)
			}
		case legacyTagXDCCS:
			if rec := importXDCCS(body); rec != nil {
				rec.Number = len(f.Packs) + 1
				f.Packs = append(f.Packs, *rec)
			}
		}
	}
	return f, nil
}

// importXDCCS parses one compound XDCCS entry into a dinoga PackRecord. A nil
// return means the entry lacked a file path and is skipped.
func importXDCCS(body []byte) *PackRecord {
	d := &legacyDecoder{b: body}
	rec := &PackRecord{}
	var file, desc string
	var gets uint64
	var size int64

	for d.off < len(d.b) {
		tag, length, err := d.itemHeader()
		if err != nil {
			break
		}
		val, err := d.body(length)
		if err != nil {
			break
		}
		switch tag {
		case legacyTagXDCCSFile:
			file = legacyString(val)
		case legacyTagXDCCSDesc:
			desc = legacyString(val)
		case legacyTagXDCCSGetS:
			if v, ok := legacyUint32(val); ok {
				gets = uint64(v)
			}
		case legacyTagXDCCSMd5Info:
			// st_size is the first 8 bytes (upper<<32 | lower); dinoga
			// recomputes hashes lazily, so we only take the size hint.
			if v, ok := legacyUint64(val); ok {
				size = int64(v)
			}
		}
	}

	if file == "" {
		return nil
	}
	rec.Name = filepath.Base(file)
	rec.Path = file
	rec.Size = size
	rec.Gets = int64(gets)
	// Upstream defaults desc to the filename; only import a real custom desc.
	if desc != "" && desc != rec.Name {
		rec.Desc = desc
	}
	return rec
}

// legacyDecoder walks an iroffer TLV byte stream (network byte order, 4-byte
// word alignment between items).
type legacyDecoder struct {
	b   []byte
	off int
}

// itemHeader reads a tag + length (which includes the 8-byte header) pair.
func (d *legacyDecoder) itemHeader() (tag uint32, length uint32, err error) {
	if len(d.b)-d.off < 8 {
		return 0, 0, errors.New("state: truncated iroffer statefile item header")
	}
	tag = binary.BigEndian.Uint32(d.b[d.off : d.off+4])
	length = binary.BigEndian.Uint32(d.b[d.off+4 : d.off+8])
	d.off += 8
	if length < 8 {
		return 0, 0, errors.New("state: invalid iroffer statefile item length")
	}
	return tag, length, nil
}

// body reads the value bytes (length-8) and skips the trailing word padding.
func (d *legacyDecoder) body(length uint32) ([]byte, error) {
	bodyLen := int(length) - 8
	if bodyLen < 0 || len(d.b)-d.off < bodyLen {
		return nil, errors.New("state: truncated iroffer statefile item body")
	}
	val := d.b[d.off : d.off+bodyLen]
	d.off += bodyLen
	// Items are aligned to 4-byte words: advance any partial trailing word.
	if pad := (4 - bodyLen%4) % 4; pad > 0 {
		if len(d.b)-d.off < pad {
			return nil, errors.New("state: truncated iroffer statefile padding")
		}
		d.off += pad
	}
	return val, nil
}

// legacyString returns the NUL-terminated string in val.
func legacyString(val []byte) string {
	if i := bytes.IndexByte(val, 0); i >= 0 {
		val = val[:i]
	}
	return string(val)
}

// legacyUint32 decodes a 4-byte big-endian value.
func legacyUint32(val []byte) (uint32, bool) {
	if len(val) < 4 {
		return 0, false
	}
	return binary.BigEndian.Uint32(val[:4]), true
}

// legacyUint64 decodes an 8-byte (upper,lower) big-endian pair.
func legacyUint64(val []byte) (uint64, bool) {
	if len(val) < 8 {
		return 0, false
	}
	return uint64(binary.BigEndian.Uint32(val[0:4]))<<32 |
		uint64(binary.BigEndian.Uint32(val[4:8])), true
}
