// Package packs lists the files offered over XDCC.
//
// Scan is deliberately O(number of files): it never hashes file contents.
// MD5 and CRC32 checksums are computed only on demand (via the MD5/CRC32
// methods or the batch Hash function) and memoized per pack.
package packs

import (
	"crypto/md5"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

var crcTable = crc32.MakeTable(crc32.IEEE)

// Pack is a single file offered over XDCC.
//
// Number is the 1-based position in the listing (assigned by Scan). MD5 and
// CRC32 are not part of the base scan: they are computed lazily and memoized.
// Use p.MD5(), p.CRC32(), p.Hash(), or the package-level Hash to populate
// them. The checksums are memoized through an internal pointer, so value
// copies made after a pack has been hashed share the cached result.
type Pack struct {
	Number  int
	Name    string
	Path    string
	Size    int64
	ModTime time.Time
	Desc    string // optional operator/user-facing description (set by `chdesc`)
	Gets    int64  // times this pack has been transferred (tracked by the bot, not from disk)

	Dev uint64 // filesystem device of the file (change detection / inode dedup)
	Ino uint64 // filesystem inode of the file (change detection / inode dedup)

	hash *hashState // memoized checksums; shared by copies of this pack
}

type hashState struct {
	once  sync.Once
	md5   string
	crc32 uint32
	err   error
}

// Option customises Scan.
type Option func(*options)

type options struct {
	recurse     bool
	match       []string // include only names matching one of these globs
	exclude     []string // skip names matching one of these globs
	minSize     int64    // skip files smaller than this (bytes)
	naturalSort bool
	dedup       bool
	hashes      bool
	progress    func(dirs, files int) // called as the walk advances (may be nil)
}

// WithRecurse descends into subdirectories recursively.
func WithRecurse() Option {
	return func(o *options) { o.recurse = true }
}

// WithMatch keeps only files whose base name matches at least one of the
// given glob patterns (using path.Match). Multiple calls are combined (OR).
func WithMatch(patterns ...string) Option {
	return func(o *options) { o.match = append(o.match, patterns...) }
}

// WithExclude skips files whose base name matches at least one of the given
// glob patterns (using path.Match). Multiple calls are combined (OR).
func WithExclude(patterns ...string) Option {
	return func(o *options) { o.exclude = append(o.exclude, patterns...) }
}

// WithMinSize skips files smaller than size bytes.
func WithMinSize(size int64) Option {
	return func(o *options) { o.minSize = size }
}

// WithNaturalSort orders the listing with natural (strnatcmp-style) string
// ordering instead of plain lexicographic ordering.
func WithNaturalSort() Option {
	return func(o *options) { o.naturalSort = true }
}

// WithDedup removes duplicate files that share the same name and size,
// keeping the first occurrence in sorted order (iroffer-style noduplicatefiles).
func WithDedup() Option {
	return func(o *options) { o.dedup = true }
}

// WithHashes computes MD5 and CRC32 for every file as part of the scan. This
// is a compatibility option for callers that still need eager hashing; it
// reintroduces O(total bytes) work and should not be used for large listings.
func WithHashes() Option {
	return func(o *options) { o.hashes = true }
}

// WithProgress registers a callback invoked as the walk advances, with the
// directories and files seen so far. It is called on the walking goroutine and
// must be cheap (throttle in the caller).
func WithProgress(fn func(dirs, files int)) Option {
	return func(o *options) { o.progress = fn }
}

// Scan lists the regular files under dir and numbers them consecutively.
// The default scan is O(number of files) and never reads file contents:
// MD5/CRC32 are only computed when explicitly requested. opts may be passed
// to enable recursion, filtering, natural sorting, de-duplication, or eager
// hashing.
func Scan(dir string, opts ...Option) ([]Pack, error) {
	o := &options{}
	for _, opt := range opts {
		opt(o)
	}

	var out []Pack
	if o.recurse {
		var dirs, files int
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				dirs++
				if o.progress != nil {
					o.progress(dirs, files)
				}
				return nil
			}
			info, err := d.Info()
			if err != nil || !info.Mode().IsRegular() {
				return nil
			}
			if !accept(o, d.Name(), info) {
				return nil
			}
			out = append(out, newPack(p, d.Name(), info))
			files++
			if o.progress != nil {
				o.progress(dirs, files)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	} else {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		out = make([]Pack, 0, len(entries))
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			info, err := e.Info()
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			if !accept(o, e.Name(), info) {
				continue
			}
			out = append(out, newPack(filepath.Join(dir, e.Name()), e.Name(), info))
		}
	}

	sortPacklist(out, o.naturalSort)
	if o.dedup {
		out = dedup(out)
	}
	for i := range out {
		out[i].Number = i + 1
	}

	if o.hashes {
		// Best-effort, matching the old tolerant behaviour: unreadable files
		// simply end up with an empty MD5 and CRC32 of 0.
		for i := range out {
			_ = out[i].Hash()
		}
	}
	return out, nil
}

