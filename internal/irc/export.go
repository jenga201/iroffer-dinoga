// Pack list export: the always-generated plain-text packlist file (written to
// the fixed /config directory as "<xdcclistfile|nick>.txt"), and the helpers
// used both by "xdcc send list" and the HTTP /packlist.txt endpoint.
package irc

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/jenga201/dinoga/internal/packs"
)

// packlistDir is the fixed directory the packlist file is written to.
var packlistDir = "/config"

// sanitizeFilename replaces filesystem-unsafe characters with "_".
func sanitizeFilename(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r == '/' || r == '\\' || r == ':' || r == 0:
			b.WriteByte('_')
		case r < 0x20 || r == 0x7f:
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// packlistPath resolves the packlist filename to its full path under dir.
func packlistPath(dir, filename, nick string) string {
	if filename == "" {
		filename = sanitizeFilename(nick) + ".txt"
	} else {
		filename = sanitizeFilename(filepath.Base(filename))
	}
	return filepath.Join(dir, filename)
}

// packlistPath returns this bot's packlist full path.
func (c *Client) packlistPath() string {
	return packlistPath(packlistDir, c.cfg.XDCCListFile, c.cfg.Nick)
}

// exportPacklist writes the current pack list (in the same legacy text format
// the HTTP /packlist.txt endpoint serves) to the packlist file. Best-effort:
// failures are logged, not fatal.
func (c *Client) exportPacklist() {
	pl := c.Packlist()
	if err := writePackListText(c.packlistPath(), c.XDCCListHeader(), c.StatsFooter(), pl); err != nil {
		log.Printf("xdcclistfile: %v", err)
	}
}

// writePackListText renders the legacy iroffer packlist text: header lines,
// one "#N <gets>x [<size>] <name>" line per pack (with dinoex's column
// alignment), then the totals footer.
func writePackListText(path string, header []string, footer string, pl []packs.Pack) error {
	var sb strings.Builder
	for _, h := range header {
		sb.WriteString(h)
		sb.WriteByte('\n')
	}
	left, gets := packs.PacklistWidths(pl)
	for _, p := range pl {
		fmt.Fprintf(&sb, "#%-*d %*dx [%s] %s\n", left, p.Number, gets, p.Gets, packs.SizeString(p.Size), p.DisplayName())
	}
	sb.WriteString(footer)
	sb.WriteByte('\n')
	return writeFileAtomic(path, []byte(sb.String()))
}

// writeFileAtomic writes data to path via a temp file + rename, creating parent
// directories as needed, so a crash mid-write never leaves a truncated export.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	tmp, err := os.CreateTemp(dir, ".export-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}
