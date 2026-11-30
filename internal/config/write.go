package config

import (
	"fmt"
	"io"
	"strings"
)

// Write serializes c to a dinoga.config file. Directives are grouped into
// sections with a comment above each active parameter, mirroring the
// iroffer-dinoex config layout: the imported/active value is written in place
// (no duplicate block at the bottom). The output is round-trip safe:
// Load(Write(c)) yields a config equivalent to c.
func Write(w io.Writer, c Config) error {
	var b strings.Builder

	b.WriteString("# dinoga config\n")
	b.WriteString("# Dinoga is the Go rewrite of iroffer-dinoex. Directives mirror the\n")
	b.WriteString("# iroffer.config surface; a line starting with '#' is a comment and an\n")
	b.WriteString("# unknown directive is ignored. Each network { ... } block adds one IRC\n")
	b.WriteString("# network connection.\n")

	writeNetworks(&b, c)
	writeFilesScan(&b, c)
	writeDCC(&b, c)
	writeAccess(&b, c)
	writeChecksums(&b, c)
	writeCache(&b, c)
	writeSXDCC(&b, c)
	writeAdminWeb(&b, c)
	writeUploadsMisc(&b, c)
	writeStateLogging(&b, c)

	_, err := io.WriteString(w, b.String())
	return err
}

// section writes a section divider comment.
func section(b *strings.Builder, title string) {
	b.WriteString("\n# --- ")
	b.WriteString(title)
	b.WriteString(" ---\n")
}

// emit writes a one-line '# comment' above 'line'.
func emit(b *strings.Builder, comment, line string) {
	b.WriteString("# ")
	b.WriteString(comment)
	b.WriteByte('\n')
	b.WriteString(line)
	b.WriteByte('\n')
}

func writeNetworks(b *strings.Builder, c Config) {
	section(b, "irc networks")

	nets := c.Networks
	if len(nets) == 0 {
		nets = []Network{{
			Server:   c.Server,
			Port:     c.Port,
			SSL:      c.SSL,
			Nick:     c.Nick,
			Channels: []Channel{{Name: orDefault(c.Channel, "#frog"), Key: c.ChannelKey}},
		}}
	}
	b.WriteString("# One block per server connection; every 'channel' line joins one channel.\n")
	b.WriteString("# channel <name> [-key <k>] [-noannounce]\n")
	for _, n := range nets {
		if n.Name != "" {
			fmt.Fprintf(b, "network %s {\n", n.Name)
		} else {
			b.WriteString("network {\n")
		}
		if n.Server != "" {
			fmt.Fprintf(b, "  server %s %d\n", n.Server, n.Port)
		}
		fmt.Fprintf(b, "  user_nick %s\n", n.Nick)
		for _, ch := range n.Channels {
			fmt.Fprintf(b, "  channel %s%s%s\n", ch.Name,
				boolSuffix(" -key ", ch.Key != "", ch.Key),
				boolSuffix(" -noannounce", ch.NoAnnounce, ""))
		}
		if n.SSL {
			b.WriteString("  connectionmethod ssl\n")
		}
		if n.SASLUser != "" {
			fmt.Fprintf(b, "  sasl_username %s\n", n.SASLUser)
		}
		if n.SASLPass != "" {
			fmt.Fprintf(b, "  sasl_password %s\n", n.SASLPass)
		}
		b.WriteString("}\n")
	}
}

