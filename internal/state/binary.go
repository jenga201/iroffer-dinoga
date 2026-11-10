// Native compact binary statefile encoding.
//
// Layout (all integers little-endian; variable-length integers are unsigned
// LEB128 unless otherwise noted):
//
//	[magic:8]["DNGOSTAT"]
//	[version:u16][flags:u16][reserved:u32]
//	section*  (tag:u8, length:u32, payload)
//	[crc32:u32]  over everything above
//
// Sections are framed so a reader can skip unknown tags. All strings are
// interned in a single table and referenced by (index+1); 0 means "unset".
// Pack numbers are stored explicitly so they stay stable across gaps left by
// removed/missing packs.
package state

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"path/filepath"
	"sort"
)

const nativeMagic = "DNGOSTAT" // 8 bytes
const nativeVersion = 1

const (
	tagGlobals uint8 = 1
	tagStrings uint8 = 2
	tagPacks   uint8 = 3
	tagExtras  uint8 = 4
	tagExclude uint8 = 5
	tagResume  uint8 = 6
	tagQueue   uint8 = 7
	tagDirs    uint8 = 8
)

const (
	packFlagDesc        uint8 = 1 << 0
	packFlagUnavailable uint8 = 1 << 1
)

var nativeMagicBytes = []byte(nativeMagic)
var errShort = errors.New("state: truncated binary statefile")

// IsNativeBinary reports whether b is a dinoga binary statefile.
func IsNativeBinary(b []byte) bool {
	return len(b) >= 16+4 && bytes.Equal(b[:8], nativeMagicBytes)
}

// interner assigns each unique string a stable table index.
type interner struct {
	list  []string
	index map[string]int
}

func (in *interner) add(s string) int {
	if i, ok := in.index[s]; ok {
		return i
	}
	i := len(in.list)
	in.list = append(in.list, s)
	if in.index == nil {
		in.index = map[string]int{}
	}
	in.index[s] = i
	return i
}

func (in *interner) ref(s string) uint64 { return uint64(in.add(s) + 1) }

type writer struct {
	b []byte
}

func (w *writer) u8(v uint8)   { w.b = append(w.b, v) }
func (w *writer) u16(v uint16) { w.b = binary.LittleEndian.AppendUint16(w.b, v) }
func (w *writer) u32(v uint32) { w.b = binary.LittleEndian.AppendUint32(w.b, v) }
func (w *writer) raw(p []byte) { w.b = append(w.b, p...) }

func (w *writer) uvarint(v uint64) {
	for v >= 0x80 {
		w.b = append(w.b, byte(v)|0x80)
		v >>= 7
	}
	w.b = append(w.b, byte(v))
}

func (w *writer) section(tag uint8, build func(*writer)) {
	var body writer
	build(&body)
	w.u8(tag)
	w.u32(uint32(len(body.b)))
	w.raw(body.b)
}

func (w *writer) strRef(in *interner, s string) {
	if s == "" {
		w.uvarint(0)
		return
	}
	w.uvarint(in.ref(s))
}

