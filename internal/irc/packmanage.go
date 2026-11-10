// Runtime pack management: the admin `addpack`, `removepack`, and `chdesc`
// commands plus the state-persistence glue that keeps runtime mutations (added
// packs, descriptions, and removals) intact across rescans and restarts.
package irc

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jenga201/dinoga/internal/admin"
	"github.com/jenga201/dinoga/internal/dcc"
	"github.com/jenga201/dinoga/internal/packs"
	"github.com/jenga201/dinoga/internal/state"
)

// loadState restores the authoritative pack list plus runtime mutations from
// the state file. It is called once at startup, before any disk activity, so a
// restart does not re-scan filedir. A dropped-in iroffer binary statefile is
// migrated first (renamed *.bak and rewritten in the native binary format).
func (c *Client) loadState() {
	if c.cfg.StateFile == "" {
		return
	}
	if migrated, err := state.MigrateLegacy(c.cfg.StateFile); err != nil {
		log.Printf("state import: %v", err)
		return
	} else if migrated {
		log.Printf("state: imported legacy iroffer state from %s.bak", c.cfg.StateFile)
	}

	f, err := state.Load(c.cfg.StateFile)
	if err != nil {
		log.Printf("state load: %v", err)
		return
	}

	c.mu.Lock()
	c.descs = map[string]string{}
	c.descsByName = map[string]string{}
	c.gets = map[string]int64{}
	c.getsByName = map[string]int64{}
	c.extras = map[string]packs.Pack{}
	c.excluded = map[string]bool{}
	c.unavailable = map[string]bool{}
	c.dirs = nil
	c.packlist = nil
	if f.Dirs != nil {
		c.dirs = make(map[string]int64, len(f.Dirs))
		for k, v := range f.Dirs {
			c.dirs[k] = v
		}
	}
	if f.Resume != nil {
		c.resume = f.Resume
	} else {
		c.resume = map[string]int64{}
	}
	c.totalSent = f.TotalSent

	records := append([]state.PackRecord(nil), f.Packs...)
	records = append(records, f.Extras...)
	sort.SliceStable(records, func(i, j int) bool { return records[i].Number < records[j].Number })
	for _, rec := range records {
		p := recToPack(rec)
		c.packlist = append(c.packlist, p)
		if rec.Desc != "" {
			c.descs[rec.Path] = rec.Desc
			c.descsByName[p.Name] = rec.Desc
		}
		if rec.Gets > 0 {
			c.gets[rec.Path] = rec.Gets
			c.getsByName[p.Name] = rec.Gets
		}
		if rec.Unavailable {
			c.unavailable[rec.Path] = true
		}
	}
	for _, rec := range f.Extras {
		if p, ok := packByPathLocked(c.packlist, rec.Path); ok {
			c.extras[rec.Path] = p
		}
	}
	for _, path := range f.Excluded {
		c.excluded[path] = true
	}
	c.mu.Unlock()

	c.restoreMu.Lock()
	c.restoredQueue = append([]state.QueueRecord(nil), f.Queue...)
	c.restoreMu.Unlock()
}

// recToPack converts a persisted record back to a live pack. Name is derived
// from Path when the record lacks it (the native binary form stores only Path).
func recToPack(rec state.PackRecord) packs.Pack {
	name := rec.Name
	if name == "" && rec.Path != "" {
		name = filepath.Base(rec.Path)
	}
	return packs.Pack{
		Number:  rec.Number,
		Name:    name,
		Path:    rec.Path,
		Size:    rec.Size,
		ModTime: time.Unix(0, rec.ModTime),
		Desc:    rec.Desc,
		Gets:    rec.Gets,
		Dev:     rec.Dev,
		Ino:     rec.Ino,
	}
}

func packByPathLocked(pl []packs.Pack, path string) (packs.Pack, bool) {
	for _, p := range pl {
		if p.Path == path {
			return p, true
		}
	}
	return packs.Pack{}, false
}

