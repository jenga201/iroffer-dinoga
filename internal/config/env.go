package config

import (
	"fmt"
	"strconv"
	"strings"
)

// ApplyEnvOverrides overlays IROFFER_* environment variables onto c, replacing
// any file-provided value (env wins). It returns a description of each applied
// override ("<directive>=<value>") in a stable order, for startup INFO logging.
// In addition to globally-scoped directives, IROFFER_NETWORK_COUNT +
// IROFFER_NETWORK_<n>_<DIRECTIVE> regenerate the network blocks (so nick /
// server / channel can differ per instance while the config file stays shared).
func ApplyEnvOverrides(c *Config, environ []string) []string {
	env := environMap(environ)

	var applied []string
	apply := func(directive, value string) {
		applied = append(applied, directive+"="+value)
	}

	if v, ok := get(env, "control_port"); ok && v != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			if c.ControlPort != n {
				c.ControlPort = n
				apply("control_port", v)
			}
		}
	}
	if v, ok := get(env, "usenatip"); ok && v != "" {
		c.DCCIP = strings.TrimSpace(v)
		apply("usenatip", v)
	}
	if v, ok := get(env, "filedir"); ok && v != "" {
		// filedir is a single directory; take the first entry only.
		c.FileDir = firstMulti(v)
		apply("filedir", v)
	}
	if v, ok := get(env, "autoadd_dir"); ok && v != "" {
		// autoadd_dir is a repeatable list of directories to scan.
		c.AutoaddDirs = splitMulti(v)
		apply("autoadd_dir", v)
	}
	if v, ok := get(env, "autoadd_time"); ok && v != "" {
		c.AutoAdd = atoiOr(v, c.AutoAdd)
		apply("autoadd_time", v)
	}
	if v, ok := get(env, "tcprangestart"); ok && v != "" {
		c.PortStart = atoiOr(v, c.PortStart)
		apply("tcprangestart", v)
	}
	if v, ok := get(env, "tcprangelimit"); ok && v != "" {
		c.PortLimit = atoiOr(v, c.PortLimit)
		apply("tcprangelimit", v)
	}
	if v, ok := get(env, "passive_dcc"); ok && v != "" {
		c.PassiveDCC = yesNo(v, c.PassiveDCC)
		apply("passive_dcc", v)
	}

	if v, ok := get(env, "slotsmax"); ok && v != "" {
		c.SlotsMax = atoiOr(v, c.SlotsMax)
		apply("slotsmax", v)
	}
	if v, ok := get(env, "queuesize"); ok && v != "" {
		c.QueueSize = atoiOr(v, c.QueueSize)
		apply("queuesize", v)
	}
	if v, ok := get(env, "idlequeuesize"); ok && v != "" {
		c.IdleQueueSize = atoiOr(v, c.IdleQueueSize)
		apply("idlequeuesize", v)
	}
	if v, ok := get(env, "maxtransfersperperson"); ok && v != "" {
		c.MaxTransfersPerPerson = atoiOr(v, c.MaxTransfersPerPerson)
		apply("maxtransfersperperson", v)
	}
	if v, ok := get(env, "maxqueueitemsperperson"); ok && v != "" {
		c.MaxQueuedPerPerson = atoiOr(v, c.MaxQueuedPerPerson)
		apply("maxqueueitemsperperson", v)
	}
	if v, ok := get(env, "maxidlequeuedperperson"); ok && v != "" {
		c.MaxIdleQueuedPerPerson = atoiOr(v, c.MaxIdleQueuedPerPerson)
		apply("maxidlequeuedperperson", v)
	}
	if v, ok := get(env, "transfermaxspeed"); ok && v != "" {
		c.TransferMaxSpeed = speedToBytes(v, c.TransferMaxSpeed)
		apply("transfermaxspeed", v)
	}
	if v, ok := get(env, "overallmaxspeed"); ok && v != "" {
		c.OverallMaxSpeed = speedToBytes(v, c.OverallMaxSpeed)
		apply("overallmaxspeed", v)
	}
	if v, ok := get(env, "reconnect_delay"); ok && v != "" {
		c.ReconnectDelay = atoiOr(v, c.ReconnectDelay)
		apply("reconnect_delay", v)
	}
	if v, ok := get(env, "statefile"); ok && v != "" {
		c.StateFile = strings.TrimSpace(v)
		apply("statefile", v)
	}
	if v, ok := get(env, "logfile"); ok && v != "" {
		c.LogFile = strings.TrimSpace(v)
		apply("logfile", v)
	}
	if v, ok := get(env, "logrotate"); ok && v != "" {
		c.LogRotate = strings.TrimSpace(v)
		apply("logrotate", v)
	}
	if v, ok := get(env, "expire_logfiles"); ok && v != "" {
		c.ExpireLogFiles = atoiOr(v, c.ExpireLogFiles)
		apply("expire_logfiles", v)
	}
	if v, ok := get(env, "logmessages"); ok && v != "" {
		c.LogMessages = yesNo(v, c.LogMessages)
		apply("logmessages", v)
	}
	if v, ok := get(env, "lognotices"); ok && v != "" {
		c.LogNotices = yesNo(v, c.LogNotices)
		apply("lognotices", v)
	}
	if v, ok := get(env, "logfile_messages"); ok && v != "" {
		c.LogFileMessages = strings.TrimSpace(v)
		apply("logfile_messages", v)
	}
	if v, ok := get(env, "logfile_notices"); ok && v != "" {
		c.LogFileNotices = strings.TrimSpace(v)
		apply("logfile_notices", v)
	}
	if v, ok := get(env, "logstats"); ok && v != "" {
		c.LogStats = yesNo(v, c.LogStats)
		apply("logstats", v)
	}

	if v, ok := get(env, "http_port"); ok && v != "" {
		c.HTTPPort = atoiOr(v, c.HTTPPort)
		c.HTTPEnable = c.HTTPPort > 0
		apply("http_port", v)
	}
	if v, ok := get(env, "http_allow"); ok {
		c.HTTPAllow = splitMulti(v)
		apply("http_allow", v)
	}
	if v, ok := get(env, "http_deny"); ok {
		c.HTTPDeny = splitMulti(v)
		apply("http_deny", v)
	}
	if v, ok := get(env, "weblist_info"); ok {
		c.WebListInfo = nil
		for _, spec := range splitMulti(v) {
			if key, label := splitWebListInfo(spec); key != "" {
				c.WebListInfo = append(c.WebListInfo, WebListInfo{Key: key, Label: label})
			}
		}
		apply("weblist_info", v)
	}

	if v, ok := get(env, "adminpass"); ok && v != "" {
		c.AdminPass = v
		apply("adminpass", "<redacted>")
	}
	if v, ok := get(env, "owner_nick"); ok && v != "" {
		c.OwnerNick = strings.TrimSpace(v)
		apply("owner_nick", v)
	}

	if v, ok := get(env, "sxdcc_enable"); ok && v != "" {
		c.SXDCCEnable = yesNo(v, c.SXDCCEnable)
		apply("sxdcc_enable", v)
	}
	if v, ok := get(env, "xdcc_enable"); ok && v != "" {
		c.XDCCEnable = yesNo(v, c.XDCCEnable)
		apply("xdcc_enable", v)
	}
	if v, ok := get(env, "sxdcc_cert"); ok && v != "" {
		c.CertFile = strings.TrimSpace(v)
		apply("sxdcc_cert", v)
	}
	if v, ok := get(env, "sxdcc_key"); ok && v != "" {
		c.KeyFile = strings.TrimSpace(v)
		apply("sxdcc_key", v)
	}

	if v, ok := get(env, "headline"); ok && v != "" {
		c.Headline = v
		apply("headline", v)
	}
	if v, ok := get(env, "periodicmsg"); ok && v != "" {
		c.PeriodicMsg = v
		apply("periodicmsg", v)
	}
	if v, ok := get(env, "periodicmsg_time"); ok && v != "" {
		c.PeriodicInterval = atoiOr(v, c.PeriodicInterval)
		apply("periodicmsg_time", v)
	}
	if v, ok := get(env, "uploaddir"); ok && v != "" {
		c.UploadDir = strings.TrimSpace(v)
		apply("uploaddir", v)
	}
	if v, ok := get(env, "uploadmaxsize"); ok && v != "" {
		if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
			c.UploadMaxSize = n
			apply("uploadmaxsize", v)
		}
	}

	if v, ok := get(env, "xdcc_allow"); ok {
		c.XDCCAllow = splitMulti(v)
		apply("xdcc_allow", v)
	}
	if v, ok := get(env, "xdcc_deny"); ok {
		c.XDCCDeny = splitMulti(v)
		apply("xdcc_deny", v)
	}
	if v, ok := get(env, "noduplicatefiles"); ok && v != "" {
		c.NoDuplicateFiles = yesNo(v, c.NoDuplicateFiles)
		apply("noduplicatefiles", v)
	}
	if v, ok := get(env, "adddir_exclude"); ok {
		c.AddDirExclude = splitMulti(v)
		apply("adddir_exclude", v)
	}
	if v, ok := get(env, "adddir_match"); ok {
		c.AddDirMatch = splitMulti(v)
		apply("adddir_match", v)
	}
	if v, ok := get(env, "adddir_min_size"); ok && v != "" {
		if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
			c.AddDirMinSize = n
			apply("adddir_min_size", v)
		}
	}
	if v, ok := get(env, "autoaddann"); ok && v != "" {
		c.AutoAddAnn = yesNo(v, c.AutoAddAnn)
		apply("autoaddann", v)
	}
	if v, ok := get(env, "nat_sort"); ok && v != "" {
		c.NaturalSort = yesNo(v, c.NaturalSort)
		apply("nat_sort", v)
	}
	if v, ok := get(env, "nocrc32"); ok && v != "" {
		c.NoCRC32 = yesNo(v, c.NoCRC32)
		apply("nocrc32", v)
	}
	if v, ok := get(env, "nomd5sum"); ok && v != "" {
		c.NoMD5Sum = yesNo(v, c.NoMD5Sum)
		apply("nomd5sum", v)
	}
	if v, ok := get(env, "auto_crc_check"); ok && v != "" {
		c.AutoCRCCheck = yesNo(v, c.AutoCRCCheck)
		apply("auto_crc_check", v)
	}
	if v, ok := get(env, "verbose_crc32"); ok && v != "" {
		c.VerboseCRC32 = yesNo(v, c.VerboseCRC32)
		apply("verbose_crc32", v)
	}
	if v, ok := get(env, "autocrc_exclude"); ok {
		c.AutoCRCExclude = splitMulti(v)
		apply("autocrc_exclude", v)
	}
	if v, ok := get(env, "xdcclistfile"); ok && v != "" {
		c.XDCCListFile = strings.TrimSpace(v)
		apply("xdcclistfile", v)
	}
	if v, ok := get(env, "tcp_nodelay"); ok && v != "" {
		c.TCPNoDelay = yesNo(v, c.TCPNoDelay)
		apply("tcp_nodelay", v)
	}
	if v, ok := get(env, "tcp_buffer_size"); ok && v != "" {
		c.TCPBufferSize = speedToBytes(v, c.TCPBufferSize)
		apply("tcp_buffer_size", v)
	}
	if v, ok := get(env, "uploadhost"); ok {
		c.UploadAllow = splitMulti(v)
		apply("uploadhost", v)
	}
	if v, ok := get(env, "uploadminspace"); ok && v != "" {
		if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
			c.UploadMinSpace = n * 1024 * 1024
			apply("uploadminspace", v)
		}
	}
	if v, ok := get(env, "cache_dir"); ok && v != "" {
		c.CacheDir = strings.TrimSpace(v)
		apply("cache_dir", v)
	}
	if v, ok := get(env, "cache_size"); ok && v != "" {
		if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
			c.CacheSize = n * 1024 * 1024
			apply("cache_size", v)
		}
	}
	if v, ok := get(env, "cache_prewarm_rate"); ok && v != "" {
		c.CachePrewarmRate = speedToBytes(v, c.CachePrewarmRate)
		apply("cache_prewarm_rate", v)
	}
	if v, ok := get(env, "cache_protected_ttl"); ok && v != "" {
		c.CacheProtectedTTL = atoiOr(v, c.CacheProtectedTTL)
		apply("cache_protected_ttl", v)
	}
	if v, ok := get(env, "restrictlist"); ok && v != "" {
		c.RestrictList = yesNo(v, c.RestrictList)
		apply("restrictlist", v)
	}
	if v, ok := get(env, "restrictsend"); ok && v != "" {
		c.RestrictSend = yesNo(v, c.RestrictSend)
		apply("restrictsend", v)
	}
	if v, ok := get(env, "need_voice"); ok && v != "" {
		c.NeedVoice = yesNo(v, c.NeedVoice)
		apply("need_voice", v)
	}
	if v, ok := get(env, "need_level"); ok && v != "" {
		c.NeedLevel = atoiOr(v, c.NeedLevel)
		apply("need_level", v)
	}
	if v, ok := get(env, "restrictprivlist"); ok && v != "" {
		c.RestrictPrivList = yesNo(v, c.RestrictPrivList)
		apply("restrictprivlist", v)
	}
	if v, ok := get(env, "restrictprivlistmsg"); ok && v != "" {
		c.RestrictPrivListMsg = strings.TrimSpace(v)
		apply("restrictprivlistmsg", v)
	}
	if v, ok := get(env, "announce_size"); ok && v != "" {
		c.AnnounceSize = yesNo(v, c.AnnounceSize)
		apply("announce_size", v)
	}
	if v, ok := get(env, "announce_date"); ok && v != "" {
		c.AnnounceDate = yesNo(v, c.AnnounceDate)
		apply("announce_date", v)
	}
	if v, ok := get(env, "status_time_dcc_chat"); ok && v != "" {
		c.StatusInterval = atoiOr(v, c.StatusInterval)
		apply("status_time_dcc_chat", v)
	}
	if v, ok := get(env, "old_statefile"); ok && v != "" {
		c.OldStateFile = strings.TrimSpace(v)
		apply("old_statefile", v)
	}
	if v, ok := get(env, "flood_protection_rate"); ok && v != "" {
		c.FloodProtectionRate = atoiOr(v, c.FloodProtectionRate)
		apply("flood_protection_rate", v)
	}
	if v, ok := get(env, "autoignore_time"); ok && v != "" {
		c.AutoIgnoreTime = atoiOr(v, c.AutoIgnoreTime)
		apply("autoignore_time", v)
	}
	if v, ok := get(env, "autoignore_exclude"); ok {
		c.AutoIgnoreExclude = splitMulti(v)
		apply("autoignore_exclude", v)
	}

	applied = append(applied, applyNetworkOverrides(c, env)...)
	return applied
}