func writeFilesScan(b *strings.Builder, c Config) {
	section(b, "files served (XDCC/DCC/SXDCC)")
	emit(b, "directory scanned into the packlist", fmt.Sprintf("filedir %s", orDefault(c.FileDir, "/data")))
	for _, d := range c.AutoaddDirs {
		emit(b, "additional directory scanned for new packs (repeatable)", fmt.Sprintf("autoadd_dir %s", d))
	}
	emit(b, "rescan interval in seconds (0 = off)", fmt.Sprintf("autoadd_time %d", c.AutoAdd))
	emit(b, "max concurrent transfers", fmt.Sprintf("slotsmax %d", c.SlotsMax))
	emit(b, "max queued transfers", fmt.Sprintf("queuesize %d", c.QueueSize))
	emit(b, "max idle queued transfers", fmt.Sprintf("idlequeuesize %d", c.IdleQueueSize))
	emit(b, "max transfers per person", fmt.Sprintf("maxtransfersperperson %d", c.MaxTransfersPerPerson))
	emit(b, "max queued transfers per person", fmt.Sprintf("maxqueueitemsperperson %d", c.MaxQueuedPerPerson))
	emit(b, "max idle queued transfers per person", fmt.Sprintf("maxidlequeuedperperson %d", c.MaxIdleQueuedPerPerson))
	if c.TransferMaxSpeed > 0 {
		emit(b, "per-transfer cap in KB/s (0 = unlimited)", fmt.Sprintf("transfermaxspeed %d", c.TransferMaxSpeed/1024))
	}
	if c.OverallMaxSpeed > 0 {
		emit(b, "global cap in KB/s (0 = unlimited)", fmt.Sprintf("overallmaxspeed %d", c.OverallMaxSpeed/1024))
	}
	b.WriteString("# noduplicatefiles yes  also dedup hardlinks by inode (duplicate basenames are always removed)\n")
	b.WriteString(boolLine("noduplicatefiles", c.NoDuplicateFiles))
	for _, d := range c.AddDirExclude {
		emit(b, "skip files matching this glob (repeatable)", fmt.Sprintf("adddir_exclude %s", d))
	}
	for _, d := range c.AddDirMatch {
		emit(b, "only include files matching this glob (repeatable)", fmt.Sprintf("adddir_match %s", d))
	}
	if c.AddDirMinSize > 0 {
		emit(b, "skip files smaller than this (bytes)", fmt.Sprintf("adddir_min_size %d", c.AddDirMinSize))
	}
	b.WriteString("# nat_sort yes  natural (strnatcmp-style) listing order\n")
	b.WriteString(boolLine("nat_sort", c.NaturalSort))
	b.WriteString("# autoaddann yes  announce newly-added packs on rescan\n")
	b.WriteString(boolLine("autoaddann", c.AutoAddAnn))
	b.WriteString("# announce_size yes  include size in the autoaddann announce\n")
	b.WriteString(boolLine("announce_size", c.AnnounceSize))
	b.WriteString("# announce_date yes  include date in the autoaddann announce\n")
	b.WriteString(boolLine("announce_date", c.AnnounceDate))
}

func writeDCC(b *strings.Builder, c Config) {
	section(b, "dcc / ports")
	emit(b, "public IP advertised for DCC/SXDCC", fmt.Sprintf("usenatip %s", c.DCCIP))
	emit(b, "first DCC/TLS port", fmt.Sprintf("tcprangestart %d", c.PortStart))
	emit(b, "last DCC/TLS port", fmt.Sprintf("tcprangelimit %d", c.PortLimit))
	b.WriteString("# control_port <port>  single shared control port for TLS + web packlist.\n")
	b.WriteString("#                       Leave unset (0) to auto-select a free tcprange port.\n")
	if c.ControlPort > 0 {
		emit(b, "single shared control port (TLS + web packlist)", fmt.Sprintf("control_port %d", c.ControlPort))
	}
	b.WriteString("# passive_dcc yes  reverse DCC (bot connects out)\n")
	b.WriteString(boolLine("passive_dcc", c.PassiveDCC))
	if c.TCPNoDelay {
		b.WriteString("# tcp_nodelay yes  set TCP_NODELAY on transfer/chat sockets\n")
		b.WriteString(boolLine("tcp_nodelay", c.TCPNoDelay))
	}
	if c.TCPBufferSize > 0 {
		emit(b, "SO_SNDBUF/SO_RCVBUF in KB (0 = OS default)", fmt.Sprintf("tcp_buffer_size %d", c.TCPBufferSize/1024))
	}
}

func writeAccess(b *strings.Builder, c Config) {
	section(b, "access control (hostmasks nick!user@host)")
	for _, d := range c.XDCCAllow {
		emit(b, "allow-list entry (empty = allow all except deny)", fmt.Sprintf("xdcc_allow %s", d))
	}
	for _, d := range c.XDCCDeny {
		emit(b, "deny-list entry (wins over allow)", fmt.Sprintf("xdcc_deny %s", d))
	}
	for _, d := range c.AutoIgnoreExclude {
		emit(b, "hostmask never dropped by flood protection (repeatable)", fmt.Sprintf("autoignore_exclude %s", d))
	}
	b.WriteString("# flood_protection_rate <n>  max XDCC commands per user per window (0 = off)\n")
	if c.FloodProtectionRate > 0 {
		emit(b, "max XDCC commands per user per window (0 = off)", fmt.Sprintf("flood_protection_rate %d", c.FloodProtectionRate))
	}
	b.WriteString("# autoignore_time <sec>  seconds a flooding user is ignored\n")
	if c.AutoIgnoreTime > 0 {
		emit(b, "seconds a flooding user is ignored", fmt.Sprintf("autoignore_time %d", c.AutoIgnoreTime))
	}
	for _, d := range c.UploadAllow {
		emit(b, "hostmask allowed to upload (empty = allow all)", fmt.Sprintf("uploadhost %s", d))
	}
	if c.UploadMinSpace > 0 {
		emit(b, "min free disk space (MiB) to accept an upload (0 = none)", fmt.Sprintf("uploadminspace %d", c.UploadMinSpace/(1024*1024)))
	}
	b.WriteString("# restrictlist yes  only channel members may xdcc list/info\n")
	b.WriteString(boolLine("restrictlist", c.RestrictList))
	b.WriteString("# restrictsend yes  only channel members may xdcc send/batch\n")
	b.WriteString(boolLine("restrictsend", c.RestrictSend))
	b.WriteString("# need_voice yes  also require voice or higher (needs restrictsend)\n")
	b.WriteString(boolLine("need_voice", c.NeedVoice))
	if c.NeedLevel > 0 {
		emit(b, "also require level 1=voice 2=halfop 3=op (needs restrictsend)", fmt.Sprintf("need_level %d", c.NeedLevel))
	}
}

