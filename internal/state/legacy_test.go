package state

import (
	"crypto/md5"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// mkWord appends a big-endian uint32 to b.
func mkWord(b []byte, v uint32) []byte {
	var tmp [4]byte
	binary.BigEndian.PutUint32(tmp[:], v)
	return append(b, tmp[:]...)
}

// mkTLV builds one iroffer TLV item (tag, length, value, 4-byte padded).
func mkTLV(tag uint32, value []byte) []byte {
	out := mkWord(nil, tag)
	out = mkWord(out, uint32(8+len(value)))
	out = append(out, value...)
	for len(out)%4 != 0 {
		out = append(out, 0)
	}
	return out
}

// mkStr encodes a NUL-terminated string item.
func mkStr(tag uint32, s string) []byte {
	return mkTLV(tag, append([]byte(s), 0))
}

// mkUint builds a 4-byte uint item.
func mkUint(tag uint32, v uint32) []byte {
	var tmp [4]byte
	binary.BigEndian.PutUint32(tmp[:], v)
	return mkTLV(tag, tmp[:])
}

// mkUint64 builds an (upper,lower) 8-byte value item.
func mkUint64(tag uint32, v uint64) []byte {
	var tmp [8]byte
	binary.BigEndian.PutUint32(tmp[0:4], uint32(v>>32))
	binary.BigEndian.PutUint32(tmp[4:8], uint32(v))
	return mkTLV(tag, tmp[:])
}

// mkState assembles a complete iroffer binary statefile with a trailing MD5.
func mkState(items ...[]byte) []byte {
	out := mkWord(nil, legacyStateMagic)
	out = mkWord(out, 2) // STATEFILE_VERSION
	for _, it := range items {
		out = append(out, it...)
	}
	sum := md5.Sum(out)
	return append(out, sum[:]...)
}

func TestIsLegacy(t *testing.T) {
	if !IsLegacy(mkState()) {
		t.Fatal("a valid magic+md5 input should be recognized")
	}
	if IsLegacy([]byte("IRFR")) {
		t.Fatal("too-short input must not be legacy")
	}
}

func TestImportLegacy(t *testing.T) {
	image := []byte{0x12, 0x34, 0x56, 0x78}
	imageSize := uint64(1234)

	xdccs := mkTLV(legacyTagXDCCS, catBytes(
		mkStr(legacyTagXDCCSFile, "/data/Season 1/Show.S01E01.mkv"),
		mkStr(legacyTagXDCCSDesc, "Show S01E01"), // custom display name
		mkUint(legacyTagXDCCSGetS, 7),
		mkTLV(legacyTagXDCCSMd5Info, mkMd5Info(imageSize, image)),
	))

	xdccs2 := mkTLV(legacyTagXDCCS, catBytes(
		mkStr(legacyTagXDCCSFile, "/data/plain.bin"),
		mkStr(legacyTagXDCCSDesc, "plain.bin"), // desc == filename -> not imported
		mkUint(legacyTagXDCCSGetS, 3),
	))

	b := mkState(
		mkUint64(legacyTagTotalSent, 9876543210),
		xdccs,
		xdccs2,
	)

	f, err := importLegacy(b)
	if err != nil {
		t.Fatal(err)
	}
	if f.TotalSent != 9876543210 {
		t.Fatalf("TotalSent = %d, want 9876543210", f.TotalSent)
	}
	if len(f.Packs) != 2 {
		t.Fatalf("packs = %d, want 2", len(f.Packs))
	}

	show := f.Packs[0]
	if show.Name != "Show.S01E01.mkv" || show.Path != "/data/Season 1/Show.S01E01.mkv" {
		t.Fatalf("show identity = %#v", show)
	}
	if show.Desc != "Show S01E01" {
		t.Fatalf("show Desc = %q, want custom", show.Desc)
	}
	if show.Gets != 7 {
		t.Fatalf("show Gets = %d, want 7", show.Gets)
	}
	if show.Size != 1234 {
		t.Fatalf("show Size = %d, want 1234", show.Size)
	}

	plain := f.Packs[1]
	if plain.Desc != "" {
		t.Fatalf("plain Desc = %q, want empty (desc == filename)", plain.Desc)
	}
	if plain.Gets != 3 {
		t.Fatalf("plain Gets = %d, want 3", plain.Gets)
	}
}

func TestMigrateLegacy(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mybot.state")

	xdccs := mkTLV(legacyTagXDCCS, catBytes(
		mkStr(legacyTagXDCCSFile, "/data/pack.bin"),
		mkUint(legacyTagXDCCSGetS, 5),
	))
	if err := os.WriteFile(path, mkState(mkUint64(legacyTagTotalSent, 42), xdccs), 0o600); err != nil {
		t.Fatal(err)
	}

	migrated, err := MigrateLegacy(path)
	if err != nil {
		t.Fatal(err)
	}
	if !migrated {
		t.Fatal("expected migration")
	}
	if _, err := os.Stat(path + ".bak"); err != nil {
		t.Fatalf("original not renamed to .bak: %v", err)
	}

	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if f.TotalSent != 42 {
		t.Fatalf("TotalSent = %d, want 42", f.TotalSent)
	}
	if len(f.Packs) != 1 || f.Packs[0].Gets != 5 || f.Packs[0].Name != "pack.bin" {
		t.Fatalf("packs = %#v", f.Packs)
	}

	// A second migrate is a no-op (the file is now JSON, not legacy).
	migrated, err = MigrateLegacy(path)
	if err != nil || migrated {
		t.Fatalf("second migrate = %v, %v (want false, nil)", migrated, err)
	}
}

func TestQueueRoundtrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	in := &File{
		Packs: []PackRecord{{Number: 1, Name: "a.bin", Path: "/data/a.bin", Gets: 2}},
		Queue: []QueueRecord{
			{Nick: "alice", Pack: "/data/a.bin", Net: 0},
			{Nick: "bob", Pack: "/data/b.bin", Net: 1},
		},
		TotalSent: 123,
	}
	if err := Save(path, in); err != nil {
		t.Fatal(err)
	}
	out, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Queue) != 2 || out.Queue[1].Nick != "bob" || out.Queue[1].Net != 1 {
		t.Fatalf("queue = %#v", out.Queue)
	}
	if out.TotalSent != 123 {
		t.Fatalf("TotalSent = %d", out.TotalSent)
	}
}

func catBytes(parts ...[]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func mkMd5Info(size uint64, digest []byte) []byte {
	var val [44]byte
	binary.BigEndian.PutUint32(val[0:4], uint32(size>>32))
	binary.BigEndian.PutUint32(val[4:8], uint32(size))
	copy(val[28:44], digest)
	return val[:]
}