// MarshalBinary encodes f in the native binary format.
func (f *File) MarshalBinary() ([]byte, error) {
	in := &interner{}
	sortedPath := func(m map[string]int64) []string {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		return keys
	}

	// Pre-pass intern every string in deterministic order.
	extras := append([]PackRecord(nil), f.Extras...)
	sort.Slice(extras, func(i, j int) bool { return extras[i].Path < extras[j].Path })
	resumeKeys := sortedPath(f.Resume)
	excluded := append([]string(nil), f.Excluded...)
	sort.Strings(excluded)
	dirKeys := sortedPath(f.Dirs)

	for _, p := range f.Packs {
		in.add(p.Path)
		if p.Desc != "" {
			in.add(p.Desc)
		}
	}
	for _, p := range extras {
		in.add(p.Path)
		if p.Desc != "" {
			in.add(p.Desc)
		}
	}
	for _, s := range excluded {
		in.add(s)
	}
	for _, s := range resumeKeys {
		in.add(s)
	}
	for _, s := range dirKeys {
		in.add(s)
	}
	for _, q := range f.Queue {
		in.add(q.Nick)
		in.add(q.Pack)
	}

	w := &writer{}
	w.raw(nativeMagicBytes)
	w.u16(nativeVersion)
	w.u16(0) // flags
	w.u32(0) // reserved

	writePack := func(w *writer, rec PackRecord) {
		var flags uint8
		if rec.Desc != "" {
			flags |= packFlagDesc
		}
		if rec.Unavailable {
			flags |= packFlagUnavailable
		}
		w.u8(flags)
		w.strRef(in, rec.Path)
		w.uvarint(uint64(rec.Number))
		w.uvarint(uint64(rec.Size))
		w.uvarint(uint64(rec.ModTime))
		w.uvarint(uint64(rec.Gets))
		w.uvarint(rec.Dev)
		w.uvarint(rec.Ino)
		if rec.Desc != "" {
			w.strRef(in, rec.Desc)
		}
	}

	w.section(tagGlobals, func(w *writer) { w.uvarint(uint64(f.TotalSent)) })

	w.section(tagStrings, func(w *writer) {
		w.uvarint(uint64(len(in.list)))
		for _, s := range in.list {
			var tmp [4]byte
			binary.LittleEndian.PutUint32(tmp[:], uint32(len(s)))
			w.raw(tmp[:])
			w.raw([]byte(s))
		}
	})

	w.section(tagPacks, func(w *writer) {
		w.uvarint(uint64(len(f.Packs)))
		for _, p := range f.Packs {
			writePack(w, p)
		}
	})

	w.section(tagExtras, func(w *writer) {
		w.uvarint(uint64(len(extras)))
		for _, p := range extras {
			writePack(w, p)
		}
	})

	w.section(tagExclude, func(w *writer) {
		w.uvarint(uint64(len(excluded)))
		for _, s := range excluded {
			w.strRef(in, s)
		}
	})

	w.section(tagResume, func(w *writer) {
		w.uvarint(uint64(len(resumeKeys)))
		for _, path := range resumeKeys {
			w.strRef(in, path)
			w.uvarint(uint64(f.Resume[path]))
		}
	})

	w.section(tagQueue, func(w *writer) {
		w.uvarint(uint64(len(f.Queue)))
		for _, q := range f.Queue {
			w.strRef(in, q.Nick)
			w.strRef(in, q.Pack)
			w.uvarint(uint64(q.Net))
			if q.Idle {
				w.u8(1)
			} else {
				w.u8(0)
			}
		}
	})

	w.section(tagDirs, func(w *writer) {
		w.uvarint(uint64(len(dirKeys)))
		for _, path := range dirKeys {
			w.strRef(in, path)
			w.uvarint(uint64(f.Dirs[path]))
		}
	})

	crc := crc32.ChecksumIEEE(w.b)
	return append(w.b, byte(crc), byte(crc>>8), byte(crc>>16), byte(crc>>24)), nil
}

type reader struct {
	b   []byte
	off int
}

func (r *reader) u8() (uint8, error) {
	if r.off+1 > len(r.b) {
		return 0, errShort
	}
	v := r.b[r.off]
	r.off++
	return v, nil
}

func (r *reader) u16() (uint16, error) {
	if r.off+2 > len(r.b) {
		return 0, errShort
	}
	v := binary.LittleEndian.Uint16(r.b[r.off:])
	r.off += 2
	return v, nil
}

func (r *reader) u32() (uint32, error) {
	if r.off+4 > len(r.b) {
		return 0, errShort
	}
	v := binary.LittleEndian.Uint32(r.b[r.off:])
	r.off += 4
	return v, nil
}

func (r *reader) bytes(n int) ([]byte, error) {
	if n < 0 || r.off+n > len(r.b) {
		return nil, errShort
	}
	v := r.b[r.off : r.off+n]
	r.off += n
	return v, nil
}

func (r *reader) uvarint() (uint64, error) {
	var v uint64
	var shift uint
	for {
		if r.off >= len(r.b) {
			return 0, errShort
		}
		c := r.b[r.off]
		r.off++
		v |= uint64(c&0x7f) << shift
		if c&0x80 == 0 {
			return v, nil
		}
		shift += 7
		if shift >= 64 {
			return 0, errors.New("state: invalid varint")
		}
	}
}