func newPack(path, name string, info fs.FileInfo) Pack {
	dev, ino := statIdentity(info)
	return Pack{
		Name:    name,
		Path:    path,
		Size:    info.Size(),
		ModTime: info.ModTime(),
		hash:    &hashState{},
		Dev:     dev,
		Ino:     ino,
	}
}

// statIdentity returns the filesystem device+inode for change detection and
// inode-level dedup, or (0,0) when unavailable.
func statIdentity(info fs.FileInfo) (uint64, uint64) {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Dev), uint64(st.Ino)
	}
	return 0, 0
}

// FromPath builds a Pack for a single file path, statting it for its name,
// size, and modification time. It is used by runtime pack management
// (the admin `addpack` command) to add files that may live outside the
// scanned directory.
func FromPath(p string) (Pack, error) {
	info, err := os.Stat(p)
	if err != nil {
		return Pack{}, err
	}
	if !info.Mode().IsRegular() {
		return Pack{}, fmt.Errorf("not a regular file: %s", p)
	}
	return newPack(filepath.Clean(p), filepath.Base(p), info), nil
}

// WalkNames returns the full paths of every non-directory entry under root,
// recursively and without stat'ing the files themselves. It is a thin wrapper
// over WalkCensus for callers that only need the file list.
func WalkNames(root string, opts ...Option) ([]string, error) {
	files, _, err := WalkCensus(root, opts...)
	return files, err
}

// WalkCensus returns the full paths of every non-directory entry under root
// (recursively, without stat'ing those files) plus a map of every directory's
// mtime (one stat per directory). The match/exclude globs apply to file base
// names. This is a single pass, so the network cost is O(directories) reads
// plus O(entries) local work — cheap over SMB/NFS/rclone.
func WalkCensus(root string, opts ...Option) ([]string, map[string]int64, error) {
	o := &options{}
	for _, opt := range opts {
		opt(o)
	}

	var files []string
	dirTimes := map[string]int64{}
	var dirs int
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			dirs++
			info, err := d.Info()
			if err == nil {
				dirTimes[p] = info.ModTime().UnixNano()
			}
			if o.progress != nil {
				o.progress(dirs, len(files))
			}
			return nil
		}
		name := d.Name()
		if len(o.match) > 0 && !matchesAny(o.match, name) {
			return nil
		}
		if len(o.exclude) > 0 && matchesAny(o.exclude, name) {
			return nil
		}
		files = append(files, p)
		if o.progress != nil {
			o.progress(dirs, len(files))
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	sort.Strings(files)
	return files, dirTimes, nil
}

// accept reports whether a file matches the scan filters (used once a stat is
// available, e.g. for min-size).
func accept(o *options, name string, info fs.FileInfo) bool {
	if info.Size() < o.minSize {
		return false
	}
	if len(o.match) > 0 && !matchesAny(o.match, name) {
		return false
	}
	if len(o.exclude) > 0 && matchesAny(o.exclude, name) {
		return false
	}
	return true
}

func matchesAny(patterns []string, name string) bool {
	for _, p := range patterns {
		if ok, err := path.Match(p, name); err == nil && ok {
			return true
		}
	}
	return false
}

func sortPacklist(out []Pack, natural bool) {
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Name == out[j].Name {
			return out[i].Path < out[j].Path
		}
		if natural {
			return naturalLess(out[i].Name, out[j].Name)
		}
		return out[i].Name < out[j].Name
	})
}

type dedupKey struct {
	name string
	size int64
}

func dedup(out []Pack) []Pack {
	seen := make(map[dedupKey]struct{}, len(out))
	n := 0
	for _, p := range out {
		key := dedupKey{name: p.Name, size: p.Size}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out[n] = p
		n++
	}
	return out[:n]
}

// Hash computes (once) and memoizes the MD5 and CRC32 of this pack.
func (p *Pack) Hash() error {
	h := p.hash
	if h == nil {
		h = &hashState{}
		p.hash = h
	}
	h.once.Do(func() {
		h.md5, h.crc32, h.err = fileHashes(p.Path)
	})
	return h.err
}

// MD5 returns the file's MD5 digest (lowercase hex), computing and memoizing
// it on first use. It returns "" if the file cannot be read.
func (p *Pack) MD5() string {
	if p.Hash() != nil {
		return ""
	}
	return p.hash.md5
}

// CRC32 returns the file's CRC-32 (IEEE) checksum, computing and memoizing it
// on first use. It returns 0 if the file cannot be read.
func (p *Pack) CRC32() uint32 {
	if p.Hash() != nil {
		return 0
	}
	return p.hash.crc32
}

// Hash computes and memoizes the MD5 and CRC32 of every pack, stopping at the
// first error. This is the explicit batch form of the lazy per-pack methods.
func Hash(packs []Pack) error {
	for i := range packs {
		if err := packs[i].Hash(); err != nil {
			return err
		}
	}
	return nil
}

