// Package info is filo info (docs/design/showing-and-setting.md): everything Filo holds about a
// file, read from the register, with a quick look at the disk (an lstat, no content read) and, with --verify, a
// re-hash. It never changes anything: neither the files nor the register.
package info

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"strconv"
	"time"

	"github.com/alansav/filo/internal/fsid"
	"github.com/alansav/filo/internal/hasher"
	"github.com/alansav/filo/internal/store"
	"github.com/alansav/filo/internal/walk"
)

// Disk is what the quick look at the disk found at the file's path.
type Disk int

const (
	// DiskUnchanged: as the register has it (size, modified time, inode, change time; a symlink's target).
	DiskUnchanged Disk = iota
	// DiskChanged: something else is there: changed since the last scan.
	DiskChanged
	// DiskGone: nothing is there.
	DiskGone
	// DiskThere: a file not present in the register (missing, or deleted by filo) has something at its path again.
	DiskThere
	// DiskNoRoot: the root cannot be reached (unmounted, or no longer a directory), so the path says nothing.
	DiskNoRoot
	// DiskError: the path could not be checked.
	DiskError
)

// Verify is what re-reading the file found (--verify).
type Verify int

const (
	VerifyNotAsked Verify = iota
	VerifyMatches         // the content is the one the register holds
	VerifyDiffers         // it is not
	VerifyFailed          // it could not be read
	VerifySkipped         // nothing to read: not a present regular file with a hash
)

// File is one file as filo info shows it.
type File struct {
	store.Shown
	Disk      Disk
	DiskWhy   string // DiskNoRoot, DiskError: why
	Verify    Verify
	VerifyWhy string // VerifyFailed: why
	// Shared are the decisions in effect about it from the devices sharing its synced directory (docs/design/sharing.md):
	// where each came from, and both sides of a conflict.
	Shared []Shared
}

// Shared is one decision in effect about a file, from a device sharing its synced directory.
type Shared struct {
	What     string // "file_date", "retention", "trigger", "covers", or "tag"
	Value    string // "" = none (cleared), or the tag removed
	Device   string // the device's name
	Decided  string // when, as its line says (RFC 3339)
	Conflict bool   // another device decided otherwise, and neither has seen the other's
}

// Look checks the file on disk: an lstat compared with the register, as a scan compares
// (docs/design/scan-and-reconcile.md, step 3), and, when verify is set, a re-hash of a present regular file. root is
// the file's root, checked first, so an unmounted disk never reads as a file gone.
func Look(ctx context.Context, sh store.Shown, root store.Root, verify bool) File {
	f := File{Shown: sh}
	if err := store.CheckRoot(root); err != nil {
		f.Disk, f.DiskWhy = DiskNoRoot, err.Error()
		if verify {
			f.Verify, f.VerifyWhy = VerifyFailed, "its root cannot be reached"
		}
		return f
	}
	abs := sh.AbsPath()
	fi, err := os.Lstat(abs)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		f.Disk = DiskGone
		if !sh.Present {
			f.Disk = DiskUnchanged // gone, as the register has it
		}
	case err != nil:
		f.Disk, f.DiskWhy = DiskError, err.Error()
	case !sh.Present:
		f.Disk = DiskThere
	case !same(sh, fi, abs):
		f.Disk = DiskChanged
	}
	if !verify {
		return f
	}
	if !sh.Present || sh.Kind != "file" || sh.Hash == "" || f.Disk == DiskGone {
		f.Verify = VerifySkipped
		return f
	}
	res, err := hasher.File(ctx, abs)
	switch {
	case err != nil:
		f.Verify, f.VerifyWhy = VerifyFailed, err.Error()
	case string(res.Sum) == sh.Hash:
		f.Verify = VerifyMatches
	default:
		f.Verify = VerifyDiffers
	}
	return f
}

// same reports whether what lstat found is the file the register holds, as a scan compares: a regular file with the
// same size and modified time, and the same inode and change time where both are known; a symlink with the same
// target and broken state (its change time is not compared, as a scan does not).
func same(sh store.Shown, fi fs.FileInfo, abs string) bool {
	if sh.Kind == "symlink" {
		if fi.Mode()&fs.ModeSymlink == 0 {
			return false
		}
		target, err := os.Readlink(abs)
		if err != nil || target != sh.LinkTarget {
			return false
		}
		broken, err := walk.Broken(abs)
		return err != nil || broken == sh.LinkBroken // cannot tell: as a scan, no change claimed
	}
	if !fi.Mode().IsRegular() || fi.Size() != sh.Size || fi.ModTime().UnixNano() != sh.MtimeNS {
		return false
	}
	if id, ok := fsid.FromFileInfo(fi); ok && id.Ino != 0 && sh.Ino != 0 && id.Ino != sh.Ino {
		return false
	}
	ctime := fsid.ChangeTimeNS(fi)
	return ctime == 0 || sh.CtimeNS == 0 || ctime == sh.CtimeNS
}

// Date shows a stored UTC timestamp as a local date; anything unparsable as stored.
func Date(utc string) string {
	t, err := time.Parse(time.RFC3339Nano, utc)
	if err != nil {
		return utc
	}
	return t.Local().Format("2006-01-02")
}

// CoverPeriod is the period the file's keep_until was counted from its cover's end with (docs/design/covers.md), so
// that its date can say so; "" when it was not: no period, no cover or one with no end, a file_date as late as the
// cover's end, or a fired trigger that ended it sooner.
func (f File) CoverPeriod() string {
	value := f.Retention
	if f.Policy != "" {
		value = f.PolicyValue
	}
	if !store.IsPeriod(value) || f.CoversTo == "" || f.Cover().Open() || f.CoversTo <= f.FileDate {
		return ""
	}
	if keep, err := store.KeepUntil(f.CoversTo, value); err != nil || keep != f.KeepUntil {
		return ""
	}
	return value
}

// Summary is the title's summary of where the file stands, and whether it needs a decision.
func (f File) Summary() (string, bool) {
	switch {
	case f.DeletedUTC != "":
		return "deleted by filo on " + Date(f.DeletedUTC), false
	case !f.Present:
		return "missing since " + Date(f.GoneUTC) + " (scan #" + strconv.FormatInt(f.GoneScan, 10) + ")", true
	}
	switch f.Status {
	case store.StatusKept:
		return "kept until " + f.KeepUntil, false
	case store.StatusForever:
		return "kept forever", false
	case store.StatusWaiting:
		return "waiting for " + f.Trigger, false
	case store.StatusInForce:
		return "in force, no end yet", false
	case store.StatusExpired:
		return "expired " + f.KeepUntil, true
	case store.StatusChanged:
		return "changed since its retention was set", true
	case store.StatusUndated:
		return "needs a retention", true
	case store.StatusNeedsFileDate:
		return "needs a file_date", true
	case store.StatusPossibleMove:
		return "possible move", true
	case store.StatusUnreadable:
		return "unreadable", true
	}
	return string(f.Status), false
}
