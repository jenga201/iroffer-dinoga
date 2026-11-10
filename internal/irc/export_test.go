package irc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jenga201/dinoga/internal/config"
	"github.com/jenga201/dinoga/internal/packs"
)

func TestWritePackListText(t *testing.T) {
	pl := []packs.Pack{
		{Number: 1, Name: "a.bin", Size: 10, Desc: "first pack"},
		{Number: 2, Name: "b.bin", Size: 20},
	}
	path := filepath.Join(t.TempDir(), "packlist.txt")
	header := []string{"** 2 packs ** 3 of 3 slots open"}
	footer := "Total Offered: 30B  Total Transferred: 0B"
	if err := writePackListText(path, header, footer, pl); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)

	if !strings.Contains(got, header[0]+"\n") {
		t.Fatalf("missing header:\n%s", got)
	}
	if !strings.Contains(got, "#1 0x [<1k] first pack\n") {
		t.Fatalf("missing first pack line:\n%s", got)
	}
	if !strings.Contains(got, "#2 0x [<1k] b.bin\n") {
		t.Fatalf("missing second pack line:\n%s", got)
	}
	if !strings.Contains(got, footer+"\n") {
		t.Fatalf("missing footer:\n%s", got)
	}
}

func TestSanitizeFilename(t *testing.T) {
	cases := map[string]string{
		"my bot/name": "my bot_name",
		"a:b\\c":      "a_b_c",
		"ok-name.txt": "ok-name.txt",
	}
	for in, want := range cases {
		if got := sanitizeFilename(in); got != want {
			t.Errorf("sanitizeFilename(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPacklistPath(t *testing.T) {
	dir := t.TempDir()

	// Default derives "<nick>.txt".
	if got := packlistPath(dir, "", "MyBot"); got != filepath.Join(dir, "MyBot.txt") {
		t.Fatalf("default path = %q", got)
	}
	// Explicit filename is used, with unsafe chars/basename stripped.
	if got := packlistPath(dir, "../evil:name.txt", "MyBot"); got != filepath.Join(dir, "evil_name.txt") {
		t.Fatalf("explicit path = %q", got)
	}
}

func TestExportPacklist(t *testing.T) {
	dir := t.TempDir()
	defer func() { packlistDir = "/config" }()
	packlistDir = dir

	c := New(config.Config{Nick: "MyBot"}, nil)
	c.mu.Lock()
	c.packlist = []packs.Pack{{Number: 1, Name: "a.bin", Size: 5}}
	c.mu.Unlock()

	c.exportPacklist()

	p := filepath.Join(dir, "MyBot.txt")
	b, err := os.ReadFile(p)
	if err != nil || len(b) == 0 {
		t.Fatalf("expected packlist export at %s (err=%v, len=%d)", p, err, len(b))
	}
}
