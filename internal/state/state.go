// Package state persists bot state across restarts: the pack listing and
// per-file resume offsets (the iroffer "statefile"). It is intentionally
// dependency-free; callers build File values from their own types.
package state

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// PackRecord is one persisted pack-listing entry.
type PackRecord struct {
	Number      int    `json:"number"`
	Name        string `json:"name"` // basename; derived from Path when reading the binary form
	Path        string `json:"path"`
	Size        int64  `json:"size"`
	Desc        string `json:"desc,omitempty"`
	Gets        int64  `json:"gets,omitempty"`  // times this pack has been transferred
	ModTime     int64  `json:"mtime,omitempty"` // unix nanoseconds, for change detection
	Dev         uint64 `json:"dev,omitempty"`
	Ino         uint64 `json:"ino,omitempty"`
	Unavailable bool   `json:"unavailable,omitempty"` // file missing on last reconcile
}

// QueueRecord is one queued (not yet started) classic XDCC transfer, persisted
// so it can be re-offered after a restart.
type QueueRecord struct {
	Nick string `json:"nick"`           // requester nick
	Pack string `json:"pack"`           // pack path (resolved to a pack by path on restore)
	Net  int    `json:"net"`            // network index (index into config.Networks)
	Idle bool   `json:"idle,omitempty"` // idle queue (currently unused by the IRC layer)
}

// File is the persisted state payload.
type File struct {
	Packs     []PackRecord     `json:"packs"`
	Extras    []PackRecord     `json:"extras,omitempty"`
	Excluded  []string         `json:"excluded,omitempty"`
	Resume    map[string]int64 `json:"resume,omitempty"`
	Queue     []QueueRecord    `json:"queue,omitempty"`      // queued classic XDCC transfers
	Dirs      map[string]int64 `json:"dirs,omitempty"`       // per-directory mtime (unix ns) for cheap change detection
	TotalSent int64            `json:"total_sent,omitempty"` // cumulative bytes transferred
}

// Load reads and decodes the state file at path. A missing file returns an
// empty File with no error. Both the native binary format and the legacy JSON
// format are accepted (JSON is decoded for migration compatibility).
func Load(path string) (*File, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &File{Resume: map[string]int64{}}, nil
		}
		return nil, err
	}
	f := &File{}
	if IsNativeBinary(b) {
		if err := f.UnmarshalBinary(b); err != nil {
			return nil, err
		}
	} else {
		if err := json.Unmarshal(b, f); err != nil {
			return nil, err
		}
	}
	if f.Resume == nil {
		f.Resume = map[string]int64{}
	}
	return f, nil
}

// Save encodes f in the native binary format and writes it to path atomically
// (temp file + rename).
func Save(path string, f *File) error {
	b, err := f.MarshalBinary()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	tmp, err := os.CreateTemp(dir, ".state-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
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