func fileHashes(path string) (string, uint32, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()

	md5h := md5.New()
	crc32h := crc32.New(crcTable)
	if _, err := io.Copy(io.MultiWriter(md5h, crc32h), f); err != nil {
		return "", 0, err
	}
	return fmt.Sprintf("%x", md5h.Sum(nil)), crc32h.Sum32(), nil
}

// CRC32Hex renders n as the 8-char uppercase hex used by the filename CRC
// convention and iroffer's "CRC32 verified" output.
func CRC32Hex(n uint32) string { return fmt.Sprintf("%08X", n) }

// VerifyCRC32 returns the iroffer auto_crc_check verdict for a filename given
// its computed CRC32: "ok" when the filename embeds the matching CRC32, "bad"
// when it embeds a different 8-hex run, or "none" when there is no 8-hex run.
func VerifyCRC32(filename string, crc uint32) string {
	base := filepath.Base(filename)
	if i := strings.LastIndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	base = strings.ToUpper(base)
	if strings.Contains(base, CRC32Hex(crc)) {
		return "ok"
	}
	if has8HexRun(base) {
		return "bad"
	}
	return "none"
}

// has8HexRun reports whether s contains 8+ consecutive hex digits.
func has8HexRun(s string) bool {
	run := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= '0' && c <= '9') || (c >= 'A' && c <= 'F') {
			run++
			if run >= 8 {
				return true
			}
		} else {
			run = 0
		}
	}
	return false
}

// DisplayName returns the pack's user-facing name: the description when set
// (chdesc), otherwise the filename.
func (p Pack) DisplayName() string {
	if p.Desc != "" {
		return p.Desc
	}
	return p.Name
}

// PacklistWidths returns the dinoex pack-list column widths: left is the number
// of digits in the total pack count (the pack-number field width, capped at 5)
// and gets is the number of digits in the largest gets count (the hit-count
// field width). Together they reproduce iroffer's `#%-*u %*ux` alignment.
func PacklistWidths(pl []Pack) (left, gets int) {
	left = digitCount(int64(len(pl)))
	var maxGets int64
	for _, p := range pl {
		if p.Gets > maxGets {
			maxGets = p.Gets
		}
	}
	return left, digitCount(maxGets)
}

// digitCount matches dinoex's a_xdl_len (1..5), saturating at 5 for very large
// pack lists.
func digitCount(n int64) int {
	switch {
	case n < 10:
		return 1
	case n < 100:
		return 2
	case n < 1000:
		return 3
	case n < 10000:
		return 4
	default:
		return 5
	}
}

// SizeString renders a byte count in iroffer's sizestr style: "<1k", integer
// "NNNK", or "N.NM"/"NNNM" (and G/T/P following the same <9.5 threshold).
func SizeString(n int64) string {
	if n <= 0 {
		return "0"
	}
	if n < 1024 {
		return "<1k"
	}
	val := float64(n)
	units := "KMGTP"
	for i := 0; i < len(units); i++ {
		val /= 1024.0
		if i > 0 && val < 9.5 {
			return fmt.Sprintf("%.1f%c", val, units[i])
		}
		if val < 999.5 {
			return fmt.Sprintf("%.0f%c", val, units[i])
		}
	}
	return fmt.Sprintf("%.0fE", val)
}

// Less reports whether a sorts before b using the natural (strnatcmp-style)
// ordering. It is exported so callers that merge and re-sort a scanned listing
// (the IRC front-end) can use the exact same order as Scan's WithNaturalSort.
func Less(a, b string) bool { return naturalLess(a, b) }

// naturalLess implements a strnatcmp-style ordering: runs of digits compare
// numerically (leading zeros ignored, with fewer leading zeros first on ties),
// and everything else compares case-insensitively with a byte-order tiebreak.
func naturalLess(a, b string) bool {
	ai, bi := 0, 0
	for {
		if ai >= len(a) {
			return bi < len(b)
		}
		if bi >= len(b) {
			return false
		}

		ca, cb := a[ai], b[bi]
		if isDigit(ca) && isDigit(cb) {
			az, bz := 0, 0
			for ai < len(a) && a[ai] == '0' {
				ai++
				az++
			}
			for bi < len(b) && b[bi] == '0' {
				bi++
				bz++
			}
			as, bs := ai, bi
			for ai < len(a) && isDigit(a[ai]) {
				ai++
			}
			for bi < len(b) && isDigit(b[bi]) {
				bi++
			}
			aLen, bLen := ai-as, bi-bs
			if aLen != bLen {
				return aLen < bLen
			}
			if a[as:ai] != b[bs:bi] {
				return a[as:ai] < b[bs:bi]
			}
			if az != bz {
				return az < bz
			}
			continue
		}

		la, lb := asciiLower(ca), asciiLower(cb)
		if la != lb {
			return la < lb
		}
		if ca != cb {
			return ca < cb
		}
		ai++
		bi++
	}
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

func asciiLower(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}
