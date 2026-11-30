// State-authoritative pack list: load the persisted list on restart, then
// reconcile it incrementally against the disk on each autoadd_time tick. This
// keeps pack numbering stable (existing packs are never renumbered) and avoids
// a full O(files) scan on startup.
package irc

import (
	"log"
	"path/filepath"
	"strings"

	"github.com/jenga201/dinoga/internal/packs"
)

// changed reports whether a disk-stat'ed pack differs from the persisted one,
// i.e. the file was replaced or modified. Inode+device changes catch a replace
// even when size+mtime happen to match.
func changed(d, p packs.Pack) bool {
	return d.Dev != p.Dev || d.Ino != p.Ino || d.Size != p.Size || !d.ModTime.Equal(p.ModTime)
}

// dedupByName removes packs whose basename duplicates an earlier pack, choosing
// the better candidate: the one whose filename-embedded CRC32 matches its
// computed CRC, else the larger file.
func dedupByName(pl []packs.Pack) []packs.Pack {
	byName := make(map[string]int, len(pl))
	out := make([]packs.Pack, 0, len(pl))
	for _, p := range pl {
		if i, ok := byName[p.Name]; ok {
			if packBetter(p, out[i]) {
				out[i] = p
			}
			continue
		}
		byName[p.Name] = len(out)
		out = append(out, p)
	}
	return out
}

func packBetter(a, b packs.Pack) bool {
	aOK := packs.VerifyCRC32(a.Name, a.CRC32()) == "ok"
	bOK := packs.VerifyCRC32(b.Name, b.CRC32()) == "ok"
	if aOK != bOK {
		return aOK
	}
	// No deciding hash (or both match): prefer the larger file.
	return a.Size > b.Size
}

// dedupByInode removes packs that reference the same physical file (hardlinks)
// by device+inode identity, keeping the larger file.
func dedupByInode(pl []packs.Pack) []packs.Pack {
	type id struct{ dev, ino uint64 }
	seen := make(map[id]int, len(pl))
	out := make([]packs.Pack, 0, len(pl))
	for _, p := range pl {
		if p.Ino == 0 {
			out = append(out, p)
			continue
		}
		key := id{p.Dev, p.Ino}
		if i, ok := seen[key]; ok {
			if p.Size > out[i].Size {
				out[i] = p
			}
			continue
		}
		seen[key] = len(out)
		out = append(out, p)
	}
	return out
}

