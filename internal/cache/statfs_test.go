package cache

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// /dev/shm is a tmpfs on every Linux system, containers included, so it is the
// positive control for tmpfs detection.
func TestStatDetectsTmpfs(t *testing.T) {
	info, err := Stat("/dev/shm")
	if err != nil {
		t.Fatalf("Stat(/dev/shm): %v", err)
	}
	if !info.IsTmpfs {
		t.Fatalf("/dev/shm: Type = %#x, want tmpfs %#x", info.Type, int64(tmpfsMagic))
	}
	if info.Kind() != "tmpfs" {
		t.Fatalf("Kind() = %q, want %q", info.Kind(), "tmpfs")
	}
	if info.TotalBytes <= 0 || info.Bsize <= 0 {
		t.Fatalf("/dev/shm: %+v", info)
	}
}

// The negative control: a container's root is overlayfs (0x794c7630), not
// tmpfs. This is the mistake "just point cache_dir at / or /tmp" would make —
// the cache would silently be disk-backed. /tmp is deliberately NOT asserted
// here: it is a tmpfs on many desktop hosts, so a hard assertion would be a
// false failure outside Docker.
func TestStatRootIsNotTmpfs(t *testing.T) {
	info, err := Stat("/")
	if err != nil {
		t.Fatalf("Stat(/): %v", err)
	}
	if info.IsTmpfs {
		t.Fatalf("/ reported as tmpfs (Type %#x); this test expects a disk-backed root", info.Type)
	}
	if info.TotalBytes <= 0 {
		t.Fatalf("/: %+v", info)
	}
	t.Logf("/ is %s, %d bytes total", info.Kind(), info.TotalBytes)
}

// Writing into a tmpfs must reduce AvailBytes. This is what makes statfs — not
// an in-process counter — the authority for the eviction loop, and it is the
// property that lets a rebuilt index trust the filesystem after a restart.
func TestStatAvailTracksTmpfsUsage(t *testing.T) {
	dir := filepath.Join("/dev/shm", "dinoga-cache-stat-test")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Skipf("cannot create %s: %v", dir, err)
	}
	defer os.RemoveAll(dir)

	before, err := Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	const size = 1 << 20
	if err := os.WriteFile(filepath.Join(dir, "blob"), make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
	after, err := Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if after.AvailBytes >= before.AvailBytes {
		t.Fatalf("AvailBytes did not fall after writing %d bytes: before %d, after %d",
			size, before.AvailBytes, after.AvailBytes)
	}
	if dropped := before.AvailBytes - after.AvailBytes; dropped < size {
		t.Fatalf("AvailBytes fell by %d, want at least %d", dropped, size)
	}
}

func TestStatMissingDir(t *testing.T) {
	if _, err := Stat(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("Stat on a missing directory must fail")
	}
}

func TestParseMemoryLimit(t *testing.T) {
	cases := []struct {
		in     string
		wantOK bool
		want   int64
	}{
		{"max\n", false, 0},
		{"", false, 0},
		{"   \n", false, 0},
		{"67108864\n", true, 67108864},
		{"9223372036854771712", false, 0}, // cgroup v1 unlimited sentinel
		{"-1", false, 0},
		{"garbage", false, 0},
	}
	for _, tc := range cases {
		got, ok := parseMemoryLimit(tc.in)
		if ok != tc.wantOK || got != tc.want {
			t.Errorf("parseMemoryLimit(%q) = %d, %v; want %d, %v", tc.in, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestBudgetPicksTheSmallestCeiling(t *testing.T) {
	const gib = int64(1024 * 1024 * 1024)
	fs := FSInfo{Type: tmpfsMagic, IsTmpfs: true, TotalBytes: 100 * gib, AvailBytes: 100 * gib, Bsize: 4096}

	got, warns := Budget(10*gib, fs, 0)
	if got != 10*gib || len(warns) != 0 {
		t.Fatalf("configured smallest: got %d, %v", got, warns)
	}

	got, warns = Budget(200*gib, fs, 0)
	if got != 100*gib || len(warns) != 1 {
		t.Fatalf("filesystem smallest: got %d, %v", got, warns)
	}

	// A 64 GiB limit leaves 4 GiB headroom (limit/16 beats the 64 MiB floor).
	want := 64*gib - 64*gib/headroomDivisor
	got, warns = Budget(100*gib, fs, 64*gib)
	if got != want {
		t.Fatalf("memory limit smallest: got %d, want %d", got, want)
	}
	if len(warns) == 0 {
		t.Fatal("expected a tmpfs-mount-exceeds-memory-limit warning")
	}

	if got, warns := Budget(0, fs, 64*gib); got != 0 || len(warns) != 0 {
		t.Fatalf("disabled: got %d, %v", got, warns)
	}
}

// An NVMe cache has no cgroup interaction, so it must not warn about OOM-kill.
func TestBudgetNoOOMWarningForNonTmpfs(t *testing.T) {
	const gib = int64(1024 * 1024 * 1024)
	fs := FSInfo{Type: 0x58465342, TotalBytes: 1000 * gib, AvailBytes: 900 * gib, Bsize: 4096} // XFS
	_, warns := Budget(100*gib, fs, 64*gib)
	for _, w := range warns {
		if strings.Contains(w, "OOM-kill") {
			t.Fatalf("non-tmpfs cache must not warn about OOM-kill: %q", w)
		}
	}
}

// A small memory limit must fall back to the absolute headroom floor, since
// limit/16 would be too small to run in.
func TestBudgetHeadroomFloorForSmallLimits(t *testing.T) {
	const mib = int64(1024 * 1024)
	fs := FSInfo{Type: tmpfsMagic, IsTmpfs: true, TotalBytes: 512 * mib, AvailBytes: 512 * mib, Bsize: 4096}
	got, _ := Budget(512*mib, fs, 128*mib)
	if want := 128*mib - headroomFloor; got != want {
		t.Fatalf("headroom floor: got %d, want %d", got, want)
	}
}

func TestSwapTotalReadable(t *testing.T) {
	// No value is asserted — swap presence varies by host. Only that reading
	// /proc/meminfo succeeds on Linux and yields a non-negative count.
	n, ok := SwapTotal()
	if !ok {
		t.Skip("/proc/meminfo unreadable")
	}
	if n < 0 {
		t.Fatalf("SwapTotal = %d", n)
	}
}
