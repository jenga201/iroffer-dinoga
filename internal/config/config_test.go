package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "iroffer.config")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadDefaults(t *testing.T) {
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if c.Server != "irc.rizon.net" || c.Nick != "dinoga" || c.Channel != "#frog" {
		t.Fatalf("defaults = %+v", c)
	}
	if len(c.Networks) != 1 || c.Networks[0].Server != "irc.rizon.net" {
		t.Fatalf("networks = %+v", c.Networks)
	}
}

func TestLoadMissingFile(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "nope.config"))
	if err != nil {
		t.Fatalf("missing file should not error, got %v", err)
	}
	if c.Server != "irc.rizon.net" {
		t.Fatalf("missing file should use defaults, got %q", c.Server)
	}
}

func TestLoadFileDirectives(t *testing.T) {
	path := writeConfig(t, `
network {
  server irc.example.net 7000
  user_nick testbot
  channel #test
  connectionmethod ssl
}
usenatip 2.31.76.192
tcprangestart 30000
tcprangelimit 30010
passive_dcc yes
autoadd_time 30
filedir /data/files
slotsmax 5
queuesize 200
transfermaxspeed 100
sxdcc_enable yes
headline welcome to the bot
periodicmsg pack up
periodicmsg_time 3600
uploaddir /uploads
statefile /home/dinoga/state.json
`)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}

	n := c.Networks[0]
	if n.Server != "irc.example.net" || n.Port != 7000 || !n.SSL || n.Nick != "testbot" || n.PrimaryChannel().Name != "#test" {
		t.Fatalf("network = %+v", n)
	}
	if c.DCCIP != "2.31.76.192" || c.PortStart != 30000 || c.PortLimit != 30010 || !c.PassiveDCC {
		t.Fatalf("dcc = ip %q %d-%d passive=%v", c.DCCIP, c.PortStart, c.PortLimit, c.PassiveDCC)
	}
	if c.FileDir != "/data/files" || c.AutoAdd != 30 {
		t.Fatalf("files = %q autoadd %d", c.FileDir, c.AutoAdd)
	}
	if c.SlotsMax != 5 || c.QueueSize != 200 || c.TransferMaxSpeed != 100*1024 {
		t.Fatalf("queue slots=%d size=%d speed=%d", c.SlotsMax, c.QueueSize, c.TransferMaxSpeed)
	}
	if !c.SXDCCEnable || c.Headline != "welcome to the bot" || c.PeriodicMsg != "pack up" || c.PeriodicInterval != 3600 || c.UploadDir != "/uploads" {
		t.Fatalf("misc = %+v", c)
	}
}

func TestLoadTwoNetworks(t *testing.T) {
	path := writeConfig(t, `
network {
  server irc.rizon.net 9999
  user_nick dinoga
  channel #frog
  connectionmethod ssl
}
network {
  server irc.freenode.net 6697
  user_nick dinoga-fn
  channel #frog
  connectionmethod ssl
}
`)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Networks) != 2 {
		t.Fatalf("networks = %d, want 2", len(c.Networks))
	}
	if c.Networks[0].Server != "irc.rizon.net" || c.Networks[1].Server != "irc.freenode.net" || !c.Networks[1].SSL || c.Networks[1].Port != 6697 {
		t.Fatalf("networks = %+v", c.Networks)
	}
	// Mirror fields follow Networks[0].
	if c.Server != "irc.rizon.net" || c.Nick != "dinoga" {
		t.Fatalf("mirror = %q %q", c.Server, c.Nick)
	}
}

func TestSplitChannelSpec(t *testing.T) {
	ch, key, na := splitChannelSpec("#frog -key secret")
	if ch != "#frog" || key != "secret" || na {
		t.Fatalf("got (%q,%q,%v), want (#frog,secret,false)", ch, key, na)
	}
	ch, key, na = splitChannelSpec("#frog")
	if ch != "#frog" || key != "" || na {
		t.Fatalf("got (%q,%q,%v), want (#frog,\"\",false)", ch, key, na)
	}
	ch, key, na = splitChannelSpec("#frog -noannounce")
	if ch != "#frog" || key != "" || !na {
		t.Fatalf("got (%q,%q,%v), want (#frog,\"\",true)", ch, key, na)
	}
	ch, key, na = splitChannelSpec("#frog -key secret -noannounce")
	if ch != "#frog" || key != "secret" || !na {
		t.Fatalf("got (%q,%q,%v), want (#frog,secret,true)", ch, key, na)
	}
}

