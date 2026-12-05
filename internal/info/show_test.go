package info

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/alansav/filo/internal/fsid"
	"github.com/alansav/filo/internal/hasher"
	"github.com/alansav/filo/internal/store"
)

// shownAt is a present regular file as the register would hold it after a scan of the file at abs.
func shownAt(t *testing.T, root, rel string) store.Shown {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(rel))
	fi, err := os.Lstat(abs)
	if err != nil {
		t.Fatal(err)
	}
	res, err := hasher.File(context.Background(), abs)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := fsid.FromFileInfo(fi)
	return store.Shown{FileItem: store.FileItem{RootPath: root, Path: rel, Kind: "file", Size: fi.Size(),
		MtimeNS: fi.ModTime().UnixNano(), Hash: string(res.Sum)}, Present: true, Ino: id.Ino,
		CtimeNS: fsid.ChangeTimeNS(fi)}
}

func TestLook(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "one")
	sh := shownAt(t, root, "a.txt")
	r := store.Root{Path: root}

	if f := Look(ctx, sh, r, true); f.Disk != DiskUnchanged || f.Verify != VerifyMatches {
		t.Errorf("unchanged: disk %v, verify %v", f.Disk, f.Verify)
	}
	write("a.txt", "two, longer")
	if f := Look(ctx, sh, r, true); f.Disk != DiskChanged || f.Verify != VerifyDiffers {
		t.Errorf("changed: disk %v, verify %v", f.Disk, f.Verify)
	}
	if f := Look(ctx, sh, r, false); f.Verify != VerifyNotAsked {
		t.Errorf("no --verify: verify %v", f.Verify)
	}
	if err := os.Remove(filepath.Join(root, "a.txt")); err != nil {
		t.Fatal(err)
	}
	if f := Look(ctx, sh, r, true); f.Disk != DiskGone || f.Verify != VerifySkipped {
		t.Errorf("gone: disk %v, verify %v", f.Disk, f.Verify)
	}
	// A file missing from the register: nothing there is as expected; something there is news.
	missing := sh
	missing.Present = false
	if f := Look(ctx, missing, r, false); f.Disk != DiskUnchanged {
		t.Errorf("missing, nothing there: disk %v", f.Disk)
	}
	write("a.txt", "back")
	if f := Look(ctx, missing, r, false); f.Disk != DiskThere {
		t.Errorf("missing, something there: disk %v", f.Disk)
	}
	// An unreachable root says nothing about the file.
	if f := Look(ctx, sh, store.Root{Path: filepath.Join(root, "nowhere")}, true); f.Disk != DiskNoRoot ||
		f.Verify != VerifyFailed {
		t.Errorf("no root: disk %v, verify %v", f.Disk, f.Verify)
	}
	// A symlink compares its target.
	if err := os.Symlink("a.txt", filepath.Join(root, "l")); err != nil {
		t.Fatal(err)
	}
	link := store.Shown{FileItem: store.FileItem{RootPath: root, Path: "l", Kind: "symlink"}, Present: true,
		LinkTarget: "a.txt"}
	if f := Look(ctx, link, r, false); f.Disk != DiskUnchanged {
		t.Errorf("symlink: disk %v", f.Disk)
	}
	// Its ctime is not compared, as a scan does not: a chown -h changes nothing.
	link.CtimeNS = 1
	if f := Look(ctx, link, r, false); f.Disk != DiskUnchanged {
		t.Errorf("symlink with another ctime: disk %v", f.Disk)
	}
	// Its target gone: broken now, so changed, as the next scan will record.
	if err := os.Remove(filepath.Join(root, "a.txt")); err != nil {
		t.Fatal(err)
	}
	if f := Look(ctx, link, r, false); f.Disk != DiskChanged {
		t.Errorf("symlink broken since: disk %v", f.Disk)
	}
	link.LinkBroken = true
	if f := Look(ctx, link, r, false); f.Disk != DiskUnchanged {
		t.Errorf("symlink broken, as recorded: disk %v", f.Disk)
	}
	link.LinkTarget = "b.txt"
	if f := Look(ctx, link, r, false); f.Disk != DiskChanged {
		t.Errorf("retargeted symlink: disk %v", f.Disk)
	}
}