func writeChecksums(b *strings.Builder, c Config) {
	section(b, "checksums and pack listing")
	b.WriteString("# nocrc32 yes  suppress CRC32 in \"xdcc info\"\n")
	b.WriteString(boolLine("nocrc32", c.NoCRC32))
	b.WriteString("# nomd5sum yes  suppress MD5 in \"xdcc info\"\n")
	b.WriteString(boolLine("nomd5sum", c.NoMD5Sum))
	b.WriteString("# auto_crc_check yes  verify CRC32 against the filename (8-hex) after scan\n")
	b.WriteString(boolLine("auto_crc_check", c.AutoCRCCheck))
	b.WriteString("# verbose_crc32 yes  log the CRC32 verdict for every file, not just bad\n")
	b.WriteString(boolLine("verbose_crc32", c.VerboseCRC32))
	for _, d := range c.AutoCRCExclude {
		emit(b, "skip auto_crc_check for matching files (repeatable)", fmt.Sprintf("autocrc_exclude %s", d))
	}
	if c.XDCCListFile != "" {
		emit(b, "packlist filename (default \"<nick>.txt\"), written under /config", fmt.Sprintf("xdcclistfile %s", c.XDCCListFile))
	}
}

func writeCache(b *strings.Builder, c Config) {
	section(b, "warm cache (optional)")
	b.WriteString("# cache_dir <dir>  directory warm packs are staged in (a tmpfs mount for RAM,\n")
	b.WriteString("#                   or an NVMe/SSD path); empty disables the cache. dinoga\n")
	b.WriteString("#                   never mounts it: supply a tmpfs via the compose tmpfs:\n")
	b.WriteString("#                   block and ALWAYS set an explicit size= (the kernel default\n")
	b.WriteString("#                   is 50% of host RAM).\n")
	if c.CacheDir != "" {
		emit(b, "directory warm packs are staged in", fmt.Sprintf("cache_dir %s", c.CacheDir))
	}
	b.WriteString("# cache_size <MiB>  cache budget (102400 = 100 GiB); 0 disables the cache.\n")
	if c.CacheSize > 0 {
		emit(b, "cache budget in MiB (0 disables the cache)", fmt.Sprintf("cache_size %d", c.CacheSize/(1024*1024)))
	}
	b.WriteString("# cache_prewarm_rate <KB/s>  background warm rate (0 warms only on request).\n")
	if c.CachePrewarmRate > 0 {
		emit(b, "background warm rate in KB/s (0 warms only on request)", fmt.Sprintf("cache_prewarm_rate %d", c.CachePrewarmRate/1024))
	}
	b.WriteString("# cache_protected_ttl <min>  minutes an unpopular protected pack survives.\n")
	if c.CacheProtectedTTL > 0 {
		emit(b, "minutes an unpopular protected pack survives", fmt.Sprintf("cache_protected_ttl %d", c.CacheProtectedTTL))
	}
}

func writeSXDCC(b *strings.Builder, c Config) {
	section(b, "sxdcc / tls")
	b.WriteString("# sxdcc_enable yes  serve XDCC over TLS 1.3\n")
	b.WriteString(boolLine("sxdcc_enable", c.SXDCCEnable))
	if !c.XDCCEnable {
		b.WriteString("# xdcc_enable no  disable classic cleartext XDCC/DCC (single-port/VPN)\n")
		b.WriteString(boolLine("xdcc_enable", c.XDCCEnable))
	}
	if c.CertFile != "" {
		emit(b, "TLS certificate (self-signed generated if missing)", fmt.Sprintf("sxdcc_cert %s", c.CertFile))
	}
	if c.KeyFile != "" {
		emit(b, "TLS private key", fmt.Sprintf("sxdcc_key %s", c.KeyFile))
	}
}