func TestSplitServerSpec(t *testing.T) {
	h, p := splitServerSpec("irc.rizon.net 9999", "def", 6667)
	if h != "irc.rizon.net" || p != 9999 {
		t.Fatalf("got %s:%d, want irc.rizon.net:9999", h, p)
	}
}

func TestLoadSASL(t *testing.T) {
	path := writeConfig(t, `
network {
  server irc.freenode.net 6697
  user_nick bot
  channel #frog
  connectionmethod ssl
  sasl_username bot
  sasl_password hunter2
}
`)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	n := c.Networks[0]
	if n.SASLUser != "bot" || n.SASLPass != "hunter2" {
		t.Fatalf("sasl = %q/%q, want bot/hunter2", n.SASLUser, n.SASLPass)
	}
}

func TestLoadAntiAbuseAndScanFilters(t *testing.T) {
	path := writeConfig(t, `
xdcc_allow *!*@*.good.com
downloadhost *!*@friend.net
xdcc_deny *!*@bad.net
noduplicatefiles yes
adddir_exclude *.tmp *.part
adddir_match *.mkv *.mp4
adddir_min_size 4096
`)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.XDCCAllow) != 2 || c.XDCCAllow[0] != "*!*@*.good.com" || c.XDCCAllow[1] != "*!*@friend.net" {
		t.Fatalf("XDCCAllow = %v", c.XDCCAllow)
	}
	if len(c.XDCCDeny) != 1 || c.XDCCDeny[0] != "*!*@bad.net" {
		t.Fatalf("XDCCDeny = %v", c.XDCCDeny)
	}
	if !c.NoDuplicateFiles || c.AddDirMinSize != 4096 {
		t.Fatalf("filters = nodup %v minsize %d", c.NoDuplicateFiles, c.AddDirMinSize)
	}
	if len(c.AddDirExclude) != 2 || len(c.AddDirMatch) != 2 {
		t.Fatalf("exclude=%v match=%v", c.AddDirExclude, c.AddDirMatch)
	}
}

func TestApplyEnvOverrides(t *testing.T) {
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	env := []string{
		"IROFFER_SLOTSMAX=9",
		"IROFFER_USENATIP=1.2.3.4",
		"IROFFER_PASSIVE_DCC=yes",
		"IROFFER_CONTROL_PORT=31337",
		"IROFFER_XDCC_ALLOW=*!*@a.com;;*!*@b.com",
	}
	applied := ApplyEnvOverrides(&c, env)
	if c.SlotsMax != 9 || c.DCCIP != "1.2.3.4" || !c.PassiveDCC || c.ControlPort != 31337 {
		t.Fatalf("env overrides not applied: %+v", c)
	}
	if len(c.XDCCAllow) != 2 || c.XDCCAllow[1] != "*!*@b.com" {
		t.Fatalf("multi-value allow = %v", c.XDCCAllow)
	}
	if len(applied) == 0 || !strings.Contains(applied[0], "control_port") {
		t.Fatalf("applied = %v", applied)
	}
}

func TestLoadWithEnvOverridesFile(t *testing.T) {
	path := writeConfig(t, "slotsmax 5\nusenatip 9.9.9.9\n")
	c, applied, err := LoadWithEnv(path, []string{"IROFFER_SLOTSMAX=42"})
	if err != nil {
		t.Fatal(err)
	}
	if c.SlotsMax != 42 || c.DCCIP != "9.9.9.9" {
		t.Fatalf("env should win only where set: %+v", c)
	}
	if len(applied) != 1 || !strings.Contains(applied[0], "slotsmax") {
		t.Fatalf("applied = %v", applied)
	}
}

func TestWriteRoundtrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "in.config")
	if err := os.WriteFile(path, []byte("network {\n  server irc.rizon.net 9999\n  user_nick bot\n  channel #frog\n  connectionmethod ssl\n}\nslotsmax 7\ncontrol_port 30000\nusenatip 2.31.76.192\nsxdcc_enable yes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	if err := Write(&sb, c); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(dir, "out.config")
	if err := os.WriteFile(out, []byte(sb.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	c2, err := Load(out)
	if err != nil {
		t.Fatal(err)
	}
	if c2.SlotsMax != 7 || c2.ControlPort != 30000 || c2.DCCIP != "2.31.76.192" {
		t.Fatalf("roundtrip = %+v", c2)
	}
	if c2.Networks[0].Server != "irc.rizon.net" || !c2.Networks[0].SSL {
		t.Fatalf("roundtrip network = %+v", c2.Networks[0])
	}
}

func TestResolveMigratesLegacyConfig(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "iroffer.config")
	if err := os.WriteFile(legacy, []byte("slotsmax 6\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	resolved, migrated, err := Resolve(dir, "dinoga.config")
	if err != nil {
		t.Fatal(err)
	}
	if !migrated || filepath.Base(resolved) != "dinoga.config" {
		t.Fatalf("resolved=%q migrated=%v", resolved, migrated)
	}
	if _, err := os.Stat(filepath.Join(dir, "dinoga.config")); err != nil {
		t.Fatalf("dinoga.config not written: %v", err)
	}
	if _, err := os.Stat(legacy + ".bak"); err != nil {
		t.Fatalf("legacy not renamed to .bak: %v", err)
	}

	// Second resolve uses the migrated file, no further migration.
	_, migrated2, err := Resolve(dir, "dinoga.config")
	if err != nil || migrated2 {
		t.Fatalf("second resolve: migrated=%v err=%v", migrated2, err)
	}
}

func TestLoadSpeedAndUploadLimits(t *testing.T) {
	path := writeConfig(t, `
overallmaxspeed 1000
transfermaxspeed 500
uploaddir /uploads
uploadmaxsize 1048576
`)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.OverallMaxSpeed != 1000*1024 {
		t.Fatalf("OverallMaxSpeed = %d, want %d", c.OverallMaxSpeed, 1000*1024)
	}
	if c.TransferMaxSpeed != 500*1024 {
		t.Fatalf("TransferMaxSpeed = %d, want %d", c.TransferMaxSpeed, 500*1024)
	}
	if c.UploadDir != "/uploads" || c.UploadMaxSize != 1048576 {
		t.Fatalf("upload = %q maxsize %d", c.UploadDir, c.UploadMaxSize)
	}
}

func TestLoggingDefaults(t *testing.T) {
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if !c.LogStats {
		t.Fatalf("logstats should default to true")
	}
	if c.LogRotate != "" || c.ExpireLogFiles != 0 || c.LogMessages || c.LogNotices {
		t.Fatalf("logging defaults = %+v", c)
	}
}

func TestLoadLoggingDirectives(t *testing.T) {
	path := writeConfig(t, `
logfile /var/log/dinoga.log
logrotate daily
expire_logfiles 14
logmessages yes
lognotices yes
logfile_messages /var/log/dinoga-msg.log
logfile_notices /var/log/dinoga-ntc.log
logstats no
`)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.LogFile != "/var/log/dinoga.log" || c.LogRotate != "daily" || c.ExpireLogFiles != 14 {
		t.Fatalf("log config = %+v", c)
	}
	if !c.LogMessages || !c.LogNotices {
		t.Fatalf("message/notice flags = %v/%v", c.LogMessages, c.LogNotices)
	}
	if c.LogFileMessages != "/var/log/dinoga-msg.log" || c.LogFileNotices != "/var/log/dinoga-ntc.log" {
		t.Fatalf("msg/ntc files = %q/%q", c.LogFileMessages, c.LogFileNotices)
	}
	if c.LogStats {
		t.Fatalf("logstats should be disabled by file directive")
	}
}

func TestEnvLoggingOverrides(t *testing.T) {
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	ApplyEnvOverrides(&c, []string{
		"IROFFER_LOGROTATE=weekly",
		"IROFFER_LOGSTATS=no",
		"IROFFER_LOGMESSAGES=yes",
		"IROFFER_EXPIRE_LOGFILES=7",
	})
	if c.LogRotate != "weekly" || c.LogStats || !c.LogMessages || c.ExpireLogFiles != 7 {
		t.Fatalf("logging env overrides = %+v", c)
	}
}

func TestAnnounceFloodDefaults(t *testing.T) {
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if c.AutoAddAnn || c.FloodProtectionRate != 6 || c.AutoIgnoreTime != 10 {
		t.Fatalf("announce/flood defaults = %+v", c)
	}
}

func TestLoadAnnounceAndFlood(t *testing.T) {
	path := writeConfig(t, `
autoaddann yes
flood_protection_rate 9
autoignore_time 30
`)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !c.AutoAddAnn || c.FloodProtectionRate != 9 || c.AutoIgnoreTime != 30 {
		t.Fatalf("announce/flood = %+v", c)
	}
}

func TestLoadPackListingDirectives(t *testing.T) {
	path := writeConfig(t, `
nat_sort yes
nocrc32 yes
nomd5sum yes
xdcclistfile mybot.txt
`)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !c.NaturalSort || !c.NoCRC32 || !c.NoMD5Sum {
		t.Fatalf("listing flags = nat %v crc32 %v md5 %v", c.NaturalSort, c.NoCRC32, c.NoMD5Sum)
	}
	if c.XDCCListFile != "mybot.txt" {
		t.Fatalf("xdcclistfile = %q", c.XDCCListFile)
	}
}

func TestEnvPackListingOverrides(t *testing.T) {
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	ApplyEnvOverrides(&c, []string{
		"IROFFER_NAT_SORT=yes",
		"IROFFER_NOCRC32=yes",
		"IROFFER_XDCCLISTFILE=/tmp/packs.txt",
	})
	if !c.NaturalSort || !c.NoCRC32 || c.NoMD5Sum {
		t.Fatalf("env listing overrides = %+v", c)
	}
	if c.XDCCListFile != "/tmp/packs.txt" {
		t.Fatalf("XDCClistFile = %q", c.XDCCListFile)
	}
}

func TestLoadParityDirectives(t *testing.T) {
	path := writeConfig(t, `
network {
  server irc.example.net 7000
  user_nick bot
  channel #frog -key secret -noannounce
}
tcp_nodelay yes
tcp_buffer_size 372
uploadhost *!~me@*.example.com
uploadminspace 10
cache_dir /cache
cache_size 102400
cache_prewarm_rate 16384
cache_protected_ttl 90
restrictlist yes
restrictsend yes
need_voice yes
need_level 2
announce_size yes
announce_date yes
status_time_dcc_chat 60
old_statefile /tmp/state.old.json
`)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	n := c.Networks[0]
	pc := n.PrimaryChannel()
	if !pc.NoAnnounce || pc.Key != "secret" || pc.Name != "#frog" {
		t.Fatalf("network = %+v", n)
	}
	if !c.TCPNoDelay || c.TCPBufferSize != 372*1024 {
		t.Fatalf("tcp = nodelay %v buf %d", c.TCPNoDelay, c.TCPBufferSize)
	}
	if len(c.UploadAllow) != 1 || c.UploadAllow[0] != "*!~me@*.example.com" || c.UploadMinSpace != 10*1024*1024 {
		t.Fatalf("upload = %v minspace %d", c.UploadAllow, c.UploadMinSpace)
	}
	if c.CacheDir != "/cache" || c.CacheSize != 102400*1024*1024 ||
		c.CachePrewarmRate != 16384*1024 || c.CacheProtectedTTL != 90 {
		t.Fatalf("cache = dir %q size %d rate %d ttl %d", c.CacheDir, c.CacheSize, c.CachePrewarmRate, c.CacheProtectedTTL)
	}
	if !c.RestrictList || !c.RestrictSend || !c.NeedVoice || c.NeedLevel != 2 {
		t.Fatalf("restrict = list %v send %v voice %v level %d", c.RestrictList, c.RestrictSend, c.NeedVoice, c.NeedLevel)
	}
	if !c.AnnounceSize || !c.AnnounceDate || c.StatusInterval != 60 || c.OldStateFile != "/tmp/state.old.json" {
		t.Fatalf("announce/status = %+v", c)
	}
}

func TestEnvParityOverrides(t *testing.T) {
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	ApplyEnvOverrides(&c, []string{
		"IROFFER_TCP_NODELAY=yes",
		"IROFFER_TCP_BUFFER_SIZE=256",
		"IROFFER_UPLOADHOST=*!*@a.com;;*!*@b.com",
		"IROFFER_RESTRICTSEND=yes",
		"IROFFER_NEED_LEVEL=3",
		"IROFFER_ANNOUNCE_SIZE=yes",
		"IROFFER_CACHE_DIR=/mnt/cache",
		"IROFFER_CACHE_SIZE=2048",
		"IROFFER_CACHE_PREWARM_RATE=1024",
		"IROFFER_CACHE_PROTECTED_TTL=30",
	})
	if !c.TCPNoDelay || c.TCPBufferSize != 256*1024 {
		t.Fatalf("tcp env = %+v", c)
	}
	if c.CacheDir != "/mnt/cache" || c.CacheSize != 2048*1024*1024 ||
		c.CachePrewarmRate != 1024*1024 || c.CacheProtectedTTL != 30 {
		t.Fatalf("cache env = dir %q size %d rate %d ttl %d", c.CacheDir, c.CacheSize, c.CachePrewarmRate, c.CacheProtectedTTL)
	}
	if len(c.UploadAllow) != 2 || c.UploadAllow[1] != "*!*@b.com" {
		t.Fatalf("upload env = %v", c.UploadAllow)
	}
	if !c.RestrictSend || c.NeedLevel != 3 || !c.AnnounceSize {
		t.Fatalf("restrict/announce env = %+v", c)
	}
}

func TestXDCCEnable(t *testing.T) {
	c, _ := Load("")
	if !c.XDCCEnable {
		t.Fatal("xdcc_enable should default to true")
	}
	path := writeConfig(t, "xdcc_enable no\n")
	c2, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c2.XDCCEnable {
		t.Fatal("xdcc_enable no should disable classic XDCC")
	}
	ApplyEnvOverrides(&c2, []string{"IROFFER_XDCC_ENABLE=yes"})
	if !c2.XDCCEnable {
		t.Fatal("IROFFER_XDCC_ENABLE=yes should re-enable")
	}
}

func TestEnvNetworkOverrides(t *testing.T) {
	// Start from a shared config file with a default network.
	path := writeConfig(t, "network {\n  server irc.rizon.net 9999\n  user_nick dinoga\n  channel #frog\n  connectionmethod ssl\n}\nfiledir /data\n")
	c, _, err := LoadWithEnv(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Nick != "dinoga" {
		t.Fatalf("default nick = %q", c.Nick)
	}

	// Instance-specific network override (as in the local VPN .env).
	c2, applied, err := LoadWithEnv(path, []string{
		"IROFFER_NETWORK_COUNT=1",
		"IROFFER_NETWORK_1_NAME=rizon",
		"IROFFER_NETWORK_1_SERVER=irc.rizon.net 9999",
		"IROFFER_NETWORK_1_CONNECTIONMETHOD=ssl",
		"IROFFER_NETWORK_1_USER_NICK=dinoga-vpn",
		"IROFFER_NETWORK_1_CHANNEL=#frog",
		"IROFFER_XDCC_ENABLE=no",
	})
	if err != nil {
		t.Fatal(err)
	}
	n := c2.Networks[0]
	if n.Name != "rizon" || n.Nick != "dinoga-vpn" || n.PrimaryChannel().Name != "#frog" || !n.SSL {
		t.Fatalf("network override = %+v", n)
	}
	if c2.Nick != "dinoga-vpn" || c2.XDCCEnable {
		t.Fatalf("mirror/env = nick %q xdcc %v", c2.Nick, c2.XDCCEnable)
	}
	if len(applied) == 0 {
		t.Fatal("expected applied overrides")
	}
}

func TestEnvAnnounceFlood(t *testing.T) {
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	ApplyEnvOverrides(&c, []string{
		"IROFFER_AUTOADDANN=yes",
		"IROFFER_FLOOD_PROTECTION_RATE=4",
		"IROFFER_AUTOIGNORE_TIME=20",
	})
	if !c.AutoAddAnn || c.FloodProtectionRate != 4 || c.AutoIgnoreTime != 20 {
		t.Fatalf("announce/flood env = %+v", c)
	}
}

func TestLoadMultipleChannels(t *testing.T) {
	path := writeConfig(t, `
network rizon4 {
  server irc.rizon.net
  user_nick bot
  channel #nibl
  channel #subsplease -noannounce
}
`)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	n := c.Networks[0]
	if n.Name != "rizon4" {
		t.Fatalf("network name = %q, want rizon4", n.Name)
	}
	if len(n.Channels) != 2 {
		t.Fatalf("channels = %d, want 2: %+v", len(n.Channels), n.Channels)
	}
	if n.Channels[0].Name != "#nibl" || n.Channels[0].NoAnnounce {
		t.Fatalf("channel[0] = %+v", n.Channels[0])
	}
	if n.Channels[1].Name != "#subsplease" || !n.Channels[1].NoAnnounce {
		t.Fatalf("channel[1] = %+v", n.Channels[1])
	}

	// Round-trip preserves every channel.
	var sb strings.Builder
	if err := Write(&sb, c); err != nil {
		t.Fatal(err)
	}
	c2, err := Load(writeConfig(t, sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	if len(c2.Networks[0].Channels) != 2 || c2.Networks[0].Name != "rizon4" {
		t.Fatalf("roundtrip channels = %+v", c2.Networks[0])
	}
}

func TestEnvNetworkMultiChannel(t *testing.T) {
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	ApplyEnvOverrides(&c, []string{
		"IROFFER_NETWORK_COUNT=1",
		"IROFFER_NETWORK_1_SERVER=irc.rizon.net 6667",
		"IROFFER_NETWORK_1_USER_NICK=bot",
		"IROFFER_NETWORK_1_CHANNEL=#nibl;;#subsplease -noannounce",
	})
	n := c.Networks[0]
	if len(n.Channels) != 2 || n.Channels[0].Name != "#nibl" || !n.Channels[1].NoAnnounce {
		t.Fatalf("env multi-channel = %+v", n.Channels)
	}
}

func TestControlPortWriteOmitsDefault(t *testing.T) {
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	if err := Write(&sb, c); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sb.String(), "\ncontrol_port ") {
		t.Fatalf("unset control_port must not be written:\n%s", sb.String())
	}

	c.ControlPort = 31234
	sb.Reset()
	if err := Write(&sb, c); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sb.String(), "\ncontrol_port 31234\n") {
		t.Fatalf("explicit control_port not written:\n%s", sb.String())
	}
}

func TestLoadAutoaddDirs(t *testing.T) {
	path := writeConfig(t, `
filedir /data
autoadd_dir /data
autoadd_dir /movies
`)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.FileDir != "/data" {
		t.Fatalf("filedir = %q", c.FileDir)
	}
	if len(c.AutoaddDirs) != 2 || c.AutoaddDirs[0] != "/data" || c.AutoaddDirs[1] != "/movies" {
		t.Fatalf("autoadd_dirs = %v", c.AutoaddDirs)
	}
	// filedir and the first autoadd_dir overlap; ScanDirs must dedup.
	dirs := c.ScanDirs()
	if len(dirs) != 2 || dirs[0] != "/data" || dirs[1] != "/movies" {
		t.Fatalf("scan dirs = %v (want [data movies])", dirs)
	}

	var sb strings.Builder
	if err := Write(&sb, c); err != nil {
		t.Fatal(err)
	}
	c2, err := Load(writeConfig(t, sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	if len(c2.AutoaddDirs) != 2 || c2.AutoaddDirs[1] != "/movies" {
		t.Fatalf("roundtrip autoadd_dirs = %v", c2.AutoaddDirs)
	}
}

func TestEnvAutoaddDirs(t *testing.T) {
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	ApplyEnvOverrides(&c, []string{"IROFFER_AUTOADD_DIR=/data;;/movies"})
	if len(c.AutoaddDirs) != 2 || c.AutoaddDirs[0] != "/data" || c.AutoaddDirs[1] != "/movies" {
		t.Fatalf("env autoadd_dirs = %v", c.AutoaddDirs)
	}
}

func TestLoadDinoexNetworkBlockBraces(t *testing.T) {
	// dinoex puts the opening brace on its own line below `network <name>`.
	path := writeConfig(t, `
network rizon4
{
local_vhost 0.0.0.0
server irc.rizon.net
channel #nibl
channel #subsplease -noannounce
}
`)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Networks) != 1 {
		t.Fatalf("networks = %d, want 1", len(c.Networks))
	}
	n := c.Networks[0]
	if n.Name != "rizon4" || n.Server != "irc.rizon.net" || n.Port != 6667 {
		t.Fatalf("network = %+v", n)
	}
	if len(n.Channels) != 2 || n.Channels[0].Name != "#nibl" || !n.Channels[1].NoAnnounce {
		t.Fatalf("channels = %+v", n.Channels)
	}
}

func TestLoadAutoIgnoreExclude(t *testing.T) {
	path := writeConfig(t, `
autoignore_exclude *!*@services.otakubox.de
autoignore_exclude *!*@services.otakubox.at
autoignore_exclude *!SERVICES@EUIRC.NET
`)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.AutoIgnoreExclude) != 3 || c.AutoIgnoreExclude[2] != "*!SERVICES@EUIRC.NET" {
		t.Fatalf("autoignore_exclude = %v", c.AutoIgnoreExclude)
	}
	var sb strings.Builder
	if err := Write(&sb, c); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sb.String(), "autoignore_exclude *!*@services.otakubox.de") {
		t.Fatalf("write missing autoignore_exclude:\n%s", sb.String())
	}
}

func TestLoadWebListInfo(t *testing.T) {
	path := writeConfig(t, `
weblist_info uptime "Uptime"
weblist_info cap "Max bandwidth"
weblist_info daily "Traffic today"
weblist_info weekly "Traffic this week"
weblist_info monthly "Traffic this month"
`)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.WebListInfo) != 5 {
		t.Fatalf("weblist_info = %d entries, want 5", len(c.WebListInfo))
	}
	if c.WebListInfo[0].Key != "uptime" || c.WebListInfo[0].Label != "Uptime" {
		t.Fatalf("entry[0] = %+v", c.WebListInfo[0])
	}
	if c.WebListInfo[1].Key != "cap" || c.WebListInfo[1].Label != "Max bandwidth" {
		t.Fatalf("entry[1] = %+v", c.WebListInfo[1])
	}

	var sb strings.Builder
	if err := Write(&sb, c); err != nil {
		t.Fatal(err)
	}
	c2, err := Load(writeConfig(t, sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	if len(c2.WebListInfo) != 5 || c2.WebListInfo[4].Key != "monthly" || c2.WebListInfo[4].Label != "Traffic this month" {
		t.Fatalf("roundtrip weblist_info = %+v", c2.WebListInfo)
	}
}

func TestLoadCRCVerificationDirectives(t *testing.T) {
	path := writeConfig(t, `
auto_crc_check yes
verbose_crc32 yes
autocrc_exclude *.torrent *.xdelta
`)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !c.AutoCRCCheck || !c.VerboseCRC32 {
		t.Fatalf("crc flags = check %v verbose %v", c.AutoCRCCheck, c.VerboseCRC32)
	}
	if len(c.AutoCRCExclude) != 2 || c.AutoCRCExclude[0] != "*.torrent" || c.AutoCRCExclude[1] != "*.xdelta" {
		t.Fatalf("AutoCRCExclude = %v", c.AutoCRCExclude)
	}
}

func TestEnvCRCVerificationOverrides(t *testing.T) {
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	ApplyEnvOverrides(&c, []string{
		"IROFFER_AUTO_CRC_CHECK=yes",
		"IROFFER_VERBOSE_CRC32=yes",
		"IROFFER_AUTOCRC_EXCLUDE=*.torrent;;*.xdelta",
	})
	if !c.AutoCRCCheck || !c.VerboseCRC32 {
		t.Fatalf("crc env flags = %+v", c)
	}
	if len(c.AutoCRCExclude) != 2 || c.AutoCRCExclude[1] != "*.xdelta" {
		t.Fatalf("AutoCRCExclude env = %v", c.AutoCRCExclude)
	}
}

func TestWriteCRCVerificationRoundtrip(t *testing.T) {
	path := writeConfig(t, `
auto_crc_check yes
verbose_crc32 yes
autocrc_exclude *.torrent
autocrc_exclude *.xdelta
`)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	if err := Write(&sb, c); err != nil {
		t.Fatal(err)
	}
	out := sb.String()
	if !strings.Contains(out, "auto_crc_check yes") ||
		!strings.Contains(out, "verbose_crc32 yes") ||
		!strings.Contains(out, "autocrc_exclude *.torrent") ||
		!strings.Contains(out, "autocrc_exclude *.xdelta") {
		t.Fatalf("written config missing crc directives:\n%s", out)
	}
}

func TestLoadRestrictPriv(t *testing.T) {
	path := writeConfig(t, `
restrictprivlist yes
restrictprivlistmsg Ask in #frog
`)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !c.RestrictPrivList {
		t.Fatalf("restrictpriv flag = %+v", c)
	}
	if c.RestrictPrivListMsg != "Ask in #frog" {
		t.Fatalf("msg = %q", c.RestrictPrivListMsg)
	}
}

func TestEnvRestrictPriv(t *testing.T) {
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	ApplyEnvOverrides(&c, []string{
		"IROFFER_RESTRICTPRIVLIST=yes",
		"IROFFER_RESTRICTPRIVLISTMSG=Ask in #frog",
	})
	if !c.RestrictPrivList || c.RestrictPrivListMsg != "Ask in #frog" {
		t.Fatalf("restrictpriv env = %+v", c)
	}
}

func TestWriteRestrictPrivRoundtrip(t *testing.T) {
	path := writeConfig(t, `
restrictprivlist yes
restrictprivlistmsg Ask in #frog
`)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	if err := Write(&sb, c); err != nil {
		t.Fatal(err)
	}
	out := sb.String()
	for _, want := range []string{
		"restrictprivlist yes",
		"restrictprivlistmsg Ask in #frog",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("written config missing %q:\n%s", want, out)
		}
	}
}

// The cache must be off unless the operator opts in, and the two tunables that
// carry non-zero defaults must still round-trip so --print-config shows them.
func TestCacheDefaultsDisabled(t *testing.T) {
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if c.CacheDir != "" || c.CacheSize != 0 {
		t.Fatalf("cache must default to disabled: dir %q size %d", c.CacheDir, c.CacheSize)
	}
	if c.CachePrewarmRate != 32*1024*1024 {
		t.Fatalf("cache_prewarm_rate default = %d, want %d", c.CachePrewarmRate, 32*1024*1024)
	}
	if c.CacheProtectedTTL != 360 {
		t.Fatalf("cache_protected_ttl default = %d, want 360", c.CacheProtectedTTL)
	}
	var sb strings.Builder
	if err := Write(&sb, c); err != nil {
		t.Fatal(err)
	}
	out := sb.String()
	if strings.Contains(out, "\ncache_dir ") || strings.Contains(out, "\ncache_size ") {
		t.Fatalf("a disabled cache must not emit cache_dir/cache_size:\n%s", out)
	}
	for _, want := range []string{"cache_prewarm_rate 32768", "cache_protected_ttl 360"} {
		if !strings.Contains(out, want) {
			t.Fatalf("written config missing %q:\n%s", want, out)
		}
	}
}

func TestWriteCacheRoundtrip(t *testing.T) {
	path := writeConfig(t, `
cache_dir /cache
cache_size 102400
cache_prewarm_rate 16384
cache_protected_ttl 90
`)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	if err := Write(&sb, c); err != nil {
		t.Fatal(err)
	}
	out := sb.String()
	for _, want := range []string{
		"cache_dir /cache",
		"cache_size 102400",
		"cache_prewarm_rate 16384",
		"cache_protected_ttl 90",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("written config missing %q:\n%s", want, out)
		}
	}
	// Load(Write(c)) must be equivalent to c (write.go's stated contract).
	c2, err := Load(writeConfig(t, out))
	if err != nil {
		t.Fatal(err)
	}
	if c2.CacheDir != c.CacheDir || c2.CacheSize != c.CacheSize ||
		c2.CachePrewarmRate != c.CachePrewarmRate || c2.CacheProtectedTTL != c.CacheProtectedTTL {
		t.Fatalf("roundtrip = %+v", c2)
	}
}
