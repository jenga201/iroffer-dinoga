package irc

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jenga201/dinoga/internal/config"
	"github.com/jenga201/dinoga/internal/packs"
)

func gateNC(cfg config.Config) *netConn {
	return &netConn{
		c:     &Client{cfg: cfg, resume: map[string]int64{}},
		net:   config.Network{Channels: []config.Channel{{Name: "#frog"}}},
		modes: newChannelModes(),
	}
}

func TestRestrictListGate(t *testing.T) {
	nc := gateNC(config.Config{RestrictList: true})
	if nc.canList("bob") {
		t.Fatal("non-member should be denied under restrictlist")
	}
	nc.modes.add("bob")
	if !nc.canList("bob") {
		t.Fatal("member should be allowed under restrictlist")
	}

	if !gateNC(config.Config{}).canList("bob") {
		t.Fatal("restrictlist off should allow everyone")
	}
}

func TestRestrictSendWithNeedVoice(t *testing.T) {
	nc := gateNC(config.Config{RestrictSend: true, NeedVoice: true})
	nc.modes.add("plain")
	nc.modes.set("muted", modeVoice, true)
	if nc.canSend("plain") {
		t.Fatal("need_voice should deny an unvoiced member")
	}
	if !nc.canSend("muted") {
		t.Fatal("need_voice should allow a voiced member")
	}
}

func TestRestrictSendWithNeedLevel(t *testing.T) {
	nc := gateNC(config.Config{RestrictSend: true, NeedLevel: 3})
	nc.modes.put("op", modeOp)
	nc.modes.put("voiced", modeVoice)
	if !nc.canSend("op") {
		t.Fatal("op should satisfy need_level 3")
	}
	if nc.canSend("voiced") {
		t.Fatal("voice must not satisfy need_level 3")
	}
}

func TestRestrictSendMembership(t *testing.T) {
	nc := gateNC(config.Config{RestrictSend: true})
	if nc.canSend("ghost") {
		t.Fatal("non-member should be denied under restrictsend")
	}
	nc.modes.add("ghost")
	if !nc.canSend("ghost") {
		t.Fatal("member should be allowed under restrictsend")
	}
}

func TestAnnounceExtras(t *testing.T) {
	c := &Client{cfg: config.Config{}}
	p := packs.Pack{Name: "a.bin", Size: 10, ModTime: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)}
	if got := c.announceExtras(p); got != "" {
		t.Fatalf("default announce extras = %q, want empty", got)
	}
	c.cfg.AnnounceSize = true
	c.cfg.AnnounceDate = true
	if got := c.announceExtras(p); got != " (10 bytes, 2026-01-02)" {
		t.Fatalf("announce extras = %q", got)
	}
}

func TestResumePersistenceRoundTrip(t *testing.T) {
	cfg := config.Config{StateFile: filepath.Join(t.TempDir(), "state.json")}
	c := &Client{cfg: cfg, resume: map[string]int64{}}
	c.setResume("/data/a.bin", 12345)
	c.persist()

	c2 := &Client{cfg: cfg, resume: map[string]int64{}}
	c2.loadState()
	if c2.resume["/data/a.bin"] != 12345 {
		t.Fatalf("resume offset not persisted: %v", c2.resume)
	}
	c2.clearResume("/data/a.bin")
	if _, ok := c2.resume["/data/a.bin"]; ok {
		t.Fatal("clearResume should remove the entry")
	}
}

func TestStatsPersistence(t *testing.T) {
	cfg := config.Config{StateFile: filepath.Join(t.TempDir(), "state.json")}
	c := &Client{
		cfg:      cfg,
		resume:   map[string]int64{},
		gets:     map[string]int64{},
		packlist: []packs.Pack{{Number: 1, Name: "a.bin", Path: "/data/a.bin", Size: 100}},
	}
	c.RecordSent("/data/a.bin", 50)
	c.RecordSent("/data/a.bin", 25)
	c.persist()

	c2 := &Client{cfg: cfg, resume: map[string]int64{}, gets: map[string]int64{}}
	c2.loadState()
	if c2.totalSent != 75 {
		t.Fatalf("aggregate totalSent = %d, want 75", c2.totalSent)
	}
	if c2.gets["/data/a.bin"] != 2 {
		t.Fatalf("per-pack gets = %v", c2.gets)
	}
	if c.TotalOffered() != 100 {
		t.Fatalf("TotalOffered = %d, want 100", c.TotalOffered())
	}
	if c.StatsFooter() == "" || !strings.Contains(c.StatsFooter(), "Total Offered") {
		t.Fatalf("StatsFooter = %q", c.StatsFooter())
	}
}

func TestTrafficBucketsAndWebListValues(t *testing.T) {
	c := New(config.Config{}, nil)
	if got := c.weblistValue("cap"); got != "unlimited" {
		t.Fatalf("cap = %q, want unlimited", got)
	}
	if got := c.weblistValue("uptime"); got == "" {
		t.Fatalf("uptime should render a duration, got empty")
	}

	c.RecordSent("/data/a.bin", 1000)
	c.RecordSent("/data/b.bin", 500)
	for _, key := range []string{"daily", "weekly", "monthly"} {
		if got := c.trafficSince(key); got != 1500 {
			t.Fatalf("%s = %d, want 1500", key, got)
		}
	}

	c2 := New(config.Config{OverallMaxSpeed: 2048}, nil)
	if got := c2.weblistValue("cap"); got != "2 kB/s" {
		t.Fatalf("cap = %q, want 2 kB/s", got)
	}
}
