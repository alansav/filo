package cli

import (
	"strings"
	"testing"
)

// TestTagsGolden: filo tags and filo tags rename in a terminal (docs/design/tags.md): no tag yet, the list, a typo
// fixed, a case changed, a key renamed, merging (asked, and answered yes), and a rename that changes nothing.
func TestTagsGolden(t *testing.T) {
	ct := newTagTest(t)
	filo, in := ct.filo, ct.in
	var out strings.Builder
	step := func(title string, args ...string) {
		t.Helper()
		out.WriteString("$ filo " + title + "\n" + filo(ExitOK, "y\n", true, args...).stdout + "\n") // a merge: yes
	}
	sep, oct := in("received/2026/09/2026-09-02 British Gas Bill.pdf"), in("received/2026/10/2026-10-03 British Gas Bill.pdf")
	step("tags (none yet)", "tags")
	filo(ExitOK, "", false, "tag", sep, oct, "sender:british gas", "type:bill")
	filo(ExitOK, "", false, "tag", in("notes/ideas.txt"), "sendr:British Gaz", "urgent")
	step("tags", "tags")
	step("tags rename 'sendr:British Gaz' 'sendr:British Gas'", "tags", "rename", "sendr:British Gaz",
		"sendr:British Gas")
	step("tags rename 'sender:british gas' 'sender:British Gas'", "tags", "rename", "sender:british gas",
		"sender:British Gas")
	step("tags rename sendr: sender:", "tags", "rename", "sendr:", "sender:")
	step("tags rename type:bill 'sender:British Gas' (merging)", "tags", "rename", "type:bill", "sender:British Gas")
	step("tags rename urgent urgent", "tags", "rename", "urgent", "urgent")
	filo(ExitOK, "", false, "tag", in("notes/ideas.txt"), "kind:bill", "type:bill")
	filo(ExitOK, "", false, "tag", sep, "type:bill")
	step("tags rename type: kind: (merging a key)", "tags", "rename", "type:", "kind:")
	filo(ExitOK, "", false, "tag", oct, "kind:invoice")
	step("tags rename kind:invoice kind:BILL (respelling another file)", "tags", "rename", "kind:invoice", "kind:BILL")
	step("tags", "tags")
	golden(t, "tags.txt", ct.root, out.String())

	r := filo(ExitError, "", false, "tags", "rename", "type:bill", "kind:bill")
	ct.contains("gone", r.stderr, "filo: no file has the tag type:bill (filo tags lists them)")
	r = filo(ExitError, "", false, "tags", "rename", "colour:", "color:")
	ct.contains("no key", r.stderr, "filo: no file has a tag with the key colour: (filo tags lists them)")
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"tags", "rename", "urgent"}, "tags rename takes OLD and NEW"},
		{[]string{"tags", "rename", "sender:", "kind:x"}, "give both as key:"},
		{[]string{"tags", "rename", "a*", "b"}, `OLD "a*": "*" is not taken here`},
		{[]string{"tags", "list"}, `unknown tags command "list"`},
		{[]string{"tags", "rename", "type:", "Type:"}, "OLD and NEW are the same key"},
	} {
		ct.contains(strings.Join(tt.args, " "), filo(ExitUsage, "", false, tt.args...).stderr, tt.want)
	}
}

// TestTagsRenameAsksBeforeMerging: a rename into a tag some file has already asks first; declined, with no terminal,
// or as a dry run, nothing changes; -y merges. A rename into a new tag does not ask, and a dry run of it changes
// nothing either.
func TestTagsRenameAsksBeforeMerging(t *testing.T) {
	ct := newTagTest(t)
	filo, in := ct.filo, ct.in
	sep, oct := in("received/2026/09/2026-09-02 British Gas Bill.pdf"), in("received/2026/10/2026-10-03 British Gas Bill.pdf")
	filo(ExitOK, "", false, "tag", sep, "type:bill")
	filo(ExitOK, "", false, "tag", oct, "type:invoice")
	tagsNow := func() string { return filo(ExitOK, "", false, "tags").stdout }
	before := tagsNow()
	ct.contains("declined", filo(ExitOK, "n\n", true, "tags", "rename", "type:invoice", "type:bill").stdout,
		"Merge type:invoice into type:bill   1 file has type:invoice . 1 file has type:bill already",
		"They cannot be told apart again.", "Nothing changed.")
	ct.contains("no terminal", filo(ExitOK, "", false, "tags", "rename", "type:invoice", "type:bill").stdout,
		"Nothing changed: there is no terminal to ask in")
	ct.contains("dry run", filo(ExitOK, "", false, "tags", "rename", "type:invoice", "type:bill", "--dry-run", "-y").stdout,
		"Dry run: nothing changed. The question would be: Merge type:invoice into type:bill?")
	if after := tagsNow(); after != before {
		t.Errorf("tags changed without a yes:\n%s\nwant\n%s", after, before)
	}
	ct.contains("dry run of a plain rename", filo(ExitOK, "", false, "tags", "rename", "type:invoice", "type:new",
		"--dry-run").stdout, "Rename type:invoice   to type:new . 1 file", "Dry run: nothing changed.")
	ct.contains("-y", filo(ExitOK, "", false, "tags", "rename", "type:invoice", "type:bill", "-y").stdout,
		"Done   renamed type:invoice to type:bill . 1 file")
	ct.contains("merged", tagsNow(), "type   string . 1 value   2 files")
	ct.contains("list takes no -y", filo(ExitUsage, "", false, "tags", "-y").stderr, "-y and --dry-run are for tags rename")
}

