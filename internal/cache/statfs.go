// Package cache implements dinoga's optional warm-cache tier.
//
// Warm packs are staged in an operator-supplied directory — a tmpfs mount for
// RAM, or an NVMe/SSD path — and served from there instead of re-reading origin
// storage on every transfer. The tier is opt-in and nil-safe: when it is
// disabled every hook in internal/irc is a no-op and the bot behaves exactly as
// it did before.
//
// dinoga never creates or mounts the cache filesystem. It detects what it has
// been pointed at (Stat), works out how much of it may be used (Budget), and
// stays inside that.
package cache

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
)

// Filesystem magics from linux/magic.h. The Go standard library exports none of
// them — syscall.TMPFS_MAGIC lives only in golang.org/x/sys/unix, which dinoga
// deliberately does not depend on — so they are defined here.
//
// Compare with == only, never a range: V9FS_MAGIC (0x01021997) sits three away
// from tmpfs, and RAMFS_MAGIC/HUGETLBFS_MAGIC (0x958458f6) are unrelated.
const (
	tmpfsMagic     = 0x01021994
	overlayfsMagic = 0x794c7630
)

// Headroom left for the process when a container memory limit applies. The
// larger of the floor and limit/headroomDivisor is used.
const (
	headroomFloor   = int64(64 << 20) // 64 MiB
	headroomDivisor = int64(16)
)

// FSInfo describes the filesystem a directory lives on.
type FSInfo struct {
	Type       int64 // raw f_type magic
	IsTmpfs    bool  // Type == tmpfsMagic
	TotalBytes int64 // Blocks * Bsize
	AvailBytes int64 // Bavail * Bsize
	Bsize      int64 // fundamental block size — read, never assumed
}

// Kind names the filesystem for log output.
func (f FSInfo) Kind() string {
	switch f.Type {
	case tmpfsMagic:
		return "tmpfs"
	case overlayfsMagic:
		return "overlayfs"
	default:
		return fmt.Sprintf("other(0x%x)", f.Type)
	}
}

// Stat reports the filesystem backing dir.
//
// Bsize comes from the statfs result rather than a constant: it is 4096 on a
// conventional tmpfs but differs under the huge= mount option. Total is
// Blocks*Bsize, which maps 1:1 onto a tmpfs size= option, and Avail is
// Bavail*Bsize, which reaches exactly 0 when the mount is full.
func Stat(dir string) (FSInfo, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return FSInfo{}, err
	}
	bsize := int64(st.Bsize)
	if bsize <= 0 {
		bsize = 4096
	}
	return FSInfo{
		Type:       int64(st.Type),
		IsTmpfs:    int64(st.Type) == tmpfsMagic,
		TotalBytes: int64(st.Blocks) * bsize,
		AvailBytes: int64(st.Bavail) * bsize,
		Bsize:      bsize,
	}, nil
}

// cgroup memory-limit locations. Version 2 is detected by the presence of its
// controllers file; version 1 is the fallback.
const (
	cgroupV2Marker = "/sys/fs/cgroup/cgroup.controllers"
	cgroupV2Limit  = "/sys/fs/cgroup/memory.max"
	cgroupV1Limit  = "/sys/fs/cgroup/memory/memory.limit_in_bytes"
)

// MemoryLimit returns the container's memory limit in bytes. ok is false when
// there is no limit — cgroup v2 writes the literal "max", and cgroup v1 writes
// an effectively infinite value — or when no cgroup memory controller can be
// read at all.
//
// This matters because tmpfs pages are charged to the container's cgroup as
// shmem: with a limit set, an overfilled cache gets the process OOM-killed
// instead of returning a clean ENOSPC, and Docker does not reconcile a tmpfs
// size= against the memory limit. Callers must compare the two and warn.
func MemoryLimit() (limit int64, ok bool) {
	path := cgroupV1Limit
	if _, err := os.Stat(cgroupV2Marker); err == nil {
		path = cgroupV2Limit
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	return parseMemoryLimit(string(data))
}

// parseMemoryLimit interprets the contents of a cgroup memory-limit file.
// Split out from MemoryLimit so the sentinels are unit-testable without a
// container: cgroup v2 writes "max" when unlimited, and cgroup v1 writes
// PAGE_COUNTER_MAX, an effectively infinite sentinel.
func parseMemoryLimit(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	if s == "" || s == "max" {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 || n > int64(1)<<62 {
		return 0, false
	}
	return n, true
}

// SwapTotal returns the host's SwapTotal from /proc/meminfo, or ok=false when
// it cannot be read. It is logged at startup because with swap present tmpfs
// pages can be silently swapped out, which defeats the point of a RAM cache;
// without swap they are pinned until unlinked.
func SwapTotal() (bytes int64, ok bool) {
	return meminfoBytes("SwapTotal:")
}

func meminfoBytes(key string) (int64, bool) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, key) {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return 0, false
		}
		n, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			return 0, false
		}
		return n * 1024, true // /proc/meminfo reports kB
	}
	return 0, false
}

// Budget returns how many bytes the cache may occupy, plus warnings the
// operator should see. It is the minimum of the configured size, the
// filesystem's own capacity, and — when a container memory limit applies — that
// limit less headroom.
//
// memLimit <= 0 means "no limit known". The cgroup term is what stops a cache
// sized to its mount from OOM-killing the container instead of failing cleanly.
func Budget(configured int64, fs FSInfo, memLimit int64) (effective int64, warnings []string) {
	if configured <= 0 {
		return 0, nil
	}
	effective = configured

	if fs.TotalBytes > 0 && fs.TotalBytes < effective {
		warnings = append(warnings, fmt.Sprintf(
			"cache_size %d exceeds the %s capacity (%d bytes); using %d",
			configured, fs.Kind(), fs.TotalBytes, fs.TotalBytes))
		effective = fs.TotalBytes
	}

	if memLimit > 0 {
		if fs.IsTmpfs && fs.TotalBytes > memLimit {
			warnings = append(warnings, fmt.Sprintf(
				"the tmpfs mount is %d bytes but the container memory limit is %d: "+
					"tmpfs pages are charged to the cgroup as shmem, so filling the mount "+
					"will OOM-kill the process instead of returning ENOSPC. Reduce the "+
					"tmpfs size= or raise the memory limit",
				fs.TotalBytes, memLimit))
		}
		headroom := headroomFloor
		if frac := memLimit / headroomDivisor; frac > headroom {
			headroom = frac
		}
		if room := memLimit - headroom; room > 0 && room < effective {
			warnings = append(warnings, fmt.Sprintf(
				"cache budget reduced from %d to %d to stay under the container memory "+
					"limit of %d less %d headroom",
				effective, room, memLimit, headroom))
			effective = room
		}
	}

	if effective < 0 {
		effective = 0
	}
	return effective, warnings
}
