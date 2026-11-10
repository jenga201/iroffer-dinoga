// Package xdcc implements the XDCC command vocabulary that users send to the
// bot over IRC (LIST, SEND, INFO, BATCH, REMOVE/CANCEL). It is transport
// agnostic: the IRC package supplies a per-network Client implementation.
package xdcc

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/jenga201/dinoga/internal/packs"
)

// Client is the subset of the IRC client that XDCC command handling needs.
type Client interface {
	Notice(target, msg string)
	Privmsg(target, msg string)
	SendPack(target string, p packs.Pack) error
	Packlist() []packs.Pack
	// CancelQueued removes the caller's oldest queued (not yet started)
	// transfer, returning true if one was removed.
	CancelQueued(target string) bool
	// PacklistURL returns the public HTTP URL of the packlist ("" when not
	// available), advertised in the "xdcc list" reply.
	PacklistURL() string
	// SendPacklist immediately sends the packlist file to target (no queue).
	SendPacklist(target string) error
	// Checksums reports whether "xdcc info" should advertise MD5 and CRC32.
	// The bot computes them lazily; nomd5sum/nocrc32 disable each.
	Checksums() (md5 bool, crc32 bool)
}

// Handle routes one private message to the bot (e.g. "xdcc list", "xdcc send #1").
func Handle(c Client, target, message string) {
	msg := strings.TrimSpace(message)
	lower := strings.ToLower(msg)
	switch {
	case strings.HasPrefix(lower, "xdcc list"):
		sendList(c, target)
	case strings.HasPrefix(lower, "xdcc send"):
		send(c, target, msg)
	case strings.HasPrefix(lower, "xdcc info"):
		info(c, target, msg)
	case strings.HasPrefix(lower, "xdcc batch"):
		batch(c, target, msg)
	case strings.HasPrefix(lower, "xdcc remove"), strings.HasPrefix(lower, "xdcc cancel"):
		remove(c, target)
	}
}

func sendList(c Client, target string) {
	if url := c.PacklistURL(); url != "" {
		c.Notice(target, "** Packlist: "+url+" **")
		return
	}
	// No advertised URL: fall back to sending the packlist file directly.
	if err := c.SendPacklist(target); err != nil {
		c.Notice(target, fmt.Sprintf("** Send failed: %v **", err))
	}
}

func send(c Client, target, message string) {
	fields := strings.Fields(message) // ["xdcc", "send", "#1" / "list" / "-1"]
	if len(fields) >= 3 {
		arg := strings.TrimPrefix(fields[2], "#")
		if strings.EqualFold(arg, "list") || arg == "-1" {
			c.Notice(target, "** Sending you the packlist **")
			if err := c.SendPacklist(target); err != nil {
				c.Notice(target, fmt.Sprintf("** Send failed: %v **", err))
			}
			return
		}
	}

	num := 0
	if len(fields) >= 3 {
		num, _ = strconv.Atoi(strings.TrimPrefix(fields[2], "#"))
	}

	pl := c.Packlist()
	p, ok := findPack(pl, num)
	if !ok {
		c.Notice(target, fmt.Sprintf("** No such pack: %d **", num))
		return
	}

	c.Notice(target, fmt.Sprintf("** Sending You Pack #%d (%s) **", p.Number, p.Name))
	if err := c.SendPack(target, p); err != nil {
		c.Notice(target, fmt.Sprintf("** Send failed: %v **", err))
	}
}

// info replies with metadata for one pack: "xdcc info #<pack>".
func info(c Client, target, message string) {
	fields := strings.Fields(message) // ["xdcc", "info", "#1"]
	num := 0
	if len(fields) >= 3 {
		num, _ = strconv.Atoi(strings.TrimPrefix(fields[2], "#"))
	}
	pl := c.Packlist()
	p, ok := findPack(pl, num)
	if !ok {
		c.Notice(target, fmt.Sprintf("** No such pack: %d **", num))
		return
	}
	c.Notice(target, fmt.Sprintf("** Pack #%d: %s (%d bytes) **", p.Number, p.Name, p.Size))
	if p.Desc != "" {
		c.Notice(target, fmt.Sprintf("**   %s **", p.Desc))
	}
	if md5OK, crc32OK := c.Checksums(); md5OK || crc32OK {
		if md5OK {
			if md5 := p.MD5(); md5 != "" {
				c.Notice(target, fmt.Sprintf("**   md5: %s **", md5))
			}
		}
		if crc32OK {
			c.Notice(target, fmt.Sprintf("**   crc32: %08x **", p.CRC32()))
		}
	}
}

// batch sends a contiguous range: "xdcc batch #<start>-#<end>".
func batch(c Client, target, message string) {
	fields := strings.Fields(message)
	if len(fields) < 3 {
		c.Notice(target, "** Usage: xdcc batch #<start>-#<end> **")
		return
	}
	parts := strings.SplitN(strings.TrimPrefix(fields[2], "#"), "-", 2)
	if len(parts) != 2 {
		c.Notice(target, "** Usage: xdcc batch #<start>-#<end> **")
		return
	}
	start, err1 := strconv.Atoi(strings.TrimPrefix(parts[0], "#"))
	end, err2 := strconv.Atoi(strings.TrimPrefix(parts[1], "#"))
	if err1 != nil || err2 != nil || start < 1 || end < start {
		c.Notice(target, "** Invalid batch range **")
		return
	}

	pl := c.Packlist()
	for n := start; n <= end; n++ {
		p, ok := findPack(pl, n)
		if !ok {
			break // numbers may have gaps; stop at the first missing number
		}
		c.Notice(target, fmt.Sprintf("** Sending You Pack #%d (%s) **", p.Number, p.Name))
		if err := c.SendPack(target, p); err != nil {
			c.Notice(target, fmt.Sprintf("** Send failed: %v **", err))
		}
	}
}

func findPack(pl []packs.Pack, num int) (packs.Pack, bool) {
	if num < 1 {
		return packs.Pack{}, false
	}
	for _, p := range pl {
		if p.Number == num {
			return p, true
		}
	}
	return packs.Pack{}, false
}

// remove cancels the caller's oldest queued transfer: "xdcc remove" / "xdcc cancel".
func remove(c Client, target string) {
	if c.CancelQueued(target) {
		c.Notice(target, "** Removed queued transfer **")
	} else {
		c.Notice(target, "** No queued transfer to remove **")
	}
}