// UnmarshalBinary decodes a native binary statefile into f.
func (f *File) UnmarshalBinary(b []byte) error {
	if !IsNativeBinary(b) {
		return errors.New("state: not a dinoga binary statefile")
	}
	body := b[:len(b)-4]
	want := binary.LittleEndian.Uint32(b[len(b)-4:])
	if crc32.ChecksumIEEE(body) != want {
		return errors.New("state: binary statefile appears corrupt (crc mismatch)")
	}

	r := &reader{b: body}
	if _, err := r.bytes(8); err != nil { // magic
		return err
	}
	if _, err := r.u16(); err != nil { // version
		return err
	}
	if _, err := r.u16(); err != nil { // flags
		return err
	}
	if _, err := r.u32(); err != nil { // reserved
		return err
	}

	var strings []string
	*f = File{Resume: map[string]int64{}}

	for r.off < len(r.b) {
		tag, err := r.u8()
		if err != nil {
			return err
		}
		length, err := r.u32()
		if err != nil {
			return err
		}
		payload, err := r.bytes(int(length))
		if err != nil {
			return err
		}

		switch tag {
		case tagGlobals:
			pr := &reader{b: payload}
			if v, err := pr.uvarint(); err == nil {
				f.TotalSent = int64(v)
			}
		case tagStrings:
			if err := parseStrings(payload, &strings); err != nil {
				return err
			}
		case tagPacks, tagExtras:
			pr := &reader{b: payload}
			n, err := pr.uvarint()
			if err != nil {
				return err
			}
			recs := make([]PackRecord, 0, n)
			for i := uint64(0); i < n; i++ {
				rec, err := parsePack(pr, &strings)
				if err != nil {
					return err
				}
				recs = append(recs, rec)
			}
			if tag == tagPacks {
				f.Packs = recs
			} else {
				f.Extras = recs
			}
		case tagExclude:
			pr := &reader{b: payload}
			n, err := pr.uvarint()
			if err != nil {
				return err
			}
			for i := uint64(0); i < n; i++ {
				s, err := readStrRef(pr, strings)
				if err != nil {
					return err
				}
				f.Excluded = append(f.Excluded, s)
			}
		case tagResume:
			pr := &reader{b: payload}
			n, err := pr.uvarint()
			if err != nil {
				return err
			}
			for i := uint64(0); i < n; i++ {
				path, err := readStrRef(pr, strings)
				if err != nil {
					return err
				}
				off, err := pr.uvarint()
				if err != nil {
					return err
				}
				f.Resume[path] = int64(off)
			}
		case tagQueue:
			pr := &reader{b: payload}
			n, err := pr.uvarint()
			if err != nil {
				return err
			}
			for i := uint64(0); i < n; i++ {
				nick, err := readStrRef(pr, strings)
				if err != nil {
					return err
				}
				pack, err := readStrRef(pr, strings)
				if err != nil {
					return err
				}
				net, err := pr.uvarint()
				if err != nil {
					return err
				}
				idle, err := pr.u8()
				if err != nil {
					return err
				}
				f.Queue = append(f.Queue, QueueRecord{
					Nick: nick, Pack: pack, Net: int(net), Idle: idle != 0,
				})
			}
		case tagDirs:
			pr := &reader{b: payload}
			n, err := pr.uvarint()
			if err != nil {
				return err
			}
			if f.Dirs == nil {
				f.Dirs = map[string]int64{}
			}
			for i := uint64(0); i < n; i++ {
				path, err := readStrRef(pr, strings)
				if err != nil {
					return err
				}
				mt, err := pr.uvarint()
				if err != nil {
					return err
				}
				f.Dirs[path] = int64(mt)
			}
		default:
			// skip unknown tag (already consumed payload)
		}
	}
	return nil
}

func parseStrings(b []byte, out *[]string) error {
	r := &reader{b: b}
	n, err := r.uvarint()
	if err != nil {
		return err
	}
	*out = make([]string, 0, n)
	for i := uint64(0); i < n; i++ {
		l, err := r.u32()
		if err != nil {
			return err
		}
		s, err := r.bytes(int(l))
		if err != nil {
			return err
		}
		*out = append(*out, string(s))
	}
	return nil
}

func readStrRef(r *reader, strings []string) (string, error) {
	ref, err := r.uvarint()
	if err != nil {
		return "", err
	}
	if ref == 0 {
		return "", nil
	}
	idx := int(ref - 1)
	if idx >= len(strings) {
		return "", fmt.Errorf("state: invalid string ref %d", ref)
	}
	return strings[idx], nil
}

func parsePack(r *reader, strings *[]string) (PackRecord, error) {
	var rec PackRecord
	flags, err := r.u8()
	if err != nil {
		return rec, err
	}
	rec.Path, err = readStrRef(r, *strings)
	if err != nil {
		return rec, err
	}
	if v, err := r.uvarint(); err != nil {
		return rec, err
	} else {
		rec.Number = int(v)
	}
	if v, err := r.uvarint(); err != nil {
		return rec, err
	} else {
		rec.Size = int64(v)
	}
	if v, err := r.uvarint(); err != nil {
		return rec, err
	} else {
		rec.ModTime = int64(v)
	}
	if v, err := r.uvarint(); err != nil {
		return rec, err
	} else {
		rec.Gets = int64(v)
	}
	if rec.Dev, err = r.uvarint(); err != nil {
		return rec, err
	}
	if rec.Ino, err = r.uvarint(); err != nil {
		return rec, err
	}
	if flags&packFlagDesc != 0 {
		rec.Desc, err = readStrRef(r, *strings)
		if err != nil {
			return rec, err
		}
	}
	rec.Unavailable = flags&packFlagUnavailable != 0
	rec.Name = filepath.Base(rec.Path)
	return rec, nil
}
