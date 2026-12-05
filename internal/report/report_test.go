package report

import (
	"testing"

	"github.com/alansav/filo/internal/store"
)

func TestDirGroups(t *testing.T) {
	items := []store.FileItem{
		{RootPath: "/r", Path: "a.txt", Kind: "file", Size: 1},
		{RootPath: "/r", Path: "docs/x/y/z.txt", Kind: "file", Size: 10},
		{RootPath: "/r", Path: "docs/x/w.txt", Kind: "file", Size: 10},
		{RootPath: "/r", Path: "docs/x/link", Kind: "symlink", Size: 99},
		{RootPath: "/s", Path: "b", Kind: "file", Size: 5},
	}
	got := DirGroups(items, 2, 2)
	want := []DirGroup{{Root: "/r", Rel: "docs/x", Files: 3, Bytes: 20},
		{Root: "/r", Rel: ".", Files: 1, Bytes: 1}}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("group %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