// persist snapshots the current pack list (split into scanned packs vs runtime
// extras), descriptions, resume offsets, exclusions, and queue to the state
// file.
func (c *Client) persist() {
	if c.cfg.StateFile == "" {
		return
	}
	c.backupState()

	c.mu.RLock()
	packsSlice := make([]state.PackRecord, 0, len(c.packlist))
	extras := make([]state.PackRecord, 0, len(c.extras))
	for _, p := range c.packlist {
		rec := c.packRecord(p)
		if _, isExtra := c.extras[p.Path]; isExtra {
			extras = append(extras, rec)
		} else {
			packsSlice = append(packsSlice, rec)
		}
	}
	sort.Slice(packsSlice, func(i, j int) bool { return packsSlice[i].Number < packsSlice[j].Number })
	sort.Slice(extras, func(i, j int) bool { return extras[i].Number < extras[j].Number })

	excluded := make([]string, 0, len(c.excluded))
	for path := range c.excluded {
		excluded = append(excluded, path)
	}
	resume := make(map[string]int64, len(c.resume))
	for path, off := range c.resume {
		resume[path] = off
	}
	dirs := make(map[string]int64, len(c.dirs))
	for path, mt := range c.dirs {
		dirs[path] = mt
	}
	sort.Strings(excluded)
	c.mu.RUnlock()

	queue := c.queueSnapshot()

	if err := state.Save(c.cfg.StateFile, &state.File{
		Packs:     packsSlice,
		Extras:    extras,
		Excluded:  excluded,
		Resume:    resume,
		Queue:     queue,
		Dirs:      dirs,
		TotalSent: c.totalSent,
	}); err != nil {
		log.Printf("state save: %v", err)
	}

	c.exportPacklists()
}

// packRecord builds a persisted record from a live pack. Caller holds c.mu.
func (c *Client) packRecord(p packs.Pack) state.PackRecord {
	return state.PackRecord{
		Number:      p.Number,
		Name:        p.Name,
		Path:        p.Path,
		Size:        p.Size,
		Desc:        p.Desc,
		Gets:        p.Gets,
		ModTime:     p.ModTime.UnixNano(),
		Dev:         p.Dev,
		Ino:         p.Ino,
		Unavailable: c.unavailable[p.Path],
	}
}

// queueSnapshot returns the queued (not yet started) classic XDCC transfers to
// persist, in FIFO order: restored-but-not-yet-re-offered entries first, then
// currently pending entries (keyed by their monotonic submit key).
func (c *Client) queueSnapshot() []state.QueueRecord {
	c.restoreMu.Lock()
	out := append([]state.QueueRecord(nil), c.restoredQueue...)
	c.restoreMu.Unlock()

	type kv struct {
		key  string
		item *queueItem
	}
	c.qmu.Lock()
	items := make([]kv, 0, len(c.pending))
	for key, item := range c.pending {
		items = append(items, kv{key: key, item: item})
	}
	c.qmu.Unlock()
	sort.Slice(items, func(i, j int) bool {
		a, _ := strconv.Atoi(items[i].key)
		b, _ := strconv.Atoi(items[j].key)
		return a < b
	})
	for _, it := range items {
		if it.item == nil || it.item.nc == nil {
			continue
		}
		out = append(out, state.QueueRecord{
			Nick: it.item.nick,
			Pack: it.item.pack.Path,
			Net:  it.item.nc.idx,
		})
	}
	return out
}

// restoreQueued re-offers this network's queued transfers persisted in the
// statefile. Called once per network registration ("001"). It removes them from
// restoredQueue as they are re-submitted, so a reconnect does not re-offer.
func (c *Client) restoreQueued(nc *netConn) {
	c.restoreMu.Lock()
	var mine []state.QueueRecord
	kept := c.restoredQueue[:0]
	for _, rec := range c.restoredQueue {
		if rec.Net == nc.idx {
			mine = append(mine, rec)
			continue
		}
		kept = append(kept, rec)
	}
	c.restoredQueue = kept
	c.restoreMu.Unlock()

	if len(mine) == 0 {
		return
	}

	byPath := make(map[string]packs.Pack)
	for _, p := range c.Packlist() {
		byPath[p.Path] = p
	}
	for _, rec := range mine {
		p, ok := byPath[rec.Pack]
		if !ok {
			log.Printf("queue restore: pack %q no longer listed; dropping queued item for %s", rec.Pack, rec.Nick)
			continue
		}
		if err := c.SendPack(nc, rec.Nick, p); err != nil {
			log.Printf("queue restore: %s: %v", rec.Nick, err)
		}
	}
}

