package state

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBinaryRoundtrip(t *testing.T) {
	in := &File{
		Packs: []PackRecord{
			{Number: 1, Path: "/data/a.bin", Size: 1024, ModTime: 1700000001e9, Gets: 7, Dev: 0x801, Ino: 100},
			{Number: 2, Path: "/data/b.bin", Size: 2048, ModTime: 1700000002e9, Gets: 3, Dev: 0x801, Ino: 101, Desc: "the b pack"},
			{Number: 4, Path: "/data/missing.bin", Size: 100, ModTime: 1, Gets: 0, Dev: 0, Ino: 0, Unavailable: true},
		},
		Extras: []PackRecord{
			{Number: 3, Path: "/data/extra.bin", Size: 10, Gets: 1},
		},
		Excluded: []string{"/data/c.bin"},
		Resume:   map[string]int64{"/data/a.bin": 512, "/data/b.bin": 8},
		Queue: []QueueRecord{
			{Nick: "alice", Pack: "/data/a.bin", Net: 0},
			{Nick: "bob", Pack: "/data/b.bin", Net: 1, Idle: true},
		},
		TotalSent: 9876543210,
	}

	b, err := in.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	if !IsNativeBinary(b) {
		t.Fatal("output is not native binary")
	}

	out := &File{}
	if err := out.UnmarshalBinary(b); err != nil {
		t.Fatal(err)
	}

	if out.TotalSent != in.TotalSent {
		t.Fatalf("TotalSent = %d, want %d", out.TotalSent, in.TotalSent)
	}
	if len(out.Packs) != 3 || len(out.Extras) != 1 {
		t.Fatalf("packs=%d extras=%d", len(out.Packs), len(out.Extras))
	}

	a := out.Packs[0]
	if a.Name != "a.bin" || a.Path != "/data/a.bin" || a.Size != 1024 || a.ModTime != in.Packs[0].ModTime || a.Gets != 7 || a.Dev != 0x801 || a.Ino != 100 {
		t.Fatalf("pack a = %#v", a)
	}
	if out.Packs[1].Desc != "the b pack" {
		t.Fatalf("pack b desc = %q", out.Packs[1].Desc)
	}
	if !out.Packs[2].Unavailable {
		t.Fatalf("pack missing not flagged unavailable: %#v", out.Packs[2])
	}

	if len(out.Excluded) != 1 || out.Excluded[0] != "/data/c.bin" {
		t.Fatalf("excluded = %v", out.Excluded)
	}
	if out.Resume["/data/a.bin"] != 512 || out.Resume["/data/b.bin"] != 8 {
		t.Fatalf("resume = %v", out.Resume)
	}
	if len(out.Queue) != 2 || out.Queue[1].Nick != "bob" || !out.Queue[1].Idle || out.Queue[1].Net != 1 {
		t.Fatalf("queue = %#v", out.Queue)
	}
}

func TestBinaryLoadSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state")

	in := &File{
		Packs: []PackRecord{{Number: 7, Path: "/data/x.bin", Size: 5, Gets: 9, ModTime: 1}},
	}
	if err := Save(path, in); err != nil {
		t.Fatal(err)
	}
	out, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Packs) != 1 || out.Packs[0].Number != 7 || out.Packs[0].Gets != 9 || out.Packs[0].Name != "x.bin" {
		t.Fatalf("out = %#v", out.Packs)
	}
}

func TestBinaryDirsRoundtrip(t *testing.T) {
	b, err := (&File{Dirs: map[string]int64{"/data": 1, "/data/sub": 2}}).MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	out := &File{}
	if err := out.UnmarshalBinary(b); err != nil {
		t.Fatal(err)
	}
	if len(out.Dirs) != 2 || out.Dirs["/data/sub"] != 2 {
		t.Fatalf("dirs = %#v", out.Dirs)
	}
}

func TestLegacyJSONFallback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	json := `{"packs":[{"number":1,"name":"a.bin","path":"/data/a.bin","size":10,"gets":2}],"total_sent":42}`
	if err := os.WriteFile(path, []byte(json), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if f.TotalSent != 42 || len(f.Packs) != 1 || f.Packs[0].Gets != 2 || f.Packs[0].Name != "a.bin" {
		t.Fatalf("f = %#v", f)
	}
}
