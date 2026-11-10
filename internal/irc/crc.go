// Background auto_crc_check pass: compute each pack's CRC32 off the IRC loop
// and verify it against an 8-hex run embedded in the filename (iroffer's scene
// "name [ABC12345].ext" convention), locking mismatches as "badcrc".
package irc

import (
	"context"
	"log"
	"path"

	"github.com/jenga201/dinoga/internal/packs"
)

// crcVerifier is started when auto_crc_check or verbose_crc32 is enabled. It
// drains scan snapshots from c.crcVerifyCh so only one verification pass runs
// at a time, off the IRC read loop.
func (c *Client) crcVerifier(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case pl := <-c.crcVerifyCh:
			c.verifyCRCs(pl)
		}
	}
}

// queueCRCVerify hands the given pack snapshot to the background verifier,
// dropping any queued-but-not-yet-started pass so a fresh result wins.
func (c *Client) queueCRCVerify(pl []packs.Pack) {
	if c.crcVerifyCh == nil {
		return
	}
	select {
	case <-c.crcVerifyCh:
	default:
	}
	c.crcVerifyCh <- pl
}

// verifyCRCs runs one auto_crc_check pass. auto_crc_check locks (and logs)
// mismatches; verbose_crc32 also logs the ok/skipped/not-found verdicts.
func (c *Client) verifyCRCs(pl []packs.Pack) {
	check := c.cfg.AutoCRCCheck
	verbose := c.cfg.VerboseCRC32

	for _, p := range pl {
		if globMatch(c.cfg.AutoCRCExclude, p.Name) {
			if verbose {
				log.Printf("CRC32: [Pack %d] File '%s' skipped.", p.Number, p.Name)
			}
			continue
		}
		if err := p.Hash(); err != nil {
			if verbose {
				log.Printf("CRC32: [Pack %d] File '%s' no CRC32 calculated: %v", p.Number, p.Name, err)
			}
			continue
		}

		switch packs.VerifyCRC32(p.Name, p.CRC32()) {
		case "ok":
			if check {
				c.setCRCBad(p.Path, false)
			}
			if verbose {
				log.Printf("CRC32: [Pack %d] File '%s' CRC32 verified OK.", p.Number, p.Name)
			}
		case "bad":
			if check {
				c.setCRCBad(p.Path, true)
			}
			log.Printf("CRC32: [Pack %d] File '%s' CRC32 failed.", p.Number, p.Name)
		case "none":
			if check || verbose {
				log.Printf("CRC32: [Pack %d] File '%s' CRC32 not found.", p.Number, p.Name)
			}
		}
	}
}

// globMatch reports whether name matches any of the given glob patterns
// (autocrc_exclude uses the same path.Match syntax as adddir_exclude/match).
func globMatch(patterns []string, name string) bool {
	for _, p := range patterns {
		if ok, err := path.Match(p, name); err == nil && ok {
			return true
		}
	}
	return false
}

// isCRCBad reports whether the pack at path has been locked by auto_crc_check.
func (c *Client) isCRCBad(path string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.crcBad[path]
}

// isUnavailable reports whether the pack at path is missing from disk (marked
// by reconcile) and therefore cannot be sent.
func (c *Client) isUnavailable(path string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.unavailable[path]
}

// setCRCBad marks or clears a pack's "badcrc" lock, logging state changes. An
// unlocked pack is only logged when it had previously been locked.
func (c *Client) setCRCBad(path string, bad bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.crcBad == nil {
		c.crcBad = map[string]bool{}
	}
	if bad == c.crcBad[path] {
		return
	}
	if bad {
		c.crcBad[path] = true
		log.Printf("CRC32: lock Pack '%s' (bad CRC32)", path)
	} else {
		delete(c.crcBad, path)
		log.Printf("CRC32: unlock Pack '%s'", path)
	}
}