// applyNetworkOverrides rebuilds c.Networks from IROFFER_NETWORK_COUNT and the
// IROFFER_NETWORK_<n>_<DIRECTIVE> variables, letting an instance's nick/server/
// channel live in .env while the config file stays shared. It returns the
// applied override descriptions.
func applyNetworkOverrides(c *Config, env map[string]string) []string {
	count := 0
	if v, ok := env["IROFFER_NETWORK_COUNT"]; ok {
		count = atoiOr(v, 0)
	}
	if count <= 0 {
		return nil
	}

	var applied []string
	nets := make([]Network, count)
	for i := range nets {
		n := i + 1
		nets[i] = Network{Port: 6667}
		pre := fmt.Sprintf("IROFFER_NETWORK_%d_", n)
		set := func(key, val string) { applied = append(applied, fmt.Sprintf("network_%d_%s=%s", n, key, val)) }

		if v, ok := env[pre+"NAME"]; ok {
			nets[i].Name = strings.TrimSpace(v)
			set("name", v)
		}
		if v, ok := env[pre+"SERVER"]; ok {
			nets[i].Server, nets[i].Port = splitServerSpec(v, "", 6667)
			set("server", v)
		}
		if v, ok := env[pre+"CONNECTIONMETHOD"]; ok {
			nets[i].SSL = strings.EqualFold(strings.TrimSpace(v), "ssl")
			set("connectionmethod", v)
		}
		if v, ok := netVar(env, pre, "USER_NICK", "USERNAME"); ok {
			nets[i].Nick = v
			set("user_nick", v)
		}
		if v, ok := env[pre+"CHANNEL"]; ok {
			for _, spec := range splitMulti(v) {
				ch, k, na := splitChannelSpec(spec)
				nets[i].Channels = append(nets[i].Channels, Channel{Name: ch, Key: k, NoAnnounce: na})
			}
			set("channel", v)
		}
		if v, ok := netVar(env, pre, "SASL_USERNAME", "SASL_USER"); ok {
			nets[i].SASLUser = v
			set("sasl_username", v)
		}
		if v, ok := netVar(env, pre, "SASL_PASSWORD", "SASL_PASS"); ok {
			nets[i].SASLPass = v
			set("sasl_password", v)
		}
	}
	c.Networks = nets
	*c = ensureNetworks(*c)
	return applied
}

// netVar returns the first non-empty IROFFER_NETWORK_<n>_<name> variable among
// the given alternative names.
func netVar(env map[string]string, prefix string, names ...string) (string, bool) {
	for _, name := range names {
		if v, ok := env[prefix+name]; ok && v != "" {
			return v, true
		}
	}
	return "", false
}

func environMap(environ []string) map[string]string {
	env := make(map[string]string, len(environ))
	for _, kv := range environ {
		if i := strings.IndexByte(kv, '='); i >= 0 {
			env[kv[:i]] = kv[i+1:]
		}
	}
	return env
}

// get looks up an IROFFER_<DIRECTIVE> environment variable.
func get(env map[string]string, directive string) (string, bool) {
	v, ok := env["IROFFER_"+strings.ToUpper(directive)]
	return v, ok
}

// splitMulti splits a ";;"-separated multi-value directive.
func splitMulti(s string) []string {
	parts := strings.Split(s, ";;")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// firstMulti returns the first ";;"-separated value, trimmed.
func firstMulti(s string) string {
	return splitMulti(s)[0]
}