// reconcile updates the authoritative pack list against the disk cheaply: a
// single recursive walk collects file names (no per-file stat) and each
// directory's mtime (one stat per directory). Missing and new files are
// detected from names; a changed parent-directory mtime is the cheap hint to
// re-stat just the packs in that directory, catching delete+create replacements
// without stat'ing the whole tree. In-place content overwrite of a file (which
// does not change its directory mtime) is detected by auto_crc_check / at send
// time instead.
func (c *Client) reconcile() error {
	dirs := c.cfg.ScanDirs()
	log.Printf("scan: reconciling %s ...", strings.Join(dirs, ", "))
	var names []string
	dirTimes := map[string]int64{}
	for _, dir := range dirs {
		n, dt, err := packs.WalkCensus(dir, c.scanOptions(dir)...)
		if err != nil {
			return err
		}
		names = append(names, n...)
		for k, v := range dt {
			dirTimes[k] = v
		}
	}
	present := make(map[string]bool, len(names))
	for _, n := range names {
		present[n] = true
	}

	c.mu.Lock()
	prev := append([]packs.Pack(nil), c.packlist...)
	existing := append([]packs.Pack(nil), c.packlist...)
	var verify []packs.Pack

	seen := make(map[string]bool, len(existing))
	maxNum := 0
	for i := range existing {
		p := &existing[i]
		seen[p.Path] = true
		if p.Number > maxNum {
			maxNum = p.Number
		}
		if c.excluded[p.Path] {
			continue
		}
		if _, isExtra := c.extras[p.Path]; isExtra {
			// Extras live outside filedir (they are few), so stat them directly
			// to detect missing/replaced.
			np, err := packs.FromPath(p.Path)
			if err != nil {
				c.markUnavailableLocked(p.Path)
				continue
			}
			delete(c.unavailable, p.Path)
			if changed(np, *p) {
				p.Size, p.ModTime, p.Dev, p.Ino = np.Size, np.ModTime, np.Dev, np.Ino
				verify = append(verify, *p)
			}
			continue
		}
		// Scanned pack under filedir: presence comes from the names walk; a
		// changed parent-directory mtime is the cheap hint to re-stat just this
		// pack and detect a replacement (delete+create) cheaply.
		if !present[p.Path] {
			c.markUnavailableLocked(p.Path)
			continue
		}
		delete(c.unavailable, p.Path)
		parent := filepath.Dir(p.Path)
		prevMT, hadPrev := c.dirs[parent]
		curMT, hasCur := dirTimes[parent]
		// Re-stat when (a) a directory with a prior baseline changed mtime, or
		// (b) the pack was imported from a legacy iroffer state without a
		// stat identity (Size=Dev=Ino=0), so its size is filled in once.
		if (hadPrev && hasCur && prevMT != curMT) || (p.Dev == 0 && p.Ino == 0 && p.Size == 0) {
			np, err := packs.FromPath(p.Path)
			if err == nil && changed(np, *p) {
				p.Size, p.ModTime, p.Dev, p.Ino = np.Size, np.ModTime, np.Dev, np.Ino
				verify = append(verify, *p)
			}
		}
	}

	next := maxNum + 1
	for _, path := range names {
		if seen[path] || c.excluded[path] {
			continue
		}
		np, err := packs.FromPath(path)
		if err != nil {
			continue // disappeared between walk and stat, or non-regular
		}
		if np.Size < c.cfg.AddDirMinSize {
			continue
		}
		np.Number = next
		next++
		np.Desc = c.descs[path]
		np.Gets = c.gets[path]
		existing = append(existing, np)
		verify = append(verify, np)
	}

	existing = dedupByName(existing)
	if c.cfg.NoDuplicateFiles {
		existing = dedupByInode(existing)
	}
	c.pruneMapsLocked(existing)

	c.dirs = dirTimes
	c.packlist = existing
	c.mu.Unlock()

	log.Printf("packlist: reconciled %d pack(s)", len(existing))
	if c.cfg.AutoAddAnn {
		c.announceNew(prev, c.Packlist())
	}
	c.persist()
	log.Printf("persist: %d pack(s) saved", len(existing))
	c.queueCRCVerify(verify)
	return nil
}

// pruneMapsLocked drops desc/get/unavailable/extras entries for paths that no
// longer appear in the merged list (e.g. dedup losers). excluded and resume are
// intentionally left untouched.
func (c *Client) pruneMapsLocked(list []packs.Pack) {
	keep := make(map[string]bool, len(list))
	for _, p := range list {
		keep[p.Path] = true
	}
	for path := range c.descs {
		if !keep[path] {
			delete(c.descs, path)
		}
	}
	for path := range c.gets {
		if !keep[path] {
			delete(c.gets, path)
		}
	}
	for path := range c.unavailable {
		if !keep[path] {
			delete(c.unavailable, path)
		}
	}
	for path := range c.extras {
		if !keep[path] {
			delete(c.extras, path)
		}
	}
	// Rebuild name-keyed fallback indexes from the surviving list.
	c.descsByName = map[string]string{}
	c.getsByName = map[string]int64{}
	for _, p := range list {
		if p.Desc != "" {
			c.descsByName[p.Name] = p.Desc
		}
		if p.Gets > 0 {
			c.getsByName[p.Name] = p.Gets
		}
	}
}

func (c *Client) markUnavailableLocked(path string) {
	if c.unavailable == nil {
		c.unavailable = map[string]bool{}
	}
	c.unavailable[path] = true
}

// hasAuthoritativeList reports whether loadState produced a non-empty packlist
// (so the startup disk scan can be skipped).
func (c *Client) hasAuthoritativeList() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.packlist) > 0
}