func writeAdminWeb(b *strings.Builder, c Config) {
	section(b, "admin / web")
	if c.AdminPass != "" {
		emit(b, "admin password (SDCC chat)", fmt.Sprintf("adminpass %s", c.AdminPass))
	}
	if c.OwnerNick != "" {
		emit(b, "answered by the SXDCC OWNER command", fmt.Sprintf("owner_nick %s", c.OwnerNick))
	}
	emit(b, "separate HTTP interface port (0 = disabled); the packlist is also served on the control port as /packlist.txt", fmt.Sprintf("http_port %d", c.HTTPPort))
	for _, w := range c.WebListInfo {
		emit(b, "a statistic rendered on the web packlist page (repeatable)", fmt.Sprintf("weblist_info %s \"%s\"", w.Key, w.Label))
	}
	b.WriteString("# restrictprivlist yes  deny the private packlist URL\n")
	b.WriteString(boolLine("restrictprivlist", c.RestrictPrivList))
	if c.RestrictPrivListMsg != "" {
		emit(b, "custom denial message for the private packlist URL", fmt.Sprintf("restrictprivlistmsg %s", c.RestrictPrivListMsg))
	}
}

func writeUploadsMisc(b *strings.Builder, c Config) {
	section(b, "uploads / misc")
	if c.UploadDir != "" {
		emit(b, "receive incoming DCC SEND uploads here", fmt.Sprintf("uploaddir %s", c.UploadDir))
	}
	if c.UploadMaxSize > 0 {
		emit(b, "incoming upload cap in bytes (0 = unlimited)", fmt.Sprintf("uploadmaxsize %d", c.UploadMaxSize))
	}
	if c.Headline != "" {
		emit(b, "announced on channel join", fmt.Sprintf("headline %s", c.Headline))
	}
	if c.PeriodicMsg != "" {
		emit(b, "periodic channel message", fmt.Sprintf("periodicmsg %s", c.PeriodicMsg))
	}
	if c.PeriodicInterval > 0 {
		emit(b, "seconds between periodic messages", fmt.Sprintf("periodicmsg_time %d", c.PeriodicInterval))
	}
}

func writeStateLogging(b *strings.Builder, c Config) {
	section(b, "state / logging")
	if c.StateFile != "" {
		emit(b, "authoritative pack-list statefile", fmt.Sprintf("statefile %s", c.StateFile))
	}
	if c.OldStateFile != "" {
		emit(b, "rolling backup of the previous statefile", fmt.Sprintf("old_statefile %s", c.OldStateFile))
	}
	emit(b, "status/logstats interval in seconds", fmt.Sprintf("status_time_dcc_chat %d", c.StatusInterval))
	if c.LogFile != "" {
		emit(b, "main logfile", fmt.Sprintf("logfile %s", c.LogFile))
	}
	if c.LogRotate != "" && c.LogRotate != "never" {
		emit(b, "rotation: never/daily/weekly/monthly/<N> hours", fmt.Sprintf("logrotate %s", c.LogRotate))
	}
	if c.ExpireLogFiles > 0 {
		emit(b, "delete rotated logs older than N days (0 = keep)", fmt.Sprintf("expire_logfiles %d", c.ExpireLogFiles))
	}
	if c.LogFileMessages != "" {
		emit(b, "separate PRIVMSG transcript (requires logmessages)", fmt.Sprintf("logfile_messages %s", c.LogFileMessages))
	}
	if c.LogFileNotices != "" {
		emit(b, "separate NOTICE transcript (requires lognotices)", fmt.Sprintf("logfile_notices %s", c.LogFileNotices))
	}
	b.WriteString("# logmessages yes  log incoming private messages (fall back to logfile)\n")
	b.WriteString(boolLine("logmessages", c.LogMessages))
	b.WriteString("# lognotices yes  log incoming notices (fall back to logfile)\n")
	b.WriteString(boolLine("lognotices", c.LogNotices))
	b.WriteString("# logstats yes  periodic status line into the logfile\n")
	b.WriteString(boolLine("logstats", c.LogStats))
}

func boolLine(key string, v bool) string {
	return key + " " + yesNoText(v) + "\n"
}

func yesNoText(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

// boolSuffix returns prefix+val when cond is true, otherwise "" (for optional
// inline channel flags such as `-key <k>` and `-noannounce`).
func boolSuffix(prefix string, cond bool, val string) string {
	if !cond {
		return ""
	}
	return prefix + val
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
