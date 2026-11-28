package share

import (
	"context"
	"errors"
	"maps"
	"time"

	"github.com/alansav/filo/internal/device"
	"github.com/alansav/filo/internal/journal"
	"github.com/alansav/filo/internal/store"
)

// The written files (docs/design.md, Tag index pages, "A tag index in a synced directory"): every device that shares
// a synced directory writes its tag indexes, and lists in its own written file what it wrote, so the others may
// replace or remove those files as their own.

// indexKey is an index's key in a written file: its directory relative to sd's top, "//", its name.
func indexKey(sd store.SyncedDir, ix store.TagIndex) (string, bool) {
	rel, ok := relIn(sd, ix.RootID, ix.Dir)
	if !ok {
		return "", false
	}
	return rel + "//" + ix.Name, true
}

// PublishWritten writes this device's written file in each joined synced directory that holds a tag index of its,
// or holds such a file already, when what it would hold differs from what is there: the files and directories of
// each index as this device last wrote them (tag_index_files), and when. It returns the problems met, one a
// directory; the run goes on.
func PublishWritten(ctx context.Context, s *store.Store, now time.Time) ([]string, error) {
	dirs, err := joinedDirs(ctx, s)
	if err != nil || len(dirs) == 0 {
		return nil, err
	}
	me, err := s.Device(ctx)
	if err != nil {
		return nil, err
	}
	ixs, err := s.TagIndexes(ctx)
	if err != nil {
		return nil, err
	}
	var problems []string
	for _, sd := range dirs {
		retired, err := retiredIn(ctx, s, sd, me.ID)
		if err != nil {
			return problems, err
		}
		if retired {
			continue // retired there: Import says so
		}
		want := map[string]journal.WrittenIndex{}
		for _, ix := range ixs {
			if k, ok := indexKey(sd, ix); ok {
				want[k] = journal.WrittenIndex{At: ix.WrittenUTC, Files: ix.Files}
			}
		}
		if p := writeWritten(sd, me, want, now); p != "" {
			problems = append(problems, p)
		}
	}
	return problems, nil
}

// writeWritten writes this device's written file in sd, holding want, unless it holds that already, or there is
// none and want is empty. It returns a problem, or "".
func writeWritten(sd store.SyncedDir, me store.Device, want map[string]journal.WrittenIndex, now time.Time) string {
	d, err := journal.Open(sd.Abs())
	if err != nil {
		return "the tag index files this device wrote are not listed in " + sd.Abs() + ": " + err.Error()
	}
	defer d.Close()
	name := journal.WrittenName(me.ID)
	exists, err := d.Exists(name)
	if err != nil {
		return "the tag index files this device wrote are not listed in " + d.Path() + ": " + err.Error()
	}
	if !exists && len(want) == 0 {
		return ""
	}
	if exists {
		if data, err := d.Read(name, 0); err == nil {
			have, err := journal.ReadWritten(data, me.ID, me.Public())
			switch {
			case err == nil && sameWritten(have, want):
				return ""
			case errors.Is(err, journal.ErrNotSigned):
				// As for the journal: another machine uses this device's ID, and its file is not this one's to
				// replace.
				return d.Path() + " holds a list of tag index files under this device's ID that is not signed " +
					"with its key: another machine uses this ID; it is left as it is"
			}
		}
	}
	lines, err := journal.NewWritten(me.Key, me.ID, want, now)
	if err == nil {
		err = d.Replace(name, lines)
	}
	if err != nil {
		return "the tag index files this device wrote are not listed in " + d.Path() + ": " + err.Error()
	}
	return ""
}

func sameWritten(a, b map[string]journal.WrittenIndex) bool {
	return maps.EqualFunc(a, b, func(x, y journal.WrittenIndex) bool {
		return x.At == y.At && maps.Equal(x.Files, y.Files)
	})
}

// retiredIn reports whether dev is retired in synced directory sd: its journal there cut at its retirement.
func retiredIn(ctx context.Context, s *store.Store, sd store.SyncedDir, dev string) (bool, error) {
	js, err := s.Journals(ctx, sd.ID)
	if err != nil {
		return false, err
	}
	for _, j := range js {
		if j.Dev == dev && j.RetiredSeq > 0 {
			return true, nil
		}
	}
	return false, nil
}

// Written is what the other devices sharing this device's synced directories wrote of their tag indexes.
type Written struct {
	dirs []store.SyncedDir
	by   map[int64]map[string]map[string][]string // synced directory -> index key -> path -> hashes
	// Problems are the written files that could not be read or did not check: none of each is trusted.
	Problems []string
}

// For is what the other trusted devices list as written for ix: by path relative to its directory, each hash one of
// them wrote there ("" for a directory); nil for an index in no joined synced directory.
func (w Written) For(ix store.TagIndex) map[string][]string {
	for _, sd := range w.dirs {
		if k, ok := indexKey(sd, ix); ok {
			return w.by[sd.ID][k]
		}
	}
	return nil
}

// ReadWritten reads the written files of the other devices in every joined synced directory: only those of devices
// trusted and not retired, each checked with its device's key as a journal is. A written file of a device this one
// does not trust, of a retired one, or of none, counts for nothing: what it lists is not Filo's here.
func ReadWritten(ctx context.Context, s *store.Store) (Written, error) {
	w := Written{by: map[int64]map[string]map[string][]string{}}
	dirs, err := joinedDirs(ctx, s)
	if err != nil || len(dirs) == 0 {
		return w, err
	}
	w.dirs = dirs
	me, err := s.Device(ctx)
	if err != nil {
		return w, err
	}
	known, err := s.KnownDevices(ctx)
	if err != nil {
		return w, err
	}
	devs := map[string]store.KnownDevice{}
	for _, kd := range known {
		devs[kd.Dev] = kd
	}
	for _, sd := range dirs {
		d, err := journal.Open(sd.Abs())
		if err != nil {
			continue // no .filo/: Import says so
		}
		entries, err := d.List()
		if err != nil {
			d.Close()
			continue
		}
		byIndex := map[string]map[string][]string{}
		for _, e := range entries {
			kd, ok := devs[e.Dev]
			if e.Kind != journal.Written || e.Dev == me.ID || !ok || !kd.Trusted() || kd.Retired() {
				continue
			}
			key, err := device.DecodePublic(kd.Key)
			if err != nil {
				continue
			}
			data, err := d.Read(e.Name, 0)
			var ws map[string]journal.WrittenIndex
			if err == nil {
				ws, err = journal.ReadWritten(data, e.Dev, key)
			}
			if err != nil {
				w.Problems = append(w.Problems, kd.Name+"'s list of the tag index files it wrote, in "+d.Path()+
					", is not read: "+err.Error())
				continue
			}
			for k, wi := range ws {
				if byIndex[k] == nil {
					byIndex[k] = map[string][]string{}
				}
				for p, h := range wi.Files {
					byIndex[k][p] = append(byIndex[k][p], h)
				}
			}
		}
		d.Close()
		w.by[sd.ID] = byIndex
	}
	return w, nil
}
