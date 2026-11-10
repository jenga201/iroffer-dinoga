package xdcc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jenga201/dinoga/internal/packs"
)

// stubClient records Notices and SendPack calls for assertions.
type stubClient struct {
	notices      []string
	sentPacks    []string
	sentPacklist bool
	packlist     []packs.Pack
	url          string
	cancelled    bool
	md5OK        bool
	crc32OK      bool
}

func (s *stubClient) Notice(target, msg string)  { s.notices = append(s.notices, msg) }
func (s *stubClient) Privmsg(target, msg string) {}
func (s *stubClient) SendPack(target string, p packs.Pack) error {
	s.sentPacks = append(s.sentPacks, p.Name)
	return nil
}
func (s *stubClient) SendPacklist(target string) error {
	s.sentPacklist = true
	return nil
}
func (s *stubClient) Packlist() []packs.Pack          { return s.packlist }
func (s *stubClient) CancelQueued(target string) bool { return s.cancelled }
func (s *stubClient) PacklistURL() string             { return s.url }
func (s *stubClient) Checksums() (bool, bool)         { return s.md5OK, s.crc32OK }

func threePacks() []packs.Pack {
	return []packs.Pack{
		{Number: 1, Name: "a.bin", Size: 10},
		{Number: 2, Name: "b.bin", Size: 20},
		{Number: 3, Name: "c.bin", Size: 30},
	}
}

func TestSend(t *testing.T) {
	c := &stubClient{packlist: threePacks()}
	Handle(c, "u", "xdcc send #2")
	if len(c.sentPacks) != 1 || c.sentPacks[0] != "b.bin" {
		t.Fatalf("sentPacks = %v", c.sentPacks)
	}
}

func TestSendOutOfRange(t *testing.T) {
	c := &stubClient{packlist: threePacks()}
	Handle(c, "u", "xdcc send #99")
	if len(c.sentPacks) != 0 {
		t.Fatalf("sentPacks = %v, want none", c.sentPacks)
	}
	if !strings.Contains(strings.Join(c.notices, "\n"), "No such pack") {
		t.Fatalf("notices = %v", c.notices)
	}
}

func TestInfo(t *testing.T) {
	c := &stubClient{packlist: threePacks()}
	Handle(c, "u", "xdcc info #1")
	if len(c.notices) != 1 || !strings.Contains(c.notices[0], "Pack #1: a.bin") {
		t.Fatalf("notices = %v", c.notices)
	}
}

func TestBatch(t *testing.T) {
	c := &stubClient{packlist: threePacks()}
	Handle(c, "u", "xdcc batch #2-#3")
	want := []string{"b.bin", "c.bin"}
	if len(c.sentPacks) != 2 || c.sentPacks[0] != want[0] || c.sentPacks[1] != want[1] {
		t.Fatalf("sentPacks = %v, want %v", c.sentPacks, want)
	}
}

func TestBatchClampsToEnd(t *testing.T) {
	c := &stubClient{packlist: threePacks()}
	Handle(c, "u", "xdcc batch #2-#100")
	if len(c.sentPacks) != 2 {
		t.Fatalf("sentPacks = %v, want 2 (clamped)", c.sentPacks)
	}
}

func TestUnknownCommandNoop(t *testing.T) {
	c := &stubClient{packlist: threePacks()}
	Handle(c, "u", "xdcc somethingelse")
	if len(c.sentPacks) != 0 || len(c.notices) != 0 {
		t.Fatalf("unexpected side effects: sent=%v notices=%v", c.sentPacks, c.notices)
	}
}

func TestRemoveQueued(t *testing.T) {
	c := &stubClient{packlist: threePacks(), cancelled: true}
	Handle(c, "u", "xdcc remove")
	if !strings.Contains(strings.Join(c.notices, "\n"), "Removed queued") {
		t.Fatalf("notices = %v", c.notices)
	}
}

func TestRemoveNothing(t *testing.T) {
	c := &stubClient{packlist: threePacks(), cancelled: false}
	Handle(c, "u", "xdcc cancel")
	if !strings.Contains(strings.Join(c.notices, "\n"), "No queued") {
		t.Fatalf("notices = %v", c.notices)
	}
}

func TestInfoDescription(t *testing.T) {
	pl := threePacks()
	pl[0].Desc = "first pack"
	c := &stubClient{packlist: pl}
	Handle(c, "u", "xdcc info #1")
	if !strings.Contains(strings.Join(c.notices, "\n"), "first pack") {
		t.Fatalf("notices = %v", c.notices)
	}
}

func TestListURL(t *testing.T) {
	c := &stubClient{packlist: threePacks(), url: "http://1.2.3.4:30000/packlist.txt"}
	Handle(c, "u", "xdcc list")
	if len(c.notices) != 1 || !strings.Contains(c.notices[0], "http://1.2.3.4:30000/packlist.txt") {
		t.Fatalf("notices = %v", c.notices)
	}
	if c.sentPacklist {
		t.Fatal("URL available should not fall back to sending the file")
	}
}

func TestListFallbackToSend(t *testing.T) {
	c := &stubClient{packlist: threePacks(), url: ""}
	Handle(c, "u", "xdcc list")
	if !c.sentPacklist {
		t.Fatal("no URL should fall back to sending the packlist")
	}
}

func TestSendListAndDashOne(t *testing.T) {
	for _, cmd := range []string{"xdcc send list", "xdcc send -1", "xdcc send #-1"} {
		c := &stubClient{packlist: threePacks()}
		Handle(c, "u", cmd)
		if !c.sentPacklist {
			t.Fatalf("%q should send the packlist", cmd)
		}
		if len(c.sentPacks) != 0 {
			t.Fatalf("%q should not send a numbered pack: %v", cmd, c.sentPacks)
		}
	}
}

func TestInfoChecksums(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.bin")
	if err := os.WriteFile(path, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	pk, err := packs.FromPath(path)
	if err != nil {
		t.Fatal(err)
	}
	pk.Number = 1

	c := &stubClient{packlist: []packs.Pack{pk}, md5OK: true, crc32OK: true}
	Handle(c, "u", "xdcc info #1")
	joined := strings.Join(c.notices, "\n")
	if !strings.Contains(joined, "md5: 5d41402abc4b2a76b9719d911017c592") {
		t.Fatalf("missing md5 in notices = %v", c.notices)
	}
	if !strings.Contains(joined, "crc32: 3610a686") {
		t.Fatalf("missing crc32 in notices = %v", c.notices)
	}

	// nomd5sum/nocrc32 suppress the respective lines.
	c2 := &stubClient{packlist: []packs.Pack{pk}}
	Handle(c2, "u", "xdcc info #1")
	joined2 := strings.Join(c2.notices, "\n")
	if strings.Contains(joined2, "md5:") || strings.Contains(joined2, "crc32:") {
		t.Fatalf("checksums should be suppressed, got = %v", c2.notices)
	}
}
