package irc

import (
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"

	"github.com/jenga201/dinoga/internal/config"
	"github.com/jenga201/dinoga/internal/packs"
)

func writeReconFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDedupByNameCRCMatchBeatsSize(t *testing.T) {
	dir := t.TempDir()
	goodDir := filepath.Join(dir, "good")
	badDir := filepath.Join(dir, "bad")
	os.MkdirAll(goodDir, 0o700)
	os.MkdirAll(badDir, 0o700)

	goodContent := "hello"
	goodCRC := fmt.Sprintf("%08X", crc32.ChecksumIEEE([]byte(goodContent)))
	name := "show [" + goodCRC + "].mkv"

	good := writeReconFile(t, goodDir, name, goodContent)
	// The bad candidate is larger but its content CRC does not match the name.
	bad := writeReconFile(t, badDir, name, "this is a much larger file")

	gp, _ := packs.FromPath(good)
	bp, _ := packs.FromPath(bad)
	if gp.Name != bp.Name {
		t.Fatalf("names differ: %q vs %q", gp.Name, bp.Name)
	}
	if gp.Size >= bp.Size {
		t.Fatalf("sizes: good=%d bad=%d; expected bad larger", gp.Size, bp.Size)
	}

	out := dedupByName([]packs.Pack{gp, bp})
	if len(out) != 1 {
		t.Fatalf("dedup len = %d, want 1", len(out))
	}
	if out[0].Path != gp.Path {
		t.Fatalf("kept %q, want CRC-matching %q", out[0].Path, gp.Path)
	}
}

func TestDedupByNameLargerWhenNoHash(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "a"), 0o700)
	os.MkdirAll(filepath.Join(dir, "b"), 0o700)
	small := writeReconFile(t, filepath.Join(dir, "a"), "show.mkv", "x")
	large := writeReconFile(t, filepath.Join(dir, "b"), "show.mkv", "this is large")

	sp, err := packs.FromPath(small)
	if err != nil {
		t.Fatal(err)
	}
	lp, err := packs.FromPath(large)
	if err != nil {
		t.Fatal(err)
	}

	out := dedupByName([]packs.Pack{sp, lp})
	if len(out) != 1 || out[0].Path != lp.Path {
		t.Fatalf("kept %q, want larger %q", out[0].Path, lp.Path)
	}
}

func TestReconcileAppendAndUnavailable(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(t.TempDir(), "state")

	writeReconFile(t, dir, "a.bin", "a")

	c := New(config.Config{FileDir: dir, StateFile: statePath}, nil)
	if err := c.scan(); err != nil {
		t.Fatal(err)
	}
	if got := len(c.Packlist()); got != 1 {
		t.Fatalf("initial packs = %d, want 1", got)
	}

	// A new file appears on disk -> appended with next number.
	newPath := writeReconFile(t, dir, "b.bin", "b")
	if err := c.reconcile(); err != nil {
		t.Fatal(err)
	}
	pl := c.Packlist()
	if len(pl) != 2 {
		t.Fatalf("after append = %d packs, want 2", len(pl))
	}
	if p, ok := c.PackByNumber(2); !ok || p.Path != newPath {
		t.Fatalf("new b.bin = %#v ok=%v", p, ok)
	}

	// Removing a file marks it unavailable but keeps its number in the list.
	if err := os.Remove(filepath.Join(dir, "a.bin")); err != nil {
		t.Fatal(err)
	}
	if err := c.reconcile(); err != nil {
		t.Fatal(err)
	}
	var a packs.Pack
	found := false
	for _, p := range c.Packlist() {
		if p.Name == "a.bin" {
			a, found = p, true
		}
	}
	if !found || a.Number != 1 {
		t.Fatalf("a.bin should remain listed as #1: %#v", a)
	}
	if !c.isUnavailable(a.Path) {
		t.Fatalf("a.bin should be unavailable: %#v", a)
	}
	if err := c.SendPack(nil, "alice", a); err == nil {
		t.Fatal("sending an unavailable pack should fail")
	}
}

func TestLoadStateAuthoritative(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(t.TempDir(), "state.json")

	writeReconFile(t, dir, "a.bin", "a")
	c1 := New(config.Config{FileDir: dir, StateFile: statePath}, nil)
	if err := c1.scan(); err != nil {
		t.Fatal(err)
	}

	// Second client restores the list from state without a disk scan.
	c2 := New(config.Config{FileDir: dir, StateFile: statePath}, nil)
	c2.loadState()
	if !c2.hasAuthoritativeList() {
		t.Fatal("expected an authoritative list after loadState")
	}
	pl := c2.Packlist()
	if len(pl) != 1 || pl[0].Number != 1 || pl[0].Name != "a.bin" || pl[0].Path == "" {
		t.Fatalf("restored packlist = %#v", pl)
	}
}

func TestReconcileDetectsReplacement(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(t.TempDir(), "state")

	writeReconFile(t, dir, "a.bin", "one")
	c := New(config.Config{FileDir: dir, StateFile: statePath}, nil)
	if err := c.scan(); err != nil {
		t.Fatal(err)
	}

	// First reconcile only seeds the directory mtime baselines.
	if err := c.reconcile(); err != nil {
		t.Fatal(err)
	}

	// Same-path replacement: delete then recreate with different content.
	p := filepath.Join(dir, "a.bin")
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	content := "much longer replacement content"
	writeReconFile(t, dir, "a.bin", content)

	if err := c.reconcile(); err != nil {
		t.Fatal(err)
	}

	pl := c.Packlist()
	if len(pl) != 1 || pl[0].Number != 1 {
		t.Fatalf("replacement should keep number: %#v", pl)
	}
	if pl[0].Size != int64(len(content)) {
		t.Fatalf("size = %d, want %d (replacement not detected)", pl[0].Size, len(content))
	}
}

func TestScanMultipleDirs(t *testing.T) {
	a := t.TempDir()
	b := t.TempDir()
	writeReconFile(t, a, "a.bin", "a")
	writeReconFile(t, b, "b.bin", "b")

	c := New(config.Config{FileDir: a, AutoaddDirs: []string{b}}, nil)
	if err := c.scan(); err != nil {
		t.Fatal(err)
	}
	pl := c.Packlist()
	names := map[string]bool{}
	for _, p := range pl {
		names[p.Name] = true
	}
	if !names["a.bin"] || !names["b.bin"] {
		t.Fatalf("packlist should include files from filedir and autoadd_dir: %v", names)
	}
}