// backupState rolls the current state file to old_statefile (if configured)
// before a new state is written, so the previous-known-good state survives.
func (c *Client) backupState() {
	if c.cfg.OldStateFile == "" || c.cfg.OldStateFile == c.cfg.StateFile {
		return
	}
	if _, err := os.Stat(c.cfg.StateFile); err == nil {
		if err := os.Rename(c.cfg.StateFile, c.cfg.OldStateFile); err != nil {
			log.Printf("old_statefile: %v", err)
		}
	}
}

// mergeLocked folds the disk-scanned list with the runtime extras, descriptions,
// and exclusions, then sorts and renumbers the result. It must be called with
// c.mu held.
func (c *Client) mergeLocked(disk []packs.Pack) []packs.Pack {
	byPath := make(map[string]packs.Pack, len(disk)+len(c.extras))
	for _, p := range disk {
		if c.excluded[p.Path] {
			continue
		}
		if d := c.descs[p.Path]; d != "" {
			p.Desc = d
		} else if d := c.descsByName[p.Name]; d != "" {
			p.Desc = d
		}
		if g, ok := c.gets[p.Path]; ok {
			p.Gets = g
		} else if g, ok := c.getsByName[p.Name]; ok {
			p.Gets = g
		}
		byPath[p.Path] = p
	}
	for path, p := range c.extras {
		if c.excluded[path] {
			continue
		}
		if existing, ok := byPath[path]; ok {
			if existing.Desc == "" {
				existing.Desc = p.Desc
			}
			existing.Gets = c.gets[path]
			byPath[path] = existing
			continue
		}
		if d := c.descs[path]; d != "" {
			p.Desc = d
		}
		p.Gets = c.gets[path]
		byPath[path] = p
	}

	out := make([]packs.Pack, 0, len(byPath))
	for _, p := range byPath {
		out = append(out, p)
	}
	natural := c.cfg.NaturalSort
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			if natural {
				return packs.Less(out[i].Name, out[j].Name)
			}
			return out[i].Name < out[j].Name
		}
		return out[i].Path < out[j].Path
	})
	out = dedupByName(out)
	if c.cfg.NoDuplicateFiles {
		out = dedupByInode(out)
	}
	renumberPacks(out)
	return out
}

// addPack stats path and appends it as a runtime extra with the next available
// pack number (existing numbers are never renumbered). Idempotent for a path.
func (c *Client) addPack(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	p, err := packs.FromPath(abs)
	if err != nil {
		return err
	}

	c.mu.Lock()
	for i := range c.packlist {
		if c.packlist[i].Path == p.Path {
			delete(c.unavailable, p.Path)
			c.mu.Unlock()
			return nil // already listed
		}
	}
	delete(c.excluded, p.Path)
	delete(c.unavailable, p.Path)
	if d := c.descs[p.Path]; d != "" {
		p.Desc = d
	}
	if c.extras == nil {
		c.extras = map[string]packs.Pack{}
	}
	p.Number = nextPackNumber(c.packlist)
	c.extras[p.Path] = p
	c.packlist = append(c.packlist, p)
	c.mu.Unlock()

	c.persist()
	return nil
}

// removePack removes the pack with the given number and marks its path excluded
// so a later rescan does not re-add it. Numbers of remaining packs are preserved
// (a gap is left where the removed pack was).
func (c *Client) removePack(n int) error {
	c.mu.Lock()
	idx, p, ok := packByNumberLocked(c.packlist, n)
	if !ok {
		c.mu.Unlock()
		return fmt.Errorf("no such pack: %d", n)
	}
	if c.excluded == nil {
		c.excluded = map[string]bool{}
	}
	c.excluded[p.Path] = true
	delete(c.extras, p.Path)
	delete(c.descs, p.Path)
	delete(c.gets, p.Path)
	delete(c.unavailable, p.Path)
	c.packlist = append(c.packlist[:idx], c.packlist[idx+1:]...)
	c.mu.Unlock()

	c.persist()
	return nil
}