// TestTagsListsKeys: filo tags shows a bare tag by itself and each other key on one line, with its type, several if
// so, a date key's first and last value, and the values that do not fit (two values of a once key, taken by a copy
// from copies that differed) counted on its line and at the end (docs/design/tags.md, "Tag key definitions").
func TestTagsListsKeys(t *testing.T) {
	ct := newTagTest(t)
	filo, in := ct.filo, ct.in
	sep, oct, note := in("received/2026/09/2026-09-02 British Gas Bill.pdf"),
		in("received/2026/10/2026-10-03 British Gas Bill.pdf"), in("notes/ideas.txt")
	filo(ExitOK, "", false, "tag", sep, "paid:2026-09-20", "invoice:00123", "urgent")
	filo(ExitOK, "", false, "tag", oct, "paid:2026-10-21", "invoice:00124")
	filo(ExitOK, "", false, "tag", note, "project:house", "project:car")
	ct.write("copies/a.txt", "same")
	ct.write("copies/b.txt", "same")
	filo(ExitOK, "", false, "scan")
	filo(ExitOK, "", false, "tag", in("copies/a.txt"), "paid:2026-01-31")
	filo(ExitOK, "", false, "tag", in("copies/b.txt"), "paid:2026-02-28")
	ct.write("copies/c.txt", "same") // takes both paid: values
	filo(ExitOK, "", false, "scan")
	var out strings.Builder
	out.WriteString("$ filo tags\n" + filo(ExitOK, "", true, "tags").stdout)
	golden(t, "tags-keys.txt", ct.root, out.String())
}

// TestTagsInfo: filo tags info KEY: shows the key's definition, each value with its files, and the values that do not
// fit, with their files (docs/design/tags.md, "Tag key definitions").
func TestTagsInfo(t *testing.T) {
	ct := newTagTest(t)
	filo, in := ct.filo, ct.in
	filo(ExitOK, "", false, "tag", in("received/2026/09/2026-09-02 British Gas Bill.pdf"), "paid:2026-09-20")
	ct.write("copies/a.txt", "same")
	ct.write("copies/b.txt", "same")
	filo(ExitOK, "", false, "scan")
	filo(ExitOK, "", false, "tag", in("copies/a.txt"), "paid:2026-01-31")
	filo(ExitOK, "", false, "tag", in("copies/b.txt"), "paid:2026-02-28")
	ct.write("copies/c.txt", "same") // takes both paid: values
	filo(ExitOK, "", false, "scan")
	var out strings.Builder
	out.WriteString("$ filo tags info paid:\n" + filo(ExitOK, "", true, "tags", "info", "paid:").stdout)
	golden(t, "tags-info.txt", ct.root, out.String())

	ct.contains("no such key", filo(ExitError, "", false, "tags", "info", "colour:").stderr,
		"filo: no file has a tag with the key colour: and it has no definition (filo tags lists the keys)")
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"tags", "info"}, "tags info takes KEY:"},
		{[]string{"tags", "info", "paid:2026-01-31"}, `give a key, as key: ("paid:2026-01-31" is a tag)`},
		{[]string{"tags", "info", "urgent"}, `give a key, as key: ("urgent" is a tag)`},
		{[]string{"tags", "info", "paid:", "-y"}, "-y and --dry-run are for tags rename"},
	} {
		ct.contains(strings.Join(tt.args, " "), filo(ExitUsage, "", false, tt.args...).stderr, tt.want)
	}
}
