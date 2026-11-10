package irc

import (
	"fmt"
	"hash/crc32"
	"testing"

	"github.com/jenga201/dinoga/internal/config"
)

func TestVerifyCRCsLocksBadPacks(t *testing.T) {
	dir := t.TempDir()

	good := "good payload"
	goodName := fmt.Sprintf("good [%08X].bin", crc32.ChecksumIEEE([]byte(good)))
	pmWriteFile(t, dir, goodName, good)

	badName := "bad [ABCDEF12].bin" // 8-hex run but not the file's real CRC
	pmWriteFile(t, dir, badName, "bad payload")

	pmWriteFile(t, dir, "plain.bin", "no embedded crc")

	c := New(config.Config{FileDir: dir, AutoCRCCheck: true}, nil)
	if err := c.scan(); err != nil {
		t.Fatal(err)
	}
	pl := c.Packlist()
	c.verifyCRCs(pl)

	byName := map[string]bool{}
	for _, p := range pl {
		byName[p.Name] = c.isCRCBad(p.Path)
	}
	if byName[goodName] {
		t.Fatalf("%s should not be locked", goodName)
	}
	if !byName[badName] {
		t.Fatalf("%s should be locked (bad CRC32)", badName)
	}
	if byName["plain.bin"] {
		t.Fatal("plain.bin (no 8-hex run) should not be locked")
	}

	// A locked pack cannot be sent or resolved by number.
	for _, p := range pl {
		if p.Name != badName {
			continue
		}
		if err := c.SendPack(nil, "somebody", p); err == nil {
			t.Fatal("SendPack should reject a locked pack")
		}
		if _, ok := c.PackByNumber(p.Number); ok {
			t.Fatalf("PackByNumber(%d) should not resolve a locked pack", p.Number)
		}
	}
}

func TestVerifyCRCsSkipExcluded(t *testing.T) {
	dir := t.TempDir()
	badName := "bad [ABCDEF12].torrent"
	badPath := pmWriteFile(t, dir, badName, "bad payload")

	c := New(config.Config{
		FileDir:        dir,
		AutoCRCCheck:   true,
		AutoCRCExclude: []string{"*.torrent"},
	}, nil)
	if err := c.scan(); err != nil {
		t.Fatal(err)
	}
	c.verifyCRCs(c.Packlist())

	if c.isCRCBad(badPath) {
		t.Fatal("excluded pack should be skipped, not locked")
	}
}

func TestGlobMatch(t *testing.T) {
	if !globMatch([]string{"*.torrent", "*.xdelta"}, "file.torrent") {
		t.Fatal("*.torrent should match file.torrent")
	}
	if globMatch([]string{"*.torrent"}, "file.mkv") {
		t.Fatal("*.torrent must not match file.mkv")
	}
	if globMatch(nil, "anything") {
		t.Fatal("empty patterns must not match")
	}
}