// setDesc sets (or, for an empty desc, clears) the description of pack n.
func (c *Client) setDesc(n int, desc string) error {
	c.mu.Lock()
	idx, p, ok := packByNumberLocked(c.packlist, n)
	if !ok {
		c.mu.Unlock()
		return fmt.Errorf("no such pack: %d", n)
	}
	if desc == "" {
		delete(c.descs, p.Path)
		if c.descsByName != nil {
			delete(c.descsByName, p.Name)
		}
	} else {
		if c.descs == nil {
			c.descs = map[string]string{}
		}
		c.descs[p.Path] = desc
		if c.descsByName == nil {
			c.descsByName = map[string]string{}
		}
		c.descsByName[p.Name] = desc
	}
	c.packlist[idx].Desc = desc
	if e, ok := c.extras[p.Path]; ok {
		e.Desc = desc
		c.extras[p.Path] = e
	}
	c.mu.Unlock()

	c.persist()
	return nil
}

// registerAdminCommands adds the runtime pack-management commands to the admin
// server. The generic admin package has no pack concept, so these live here.
func (c *Client) registerAdminCommands(s *admin.Server) {
	_ = s.Register(admin.Command{
		Name:  "addpack",
		Usage: "addpack <path>",
		Help:  "Add a file to the packlist.",
		Run: func(out io.Writer, args []string) error {
			if len(args) != 1 {
				return fmt.Errorf("usage: addpack <path>")
			}
			if err := c.addPack(args[0]); err != nil {
				return err
			}
			fmt.Fprintln(out, "added")
			return nil
		},
	})
	_ = s.Register(admin.Command{
		Name:  "removepack",
		Usage: "removepack <n>",
		Help:  "Remove pack number <n> from the packlist.",
		Run: func(out io.Writer, args []string) error {
			n, err := parsePackNum(args)
			if err != nil {
				return err
			}
			if err := c.removePack(n); err != nil {
				return err
			}
			fmt.Fprintln(out, "removed")
			return nil
		},
	})
	_ = s.Register(admin.Command{
		Name:  "chdesc",
		Usage: "chdesc <n> [description...]",
		Help:  "Set (or, with no description, clear) pack <n>'s description.",
		Run: func(out io.Writer, args []string) error {
			n, err := parsePackNum(args)
			if err != nil {
				return err
			}
			if err := c.setDesc(n, strings.Join(args[1:], " ")); err != nil {
				return err
			}
			fmt.Fprintln(out, "updated")
			return nil
		},
	})
	_ = s.Register(admin.Command{
		Name:  "regenkey",
		Usage: "regenkey",
		Help:  "Regenerate the SXDCC identity and print the new SPKI pin.",
		Run: func(out io.Writer, args []string) error {
			if c.sxdcc == nil {
				return fmt.Errorf("sxdcc is not enabled")
			}
			pin, err := c.sxdcc.RegenerateKey()
			if err != nil {
				return err
			}
			if ip, port := c.advertise(); ip != "" && port > 0 {
				if ipInt, e := dcc.IPToInt(ip); e == nil && c.sdcc != nil {
					c.sdcc.SetAdvertise(ipInt, port, pin)
				}
			}
			fmt.Fprintf(out, "pin: %s\n", pin)
			c.Logf("sxdcc: regenerated identity, pin %s", pin)
			return nil
		},
	})
}

func parsePackNum(args []string) (int, error) {
	if len(args) < 1 {
		return 0, fmt.Errorf("usage expects a pack number")
	}
	n, err := strconv.Atoi(args[0])
	if err != nil || n < 1 {
		return 0, fmt.Errorf("invalid pack number: %q", args[0])
	}
	return n, nil
}

func renumberPacks(pl []packs.Pack) {
	for i := range pl {
		pl[i].Number = i + 1
	}
}

// nextPackNumber returns the first unused pack number (max existing + 1).
func nextPackNumber(pl []packs.Pack) int {
	max := 0
	for _, p := range pl {
		if p.Number > max {
			max = p.Number
		}
	}
	return max + 1
}

// packByNumberLocked returns the index and pack with the given number. Caller
// holds c.mu.
func packByNumberLocked(pl []packs.Pack, n int) (int, packs.Pack, bool) {
	for i, p := range pl {
		if p.Number == n {
			return i, p, true
		}
	}
	return 0, packs.Pack{}, false
}
