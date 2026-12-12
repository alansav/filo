package cli

import (
	"github.com/alansav/filo/internal/cli/complete"
	"github.com/alansav/filo/internal/view"
)

// Help (docs/design/terminal-output.md, Help and errors). The text is stored unwrapped: the Renderer wraps it to
// the terminal's width, or 80 columns when piped.

// helpCol is the column the descriptions of commands and flags start at.
const helpCol = 27

// overview is filo help: what filo is, and its commands by area, in the order they are used (docs/design/commands.md);
// related verbs of a group share a line, and filo help COMMAND gives each in full.
var overview = struct {
	about string
	areas []helpArea
	after string
}{
	about: "keeps a register of your files, where they live, and how long to keep them",
	areas: []helpArea{
		{"Register", []view.Term{
			{Name: "roots", Text: "list roots and their settings"},
			{Name: "roots add DIR [flags]", Text: "register a directory as a root, then scan it"},
			{Name: "roots set DIR [flags]", Text: "include or skip a root's hidden files"},
			{Name: "roots remove DIR [-y]", Text: "forget a root and every decision about its files (no file is touched)"},
			{Name: "roots ignore ROOT ENTRY", Text: "skip a name or path in a root, removing its files from filo"},
			{Name: "roots include ROOT ENTRY", Text: "take an entry off a root's ignore list"},
			{Name: "scan [DIR]", Text: "scan every root, or DIR inside a root"},
			{Name: "report [--top N]", Text: "totals, files needing a retention, largest files, duplicates, events"},
			{Name: "snapshots", Text: "list the register's snapshots: copies kept as it changes"},
			{Name: "snapshots restore [SNAPSHOT]",
				Text: "put a snapshot back as the register, after asking (files are not restored)"},
		}},
		{"The spreadsheet", []view.Term{
			{Name: "export [DIR] -o FILE",
				Text: "write every file under DIR (or every root) with its retention and tags, as CSV"},
			{Name: "update FILE [--dry-run] [-y]",
				Text: "apply the retentions, tags, names and directories edited in a CSV from filo export"},
		}},
		{"Retention", []view.Term{
			{Name: "retention", Text: "list the retention policies, and what needs attention"},
			{Name: "retention add NAME [VALUE]", Text: "create a policy: a named retention such as bills 7y"},
			{Name: "retention set|rename|remove|info NAME …",
				Text: "change a policy (and every file using it), rename or merge it, remove it, or list its files"},
			{Name: "triggers [--waiting] [--due] [--fired]",
				Text: "list the triggers: events files are kept until, such as a car sold, and those due for review"},
			{Name: "triggers add NAME [flags]", Text: "create a trigger, waiting until it fires"},
			{Name: "triggers set NAME --fired DATE", Text: "record that it fired: its files get their end, after asking"},
			{Name: "triggers set NAME --next-review DATE|PERIOD", Text: "not yet: review it again then"},
			{Name: "triggers rename|remove NAME …",
				Text: "rename a trigger or merge it into another, or remove it from its files, after asking"},
			{Name: "triggers info NAME", Text: "show a trigger and list its files"},
			{Name: "rules [DIR]", Text: "list the directory rules and the filing rules, at DIR and below"},
			{Name: "rules add --directory DIR [--name PATTERN] --retention POLICY",
				Text: "give POLICY to the files under DIR with no retention, now and as they arrive"},
			{Name: "rules add --directory DIR --matches TEMPLATE …", Text: "file the files arriving in DIR by a rule"},
			{Name: "rules set|remove ID …", Text: "change a rule (for new files), or remove it"},
			{Name: "rules disable|enable ID|--all …", Text: "stop a rule, or rules, from acting, or start again"},
			{Name: "rules move|copy OLD NEW", Text: "move or copy the rules at OLD and below it to NEW"},
			{Name: "rules apply [DIR]", Text: "learn filing rules, and file the files waiting in the inboxes"},
			{Name: "dispose [DIR] [-y]", Text: "dispose of the files whose retention has run out, after asking"},
		}},
		{"Duplicates", []view.Term{
			{Name: "duplicates", Text: "list what is not counted as duplicates"},
			{Name: "duplicates export [DIR] -o FILE", Text: "write the duplicate groups with a copy under DIR, as CSV"},
			{Name: "duplicates apply FILE [-y]", Text: "carry out a duplicates CSV: delete, keep or always, after asking"},
			{Name: "duplicates exclude|include …",
				Text: "never count the files under DIR as duplicates, or undo an exclusion or a decision"},
		}},
		{"Files and tags", []view.Term{
			{Name: "info PATH...", Text: "everything filo holds about a file or directory: retention, history, copies"},
			{Name: "file set FILE... [flags]", Text: "set files' file_date, retention or duplicates decision"},
			{Name: "file get FILE... --FIELD...", Text: "print fields of files, for scripts: --retention, --keep-until …"},
			{Name: "tag|untag FILE... TAG...", Text: "give files tags, such as sender:Acme Energy or urgent, or remove them"},
			{Name: "tags", Text: "list the tags in use, with how many files have each"},
			{Name: "tags info KEY:", Text: "show a key's definition, its values and those that do not fit"},
			{Name: "tags set|add|remove", Text: "set a key's type (date, string, list) or once or several, change a " +
				"list's values"},
			{Name: "tags rename OLD NEW", Text: "rename a tag, or a key, on every file that has it"},
		}},
		{"Finding", []view.Term{
			{Name: "find [DIR] [flags]", Text: "list the files under DIR (or every root), by name or tag: --name " +
				"'*bill*', --tag type:bill"},
			{Name: "indexes", Text: "list the tag indexes: HTML pages to browse a directory's files by tag"},
			{Name: "indexes add|remove DIR [--page NAME]",
				Text: "write a directory's index, kept up to date from then on, or stop keeping it and remove its pages"},
			{Name: "indexes refresh [DIR]", Text: "write an index's pages again (no DIR: every index)"},
		}},
		{"Synced directories", []view.Term{
			{Name: "journal [DIR]", Text: "the synced directories with a journal, their devices, and the next step"},
			{Name: "journal add|remove|ignore DIR",
				Text: "start a journal in a synced directory or join one, leave it, or stop reporting one found"},
			{Name: "journal trust|untrust|retire DEVICE [DIR]",
				Text: "trust a device in a synced directory, stop trusting it there, or retire one that is gone"},
			{Name: "journal restore DEVICE", Text: "write back a device's lost journal, from this register"},
			{Name: "device", Text: "this device's name, ID and key fingerprint"},
			{Name: "device name|new …", Text: "rename this device, or give a register copied from another machine a new ID"},
		}},
		{"Shell", []view.Term{
			{Name: "completion bash", Text: "print the script that makes Tab complete filo's commands, files and tags"},
			{Name: "help [COMMAND]", Text: "this overview, or a command's flags and rules"},
			{Name: "version", Text: "filo's version, and the register's schema version"},
		}},
	},
	after: "Every command accepts --db PATH (default: $FILO_DB, then the user data directory).",
}

// helpArea is one heading of the overview and its commands.
type helpArea struct {
	title    string
	commands []view.Term
}

// commandHelp is one command's help: its usage lines, what it does, its flags, and the rules after them. A group whose
// subcommands take different flags (file set and file get) is a page of parts instead, each a commandHelp of its own.
type commandHelp struct {
	usage  []string
	before []string // paragraphs before the flags
	flags  []view.Term
	after  []string // paragraphs after the flags
	parts  []commandHelp
}

// pages are a command's helps: its parts, or itself.
func (h commandHelp) pages() []commandHelp {
	if len(h.parts) > 0 {
		return h.parts
	}
	return []commandHelp{h}
}

// part is the page of a group's subcommand sub, or h itself when it has no parts or none is sub's.
func (h commandHelp) part(sub string) commandHelp {
	for _, p := range h.parts {
		if us := complete.Usages(p.usage); len(us) > 0 && len(us[0].Words) > 1 && us[0].Words[1] == sub {
			return p
		}
	}
	return h
}

var commandHelps = map[string]commandHelp{
	"completion": {
		usage: []string{"filo completion bash"},
		before: []string{
			"Prints the script that makes Tab complete filo's commands, flags, files, directories, tags and policy " +
				"names in bash. It writes nothing itself. Load it in every new shell with this line in ~/.bashrc: " +
				"source <(filo completion bash). Or save it once to ~/.local/share/bash-completion/completions/filo, " +
				"where the bash-completion package loads it on the first Tab (save it again after an upgrade that " +
				"changes commands).",
			"Completion only reads the register, never changes it, and takes no lock, so it works while another " +
				"filo runs; with no register it completes from the disk alone.",
		},
	},
	"version": {
		usage: []string{"filo version"},
		before: []string{
			"Shows filo's version and the commit it was built from, then the register any other command would " +
				"open (--db, then $FILO_DB, then the user data directory): its path, its schema version and when it " +
				"was created, or what the next command would do to it: create it, upgrade it (keeping a copy " +
				"first), or refuse it.",
			"It only reads the register: it never creates or upgrades it, and takes no lock. filo --version " +
				"prints the version line alone.",
		},
	},
	"snapshots": {
		usage: []string{"filo snapshots", "filo snapshots restore [SNAPSHOT] [-y] [--dry-run]"},
		before: []string{
			"Every run that changes the register leaves a snapshot of it in the snapshot directory next to it, " +
				"kept for a while. filo snapshots lists them, newest first: time, age, kind (a snapshot, the copy " +
				"kept before a schema upgrade, or the register as it was before a restore) and schema, marking " +
				"those this filo cannot restore.",
			"restore puts a snapshot back as the register: the way back from a bad update or from roots remove. " +
				"It restores the register, never the files: files deleted, renamed or moved since stay so. " +
				"SNAPSHOT is its time as listed (2026-12-02T10:15:03) or its file name; without it, the list is " +
				"numbered and it asks which. An older snapshot is upgraded as part of the restore. It prepares " +
				"and checks the copy first, then shows the snapshot, its counts next to the register's now, what " +
				"will not come back, and where the current register is kept, and asks. Decisions shared through " +
				"synced directories since the snapshot come back from their journals.",
			"Neither opens the register the way other commands do, so a restore works when the register " +
				"cannot be opened (made by a newer filo, or damaged).",
		},
		flags: []view.Term{
			{Name: "-y, --yes", Text: "restore without asking (needs SNAPSHOT)"},
			{Name: "--dry-run", Text: "show what the restore would do, and change nothing"},
		},
	},
	"roots": {
		usage: []string{
			"filo roots",
			"filo roots add DIR [--include-hidden] [--no-scan] [--workers N]",
			"filo roots set DIR [--include-hidden | --skip-hidden]",
			"filo roots remove DIR [-y] [--dry-run]",
			"filo roots ignore ROOT ENTRY [-y] [--dry-run]",
			"filo roots include ROOT ENTRY",
		},
		before: []string{"A root's settings apply to every scan of it, whole or partial."},
		flags: []view.Term{
			{Name: "--include-hidden", Text: "also scan hidden files and directories (names starting with .)"},
			{Name: "--skip-hidden", Text: "skip them again (roots set only; the default)"},
			{Name: "--no-scan", Text: "roots add only: register the root without scanning it"},
			{Name: "--workers N", Text: "roots add only, for its scan: files hashed in parallel, 1-64 (default 4; " +
				"use 1 on a spinning disk)"},
			{Name: "-y, --yes", Text: "roots remove and ignore: go ahead without asking"},
			{Name: "--dry-run", Text: "roots remove and ignore: show what they would remove, and remove nothing"},
		},
		after: []string{
			"roots add scans the new root straight away; --no-scan only registers it. node_modules, __pycache__ " +
				"and .filo are always skipped; roots ignore skips more.",
			"A root that contains existing roots on the same filesystem takes them in, keeping their files' history " +
				"and retentions; its settings then apply to all of it. A directory inside an existing root is " +
				"already covered: scan it with filo scan DIR.",
			"roots remove makes filo forget a root as if it had never been added: its files' records, with their " +
				"retentions, file dates, covers and tags, its directory rules and its scans. No file on disk is touched, so " +
				"it works on a root that is not mounted. Policies and tag names stay. A synced directory in it is " +
				"left, without writing to its journal, so the other devices keep every decision. It is refused " +
				"while a tag index has its pages in it (filo indexes remove first). It shows what it will forget " +
				"and asks; when decisions would be lost, a warning says how many: the register as it was is kept " +
				"as a snapshot, the only way back (filo snapshots restore).",
			"roots ignore adds ENTRY to the root's ignore list: a name without a / is skipped anywhere in the root " +
				"(bin, *.bak), one with a / is a path relative to the root (Projects/old-vm, old-vm/ at the top). " +
				"The wildcards *, ? and [...] match within one part of a path. The registered files the entry newly " +
				"covers are removed from filo, with their retentions, tags, file dates and covers, and the directory rules " +
				"under it; no file on disk is touched. It asks only when such work would be lost, after a warning. " +
				"It is refused while a tag index has its pages under the entry (filo indexes remove first).",
			"roots include takes ENTRY, exactly as listed by filo roots, off the ignore list: its files are found " +
				"again by the next scan, as new files; the work the ignore removed is only in the snapshot from " +
				"before it (filo snapshots restore).",
		},
	},
	"scan": {
		usage: []string{"filo scan [DIR] [--workers N] [--allow-empty]"},
		before: []string{"Scans DIR, which must be inside a root (a partial scan), or every root if DIR is omitted, " +
			"with each root's settings (see filo help roots)."},
		flags: []view.Term{
			{Name: "--workers N", Text: "files hashed in parallel, 1-64 (default 4; use 1 on a spinning disk)"},
			{Name: "--allow-empty", Text: "record an empty scan of a root on a mounted filesystem"},
		},
	},
	"report": {
		usage: []string{"filo report [--top N]"},
		before: []string{
			"Shows each root's totals and last scan, and the files needing a retention with the directories " +
				"holding most of them.",
			"Then the largest files, duplicate groups with reclaimable space, broken symlinks, unreadable files and " +
				"recent events (moves and missing files among them).",
		},
		flags: []view.Term{{Name: "--top N", Text: "how many entries each list shows (default 10)"}},
	},
	"export": {
		usage: []string{"filo export [DIR] -o FILE [flags]"},
		before: []string{
			"Scans first (DIR only), then writes every file under DIR (inside a " +
				"root), or under every root, as CSV (UTF-8) to FILE. A root that cannot be scanned stops the export. " +
				"If FILE " +
				"exists, filo asks before replacing it (only a regular file, and only at a terminal). FILE is not " +
				"written inside a git repository (a directory holding .git, there or above it), where it could be " +
				"committed by mistake, or inside a synced directory (one with a journal: filo help journal), where " +
				"it is copied to every device that shares it, unless --in-git or --in-synced allows that place. A " +
				"directory a sync service shares but nobody marked for Filo is not known as one. Columns: conflict, link, file_date, name, retention, tags, " +
				"covers, trigger, directory, modified, size, keep_until, export, id (link opens the file in a spreadsheet that evaluates " +
				"formulas, or its directory if the file could run; it is never read back). " +
				"Fill in retention in a spreadsheet (a period such as 7y counted from file_date, a date, forever, or " +
				"a policy name: filo help retention), a trigger to keep the file until an event or for a period " +
				"after it (NAME or 1y after NAME; a new name creates the trigger, asked first), the dates a file " +
				"covers (2026-10, 2026-04-06..2027-04-05, 2026-12-06.. for no end yet: filo help file) and tags (separated " +
				"by ;, see filo help tag), correct a " +
				"name to rename the file, or change its directory to move it within its root, then run filo update " +
				"FILE. A blank file_date is filled in from " +
				"the file name when the name holds one clear date (2023-03-14, 20230314, or 2023-03 for the month's " +
				"last day), marked with ! (!2023-03-14): check it and remove the ! to accept it; a period on a " +
				"row whose date is still marked is refused. On a large system, export one directory at a time.",
		},
		flags: []view.Term{
			{Name: "-o, --output FILE", Text: "the CSV to write; an existing file is replaced only after asking"},
			{Name: "--no-scan", Text: "export the register as it is, without scanning first"},
			{Name: "--in-git", Text: "allow FILE inside a git repository"},
			{Name: "--in-synced", Text: "allow FILE inside a synced directory"},
			{Name: "--workers N", Text: "for the scan: files hashed in parallel, 1-64 (default 4; use 1 on a spinning disk)"},
		},
	},
	"update": {
		usage: []string{"filo update FILE [--dry-run] [-y]"},
		before: []string{
			"Reads an exported CSV and applies the file_date, retention and tags you changed. retention is a " +
				"period counted from file_date (7y, 18m, 6w, 30d), forever, or a date (YYYY-MM-DD); file_date is " +
				"a date. keep_until is worked out by filo: leave it alone. Dates in the past are fine: the file is " +
				"then past its retention (see filo dispose). Rows can be sorted, filtered or deleted, but not added. " +
				"The link column is never read: a spreadsheet that saves it as plain text (LibreOffice Calc keeps " +
				"only the word open) changes nothing, and a new export has working links again. " +
				"Each tags cell replaces its file's tags, so an untouched cell changes nothing and an emptied one " +
				"removes them all. A row is refused, with one line saying why, if a value does not parse, a period " +
				"has no file_date, the file changed since the export, its retention or tags were changed after " +
				"the export, or a tag breaks the spelling rules (see filo help tag). The other rows are still " +
				"applied.",
			"A changed name cell renames the file, and a changed directory cell (the full path of a directory in " +
				"the file's root) moves it there, making the directories it needs; never a hidden file or one in a " +
				"hidden directory, never hiding one, " +
				"leaving its root, or replacing another file, and only if the file is still the one the last scan " +
				"saw; otherwise the row is refused or the rename or move not made, with why (run filo scan and " +
				"export again). The directories the moves empty stay.",
			"If any row clears a retention, removes a tag, names a policy that does not exist yet or renames a " +
				"file or moves one, filo lists " +
				"them first and asks once (-y answers yes); no, or no terminal without -y, records nothing at all " +
				"(exit 1 when there was no terminal to ask in).",
			"A duplicates CSV (from filo duplicates export) is refused: its decisions are not recorded, but " +
				"carried out by filo duplicates apply FILE. So is a CSV exported on another device (its export cells name the " +
				"device): update it there.",
		},
		flags: []view.Term{
			{Name: "--dry-run", Text: "check everything and write nothing"},
			{Name: "-y, --yes", Text: "apply without asking"},
		},
	},
	"dispose": {
		usage: []string{"filo dispose [DIR] [-y] [--dry-run]"},
		before: []string{
			"Lists the files past their retention under DIR (inside a root), or under every root, whose content " +
				"has not changed since the retention was set, then asks: all, select one by one, or none " +
				"[a/s/N]. In a terminal the list shows 10 entries, and when it is cut, l lists every file. One file " +
				"asks: delete it, give it a new retention, or neither [d/r/N]. Select goes file by file: d delete, r new retention, s skip or q quit. Enter, or an answer filo does not know, never deletes anything. Without a terminal it only " +
				"lists. Disposing of a file deletes it, permanently: there is no recycle bin, so keep backups.",
		},
		flags: []view.Term{
			{Name: "-y, --yes", Text: "delete them all without asking"},
			{Name: "--dry-run", Text: "list them, and delete nothing"},
		},
		after: []string{
			"Just before deleting, each file is read again. It is deleted only if it is still at its path as the " +
				"same file and its content is still the content its retention was set on; otherwise it is skipped " +
				"with one line saying why. A file that cannot be read is never deleted. Directories the run emptied " +
				"are removed, up to the root. Exit code 1 if a file could not be read or deleted.",
			"A file kept until a date is past its retention on that date: kept until 2026-12-31, it is listed from " +
				"2026-12-31 on. Nothing is deleted then; it is listed the next time filo dispose runs.",
			"The run ends by naming the triggers due for review (filo triggers), and removes a fired trigger " +
				"whose last file it deleted.",
		},
	},
	"duplicates": {
		usage: []string{
			"filo duplicates",
			"filo duplicates export [DIR] -o FILE [--no-scan] [--in-git] [--in-synced]",
			"filo duplicates apply FILE [-y] [--dry-run]",
			"filo duplicates exclude DIR",
			"filo duplicates include PATH",
		},
		before: []string{
			"Lists what is not counted as duplicates: excluded directories, contents marked always and identical " +
				"files kept as separate files. Both of the last two are made in a duplicates CSV (always on every row of a group, " +
				"or keep on two or more copies) and carried out by filo duplicates apply FILE.",
			"export scans every root first, then writes each duplicate group (two or more copies of the same " +
				"content; hard links to one file are one copy) with a copy under DIR (or under every root), with all " +
				"its copies, as CSV to FILE, as filo export does (filo help export: replacing FILE, git repositories " +
				"and synced directories). Columns: group, copies, action, link, directory, name, keep_until, " +
				"modified, size, export, id (link opens the copy, or its directory if it could run). In each group you decide on, write keep for the copy to " +
				"keep and delete for the rest (or k and d); keep on two or more copies keeps them as separate files, " +
				"each with its own retention; always on every row means the content belongs everywhere. A group left " +
				"blank is left alone.",
			"apply carries out a duplicates CSV. Each group is checked against " +
				"the disk: a group any of whose files changed or moved since the export is skipped, and a copy gone " +
				"since is ignored. It lists what it will delete, what it will record (contents marked always, " +
				"files kept as separate files) and what it won't touch, then asks: yes, select group by group, or no [y/s/N] (l lists every group " +
				"when the list was cut). A " +
				"copy is deleted only while a copy kept is still there with the same content, and only if a copy " +
				"kept lasts at least as long (its keep_until; a copy waiting for a trigger lasts as long as it may, " +
				"and a kept one only by its retention, unless both wait for the same trigger). Each copy deleted " +
				"gives its tags to the copies kept, shown under each before it asks. A CSV can be edited " +
				"further and applied again: groups " +
				"done are reported, and only what is still as exported is acted on. Exit code 1 if the CSV refuses " +
				"a group. A CSV exported on another device is refused: carry it out there. A fired trigger whose " +
				"last file it deleted is removed (filo triggers).",
			"exclude makes the files under DIR, a directory inside a root, never count as duplicates, of each " +
				"other or of files elsewhere. They are still scanned and their retentions are unchanged. It " +
				"replaces the exclusions under DIR.",
			"include undoes one of them: for a directory, its exclusion; for a file, its content marked always, or " +
				"the whole set of identical files kept as separate files. PATH may be gone from the disk.",
		},
		flags: []view.Term{
			{Name: "-o, --output FILE", Text: "export: the CSV to write; an existing file is replaced only after asking"},
			{Name: "--no-scan", Text: "export: the register as it is, without scanning first"},
			{Name: "--workers N", Text: "export: files hashed in parallel by the scan, 1-64 (default 4)"},
			{Name: "--in-git", Text: "export: allow FILE inside a git repository"},
			{Name: "--in-synced", Text: "export: allow FILE inside a synced directory"},
			{Name: "-y, --yes", Text: "apply: do all of the CSV without asking"},
			{Name: "--dry-run", Text: "apply: check the CSV and show what it would do, and do nothing"},
		},
	},
	"retention": {
		usage: []string{
			"filo retention",
			"filo retention add NAME [VALUE]",
			"filo retention set NAME VALUE [-y] [--dry-run]",
			"filo retention rename OLD NEW [-y] [--dry-run]",
			"filo retention remove NAME",
			"filo retention info NAME",
		},
		before: []string{
			"A policy is a named retention, written once and typed in the retention column of the CSV from filo export in " +
				"place of a period: bills = 7y. Changing it changes every file using it. Its value is a period " +
				"(counted from each file's own file_date), a date, or forever; a name typed in a CSV that is not a " +
				"policy yet creates one with no value, after filo update asks.",
			"filo retention lists them, with what needs attention: no value, a date passed, files without a " +
				"file_date. add creates one; set gives it a value or changes it (it asks first if files would be " +
				"put past their retention, or left without a file_date to count from); rename moves every file to " +
				"NEW: into a new name it is a rename, into an existing policy a merge (it asks first); remove deletes " +
				"a policy no file uses; info lists its value and its files.",
		},
		flags: []view.Term{
			{Name: "-y, --yes", Text: "set and rename: go ahead without asking"},
			{Name: "--dry-run", Text: "set and rename: show what would change, and change nothing"},
		},
		after: []string{
			"A file kept until 2026-12-31 is past its retention on 2026-12-31: it is listed by the next filo " +
				"dispose, which asks before deleting anything.",
		},
	},
	"triggers": {
		usage: []string{
			"filo triggers [--waiting] [--due] [--fired]",
			"filo triggers add NAME [--description TEXT] [--frequency PERIOD]",
			"          [--next-review DATE|PERIOD]",
			"filo triggers set NAME --fired DATE [-y] [--dry-run]",
			"filo triggers set NAME [--description TEXT] [--frequency PERIOD]",
			"          [--next-review DATE|PERIOD] [-y] [--dry-run]",
			"filo triggers rename OLD NEW [-y] [--dry-run]",
			"filo triggers remove NAME [-y] [--dry-run]",
			"filo triggers info NAME",
		},
		before: []string{
			"A trigger is an event a file is kept until, such as car-sold: typed in the trigger column of the " +
				"CSV from filo export (NAME, or 1y after NAME), or given with filo file set --trigger. Filo never " +
				"finds out that it happened: you say so. Until it fires the file is kept by its retention alone " +
				"(a blank retention or forever: kept, waiting); once it fires, the file ends at the earlier of its " +
				"retention's date and the date it fired (plus the period).",
			"A waiting trigger is due for review on its next review date, and stays due until you answer. filo " +
				"triggers lists them, flagging the due ones and those with no description; --waiting, --due and " +
				"--fired list only those (given together, any of them). add creates one, waiting; info shows one " +
				"and lists its files.",
			"set --fired records that it happened, on a date (today, or one before): every file using it is " +
				"worked out again, and it asks first if any would get an earlier end, listing them. set " +
				"--next-review is \"not yet, ask me then\": on a waiting trigger it only moves the next review; on a " +
				"fired one it takes the fire back, after asking. set --description and --frequency change those, and " +
				"no file's date. set takes --description, --frequency and --next-review together, in one change; " +
				"--fired only alone.",
			"rename moves every file to NEW: into a new name it is a rename, into an existing trigger a merge " +
				"(for a typo), its files taking NEW's state and OLD removed. remove takes the trigger off its " +
				"files, which fall back to their retention (a blank one needs a retention again): how a trigger " +
				"that will never happen is called off. Both ask first.",
			"In a synced directory (filo journal), a trigger its files use is shared with the other devices, as " +
				"a file's trigger is: fired, taken back, renamed or removed on one device, it is on all of them, " +
				"their other files included (removed only where no file uses it). Where they disagree on its " +
				"description or frequency, each keeps its own, and info shows both.",
		},
		flags: []view.Term{
			{Name: "--waiting", Text: "list: the waiting triggers, due or not"},
			{Name: "--due", Text: "list: the waiting triggers due for review"},
			{Name: "--fired", Text: "list: the fired triggers, with the files left to dispose of"},
			{Name: "--description TEXT", Text: "add and set: what it waits for (when the sale of the car is confirmed)"},
			{Name: "--frequency PERIOD", Text: "add and set: how often to review it while it waits (default 3m)"},
			{Name: "--next-review DATE|PERIOD",
				Text: "add: its first review, a date or a period from today (default: the frequency from today); " +
					"set: its next review"},
			{Name: "--fired DATE", Text: "set: the date it happened, YYYY-MM-DD or today"},
			{Name: "-y, --yes", Text: "set, rename and remove: go ahead without asking"},
			{Name: "--dry-run", Text: "set, rename and remove: show what would change, and change nothing"},
		},
	},
	"find": {
		usage: []string{"filo find [DIR] [--name PATTERN] [--tag TAG]... [--no-tag TAG]...",
			"          [--covers WHEN|today|open|none] [-0] [--no-scan] [--workers N]"},
		before: []string{
			"Lists the files under DIR, a directory inside a root, or under every root, whose name matches " +
				"PATTERN, whose tags match every --tag and no --no-tag, and whose cover matches --covers; with " +
				"none of them, every file. Scans first, " +
				"so a file saved since the last scan is found. " +
				"Lists the files present now: not missing files, files deleted by filo or symlinks. A file with " +
				"hard links is listed once.",
			"In a terminal, every file found, with its modified date, size and tags. Piped, one absolute path per line, " +
				"escaped as all output is (a name holding a newline or a backslash is shown escaped, says so on " +
				"stderr and exits 1); use -0 to pass any name to xargs -0 or tar --null -T -.",
		},
		flags: []view.Term{
			{Name: "--name PATTERN", Text: "the file's name, not its directory, ignoring case; * matches any run " +
				"of characters, and is the only wildcard (? and [ match themselves)"},
			{Name: "--tag TAG", Text: "a tag the file has (repeatable: all of them): key:value, key: for any " +
				"value of the key, or a bare value, which finds bare tags only; * in a value matches any run of " +
				"characters, and case is ignored"},
			{Name: "--no-tag TAG", Text: "a tag the file lacks (repeatable): --no-tag sender: lists the files with " +
				"no sender"},
			{Name: "--covers WHEN|today|open|none", Text: "the dates the file covers share a day with WHEN: " +
				"2026-03-15 finds what was in force that day, 2026-03 anything for March, 2026-04-06..2027-04-05 a " +
				"range (filo help file); today what is in force today; open the covers with no end, to check they " +
				"still have none; none the files that cover no dates, still to give theirs"},
			{Name: "-0, --null", Text: "piped only: the paths as they are, each ended by a NUL, for xargs -0"},
			{Name: "--no-scan", Text: "skip the scan: list from the register as it is"},
			{Name: "--workers N", Text: "for the scan: files hashed in parallel, 1-64 (default 4; use 1 on a spinning disk)"},
		},
	},
	"tag": {
		usage: []string{"filo tag FILE... TAG...", "filo untag FILE... TAG..."},
		before: []string{
			"Gives each file the tags, or removes them. A tag is key:value (sender:Acme Energy, project:house " +
				"sale) or a bare value (urgent); a file can have any number, and several values for one key. The " +
				"files come first: the arguments that are on the disk are files, and the first that is not starts " +
				"the tags, so quote a tag with spaces. A tag that is also the name of something in the current " +
				"directory is read as a file: run filo from another directory.",
			"Spelling: the first colon ends the key when what is before it is letters, digits, - and _ with a " +
				"letter (10:30 call is a bare tag). Keys are lower case; values keep the case first typed, and match " +
				"in any case: once a file has sender:Acme Energy, sender:acme energy gives another file the same " +
				"tag (filo tags rename changes the spelling). Spaces in a value are trimmed and runs of them made " +
				"one. A tag cannot hold ; or *, and needs a value: sender: alone is a search, or for untag every " +
				"value of the key.",
			"All or nothing: if any file cannot be tagged (a directory, a symlink, outside every root, skipped by " +
				"its root's settings), nothing changes and every refusal is listed. A file filo has not seen yet is " +
				"registered by itself first, taking the tags of any copies of its content; one that looks moved " +
				"from a file the register has is refused until filo scan pairs them.",
		},
		after: []string{
			"Tags follow the file through moves and edits, and a new copy of a tagged file takes its tags. Find " +
				"files by tag with filo find --tag; many files at once with filo export and filo update.",
		},
	},
	"tags": {
		usage: []string{"filo tags", "filo tags info KEY:", "filo tags set KEY: date|string|list|once|several",
			"filo tags add KEY:VALUE", "filo tags remove KEY:VALUE|KEY:", "filo tags rename OLD NEW [-y] [--dry-run]"},
		before: []string{
			"Lists every tag in use with how many files have it (files deleted by filo do not count), and how many " +
				"files have a tag and how many none. A bare tag is listed by itself, and a list key value by value; " +
				"any other key (date, string or unknown) is one line: its type, several if a file may have several " +
				"values of it, a date key's first and last value, and how many values. Values that do not fit their " +
				"key (taken from copies, say) are counted.",
			"tags info shows a key's definition (its type, once or several per file, set or deduced from its " +
				"values), each value with how many files have it, and the values that do not fit, with their files.",
			"A key's definition is deduced from its first values (all dates: a date, else a string; once per file) " +
				"and goes with its last value. tags set changes it, and keeps it with no file: date (refused while a " +
				"value is not a real date written YYYY-MM-DD), string (any value), list (the values the key has now " +
				"become its allowed values), once (refused while a file has two values) or several. tags add and " +
				"remove change a list key's allowed values (remove is refused while a file has the value); tags " +
				"remove KEY: removes a definition you set (or one another device deduced), once no file has the key. None of them changes a tag, so " +
				"none asks.",
			"tags rename gives every file that has OLD the tag NEW instead, spelled as typed: it fixes a typo in a " +
				"key or a value, or changes only the case (sender:acme energy to sender:Acme Energy). With key: for " +
				"both (sendr: sender:) it renames the key of every value. A file that has both keeps one.",
			"When NEW is a tag (or key) some file has already, the two merge and cannot be told apart again, so " +
				"rename shows how many files have each and asks first; no terminal and no -y changes nothing.",
		},
		flags: []view.Term{
			{Name: "-y, --yes", Text: "rename: merge without asking"},
			{Name: "--dry-run", Text: "rename: show what would change, and change nothing"},
		},
		after: []string{
			"To give files a tag or take one away, filo tag FILE... TAG... and filo untag FILE... TAG... (filo " +
				"help tag); many files at once with filo export and filo update.",
		},
	},
	"indexes": {
		usage: []string{"filo indexes", "filo indexes add DIR [--page NAME]",
			"filo indexes remove DIR [--page NAME] [-y] [--dry-run]", "filo indexes refresh [DIR] [--page NAME]"},
		before: []string{
			"A tag index is a set of HTML pages that list the files under a directory, at any depth, by tag. " +
				"NAME.html is the find page: pick several tags (two values of one key match either, different " +
				"keys must all match), search names and directories, narrow to a directory, and preview a file " +
				"before opening it. Behind it, pages to browse one tag at a time: the keys, a page per key of its " +
				"values, a page per tag of its files, and the files with no tags. The links are relative, so the " +
				"pages work on any device that syncs the directory, and nothing is fetched from the network.",
			"add declares an index on DIR and writes its pages: NAME.html in " +
				"DIR, and the other pages and a stylesheet in DIR/.NAME/ (NAME is index unless given). From then " +
				"on every command that changes the register brings them up to date, and says nothing unless it " +
				"cannot. Scans skip both paths.",
			"Filo replaces or removes only the files it wrote, and only while they are as it wrote them: a page " +
				"edited by hand, or a file put in .NAME/, is left alone and reported, and the command exits 1. " +
				"Move it aside, then refresh writes the pages again. filo indexes lists the indexes and what is " +
				"wrong with each.",
			"remove lists what it will remove and asks first. A file that is not Filo's stays, and so does the " +
				"directory holding it; remove then exits 1. An index on a drive that cannot be reached (not " +
				"mounted, lost) cannot have its files removed: remove says so and asks whether to remove the " +
				"index anyway; its files, should they come back, are then registered by the next scan.",
			"An index in a synced directory is shared: added or removed on any device, and written by every " +
				"device that shares it, each from its own register. Each device lists the files it wrote in a " +
				"signed file of its own beside its journal, so a page another trusted device wrote is replaced or " +
				"removed here as this device's own. Two devices that write it while out of contact make the sync service " +
				"keep a conflict copy of a page: not Filo's, so left alone, for you to remove. Removed on one device, " +
				"an index goes on the others too; one that still has pages it wrote (while out of contact) keeps " +
				"it as removed on that device, flagged by filo indexes, until remove removes them there. filo " +
				"indexes names the device that wrote an index last, when it is another, and the synced directory " +
				"an index is in, with the devices sharing it.",
		},
		flags: []view.Term{
			{Name: "--page NAME", Text: "add: the pages' name (letters, digits, - and _); remove and refresh: " +
				"which index of DIR, when it has several"},
			{Name: "-y, --yes", Text: "remove: without asking"},
			{Name: "--dry-run", Text: "remove: list what it would remove, and remove nothing"},
		},
	},
	"device": {
		usage: []string{"filo device", "filo device name NAME", "filo device new [-y] [--dry-run]"},
		before: []string{
			"Every register is a device, with a random ID, a signing key and a name (the host name when it was " +
				"made). Decisions shared through a synced directory are signed with the key, and another device " +
				"asks you to compare the key's fingerprint before it trusts this one. filo device shows them.",
			"name renames the device: letters, digits, '.', '-' and '_', starting with a letter or digit.",
			"new gives the register a new ID and key, keeping its name, after asking. It is for a register copied " +
				"from another machine: two machines must never share one device. A register restored on the " +
				"same machine stays the same device and needs nothing.",
		},
		flags: []view.Term{
			{Name: "-y, --yes", Text: "new: without asking"},
			{Name: "--dry-run", Text: "new: show what would change, and change nothing"},
		},
	},
	"journal": {
		usage: []string{"filo journal [DIR]", "filo journal add DIR [-y] [--dry-run]",
			"filo journal remove DIR [-y] [--dry-run]", "filo journal ignore DIR",
			"filo journal trust DEVICE [DIR] [-y] [--dry-run]", "filo journal untrust DEVICE [DIR] [-y] [--dry-run]",
			"filo journal retire DEVICE [DIR] [-y] [--dry-run]",
			"filo journal restore DEVICE [-y] [--dry-run]"},
		before: []string{
			"A synced directory is one a sync service (any of them) copies between devices. A journal there lets " +
				"the devices that run Filo share their decisions about its files: each keeps its own register, and " +
				"writes the decisions it makes there to its own signed journal in DIR/.filo/, which the sync " +
				"service copies and the other devices read. The sync service must copy that hidden directory. A " +
				"journal only records decisions: it never deletes, renames or moves a file.",
			"filo journal lists the synced directories with a journal (or DIR's), what is wrong in each, their " +
				"devices (name, key fingerprint, whether it is trusted and who vouched for it, when it last ran " +
				"there, whether it has this device's latest decisions), the journals found by the scans, and the " +
				"next step to take.",
			"add starts a journal in DIR, a directory in a root, when it has none. When it has one (the sync " +
				"service brought it from another device), add shows the devices whose journals are there, with " +
				"their key fingerprints to compare with filo device on each, and asks before trusting them and " +
				"joining. When it holds the mark of a synced directory this device joined elsewhere, which is gone " +
				"from there, add asks whether it moved. One synced directory cannot hold another.",
			"Every scan notes the journals it finds; one this device has not joined is reported until it is " +
				"joined, or ignored with ignore. remove stops this device sharing decisions in DIR (its files and " +
				"the journals stay), or forgets that a journal was ignored.",
			"Trust is per synced directory: trusting a device in one gives it nothing in another, so a directory " +
				"synced with another person's device as well as your own can take their decisions, or not, without " +
				"touching the rest. DEVICE is a device's name, or the start of its ID; DIR is the synced directory, " +
				"and may be left out when the device has a journal in only one. trust trusts a device met in a " +
				"journal there, after showing its fingerprint and asking: its decisions there are then taken in, and " +
				"a line in this device's journal there vouches for it, so the devices that trust this one there trust " +
				"it too. untrust stops trusting a device there, on purpose: its decisions so far stay, later ones are " +
				"refused, it is no longer reported as waiting, and devices trusted there only through its vouch lose " +
				"their trust too (trust undoes it). A Filo from before this version ignores an untrust: upgrade every " +
				"device. retire is for a device that is gone (reinstalled, lost, broken): Filo cannot tell by " +
				"itself. Its decisions so far stay, and its journal is never deleted, but anything it writes from " +
				"then on is refused, here and on every device that trusts this one. restore writes back a device's " +
				"journal where it is lost or cut short, from the lines this register keeps of it (the same lines, " +
				"so their signatures still check), after asking: for a device that is gone, whose journal nobody " +
				"else would write back. A device's own journal is written back by every run.",
		},
		flags: []view.Term{
			{Name: "-y, --yes", Text: "add, remove, trust, retire and restore: without asking"},
			{Name: "--dry-run", Text: "add, remove, trust, untrust, retire and restore: show what would change, and " +
				"change nothing"},
		},
	},
	"file": {
		parts: []commandHelp{
			{
				usage: []string{"filo file set FILE... [flags]"},
				before: []string{
					"Sets the file_date, the retention, the trigger and the cover of each file, as the CSV from filo export does, for a few files at once: " +
						"a retention is a period (7y, 18m, 6w, 30d, counted from file_date), forever, a date (YYYY-MM-DD) " +
						"or a policy's name; a trigger keeps the file until an event, or for a period after it (NAME or " +
						"1y after NAME); once it has fired, the file ends at the earlier of that and its retention's date. " +
						"A cover is the dates the document is about: a day 2026-10-03, a month 2026-10, a year 2026, or " +
						"two of them joined by .. (2026-04-06..2027-04-05; either end may be left open, 2026-12-06..); a " +
						"period counts from the later of file_date and the cover's end, so it needs no file_date, and " +
						"with an open end the file has no keep_until (status no end) until the cover is closed. " +
						"Several flags can be given together. " +
						"keep_until is worked out again.",
					"All or nothing: if any file cannot be set (a period with no file_date, " +
						"a file missing or not in the register), nothing changes and every refusal is listed. It asks " +
						"only before replacing a value already stored, showing what each was and will be; a file given " +
						"its first values is not asked about. A retention set here replaces a policy a directory rule set.",
					"A policy name that is not a policy yet creates one with no value, and says so: its files need a " +
						"retention until filo retention set NAME VALUE gives it one. A trigger name that is not a " +
						"trigger yet creates one, waiting, and says so.",
					"--duplicates is about a content, not one file: always means it belongs everywhere, so none of its " +
						"copies is ever a duplicate; records means the files named, two or more copies of it, are each a " +
						"record with its own retention; counted undoes either (as filo duplicates include FILE does). " +
						"Each lists the copies it covers, and it asks before replacing or undoing a decision already made.",
				},
				flags: []view.Term{
					{Name: "--file-date DATE", Text: "the date a period counts from"},
					{Name: "--no-file-date", Text: "clear the file_date (refused where a period needs it)"},
					{Name: "--retention R", Text: "a period, forever, a date or a policy's name"},
					{Name: "--no-retention", Text: "clear the retention: the files need one again"},
					{Name: "--trigger CELL", Text: "a trigger's name, or a period after it (1y after car-sold)"},
					{Name: "--no-trigger", Text: "remove the trigger: the files fall back to their retention"},
					{Name: "--covers WHEN", Text: "the dates the files cover (2026-10, 2026-04-06..2027-04-05)"},
					{Name: "--no-covers", Text: "clear the cover (refused where a period counts from it alone)"},
					{Name: "--duplicates D", Text: "always, records or counted: a decision about the files' content"},
					{Name: "--dry-run", Text: "show what would change, and change nothing"},
					{Name: "-y, --yes", Text: "replace values without asking"},
				},
				after: []string{
					"A file left past its retention is listed, to check for a typo such as 7d for 7y; nothing is deleted " +
						"until filo dispose is run.",
				},
			},
			{
				usage: []string{"filo file get FILE... --FIELD..."},
				before: []string{
					"Prints fields of each file from the register, for scripts and quick checks, in the order the fields " +
						"are given. One field of one file prints its bare value; several fields of one file print a name " +
						"and value per line; several files print a row each, the values in order and the file last. A " +
						"field with no value prints as empty. Nothing is changed, and nothing is read from the disk.",
					"Piped, values are separated by tabs and the file is its absolute path, last; a tab in a value or a " +
						"name is shown escaped, so the tabs between fields are always filo's.",
				},
				flags: []view.Term{
					{Name: "--file-date", Text: "the date a period counts from (YYYY-MM-DD)"},
					{Name: "--covers", Text: "the dates it covers, in their shortest spelling (2026-10, 2026-12-06..)"},
					{Name: "--retention", Text: "as typed (7y, forever, a date) or a policy's name"},
					{Name: "--trigger", Text: "its trigger cell: a trigger's name, or a period after it"},
					{Name: "--keep-until", Text: "the date it is kept until, or forever"},
					{Name: "--status", Text: "kept, forever, waiting, no_end, expired, changed, undated, needs_file_date, " +
						"possible_move, unreadable; missing or deleted for a file not present"},
					{Name: "--duplicates", Text: "the content's decision: always, records or counted"},
					{Name: "--size", Text: "in bytes"},
					{Name: "--modified", Text: "its modification time, RFC 3339, local time"},
					{Name: "--sha256", Text: "its content's hash, as sha256sum prints it"},
					{Name: "--root", Text: "the root it is in"},
					{Name: "--first-seen", Text: "the date filo first saw it"},
				},
			},
		},
	},
	"info": {
		usage: []string{"filo info PATH... [-r] [--history] [--verify]"},
		before: []string{
			"Shows everything the register holds about each file, one after another: what filo observed (its " +
				"path and root, size, modified time, hash, when it was first seen, where it was before) and what " +
				"was decided (its retention, file_date and keep_until, and when they were set, and its tags), then " +
				"the other files with the same content. Nothing is changed: filo file set and filo tag change what was " +
				"decided.",
			"A path is looked up in the register, not on the disk, so a missing file is shown too, and a file " +
				"deleted by filo is found by its last path. The modified line says whether the file on disk is " +
				"still as the last scan saw it, from its size, modified time and inode, without reading it.",
			"A directory shows its root, its files by state, the directory rules tried for its files in the order " +
				"they are tried, then its subdirectories (each with how many files need a decision) and every file " +
				"of its own, with its size and status.",
		},
		flags: []view.Term{
			{Name: "-r, --recursive", Text: "directories: list every directory below it too, each with its files"},
			{Name: "--history", Text: "files: list every path the file has had, newest first"},
			{Name: "--verify", Text: "files: read the file and compare its content with the register's hash"},
		},
	},
	"rules": {
		usage: []string{
			"filo rules [DIR]",
			"filo rules add --directory DIR [--name PATTERN] --retention POLICY [--dry-run]",
			"filo rules add --directory DIR --matches TEMPLATE [--rename-to TEMPLATE]",
			"          [--move-to TEMPLATE] [--file-date VALUE] [--covers VALUE]",
			"          [--retention POLICY] [--tag TAG]...",
			"filo rules set ID [--matches TEMPLATE] [--rename-to TEMPLATE]",
			"          [--move-to TEMPLATE] [--file-date VALUE] [--covers VALUE]",
			"          [--retention POLICY] [--tag TAG]... [--untag TAG]...",
			"filo rules set --directory DIR [--name PATTERN] --retention POLICY",
			"filo rules remove ID",
			"filo rules remove --directory DIR [--name PATTERN]",
			"filo rules disable ID",
			"filo rules disable --all [DIR]",
			"filo rules enable ID",
			"filo rules enable --all [DIR]",
			"filo rules move OLD NEW [--dry-run]",
			"filo rules copy OLD NEW [--dry-run]",
			"filo rules copy ID --directory DIR [--matches TEMPLATE] [--rename-to TEMPLATE]",
			"          [--move-to TEMPLATE] [--file-date VALUE] [--covers VALUE]",
			"          [--retention POLICY] [--tag TAG]... [--untag TAG]...",
			"filo rules apply [DIR] [-y] [--dry-run]",
		},
		before: []string{
			"A rule names a policy (--retention) for the files under a directory (--directory), at any depth, or " +
				"only those whose name matches a pattern (--name, as for filo find): * is any run of characters, ? " +
				"one character, in any case. Without --name it is *. Quote a pattern with * or spaces " +
				"('*Statement*'), or the shell replaces it with file names.",
			"A rule sets the policy of a file only if it has no retention at all, and only once: a file with a " +
				"date, forever or a policy (even one with no value) is never touched, nor one whose retention you cleared after " +
				"a rule set it. For a file, the rules of its own directory are tried first, then those of each " +
				"directory above it: the first directory with a matching rule decides. In a directory, the pattern " +
				"with the most characters wins (* is not counted, ? counts as one); two as long are reported, not guessed.",
			"filo rules lists them in the order they are tried, with how many files each set a policy on, and " +
				"flags a directory that is gone and a policy with no value. add adds a rule and sets the policy of " +
				"the files it decides now, and says how many; a policy that does not exist is created with no value. set changes the " +
				"policy a rule gives from now on: the files it set one on keep theirs. remove removes a rule: the " +
				"files it set a policy on keep it. set and remove name the rule by its ID (as filo rules lists it, " +
				"or more of it), or by its directory and its pattern exactly as the rule has it.",
			"move puts the rules at OLD and the directories below it in the same places under NEW (bank/2024 " +
				"goes to banking/2024), as after renaming a directory; copy does the same and keeps them at OLD " +
				"(copy bank/2024 bank/2025 for a new year). Both set the policy of the files under NEW they now " +
				"decide, as add does. Rules are never merged: both are refused if NEW or a directory below it has " +
				"rules already. NEW may be in another root.",
			"A filing rule files the files that arrive in a directory, its inbox. apply learns them from how you " +
				"filed the files that arrived in a directory earlier (moved or renamed them), and offers each, " +
				"one at a time: accept it, open the latest file it was learned from, or decline it (Enter), so it " +
				"is not offered again. A name with a date (the file's file_date) is offered from one file, one " +
				"without from two of the same name. Each field shows what the files had in common: ? where they " +
				"differ, asked for each file. With DIR, only the inboxes at DIR or below it.",
			"Then apply files each file waiting in an inbox that one rule matches, one at a time: it shows where " +
				"the file goes and what it gets, asks each ? field (Enter leaves it waiting), then asks whether to " +
				"file it (Enter leaves it in the inbox, asked again next time). A date, retention or cover the file " +
				"has already is kept. Last it asks the questions left about files filed before, wherever they " +
				"are now. A file is filed once; a file no rule matches stays where it is.",
			"add with --matches adds a filing rule by hand, for the directory its files arrive in. matches is the shape of the names it files: literal text " +
				"(in any case), {date} written as its format ({date:DD.MM.YYYY}), and named parts that change " +
				"each time: {issuer} a word, {issuer...} any text. rename to, move to (a directory relative to the " +
				"root) and a tag's value use {YYYY}, {MM}, {DD} and the like, and {issuer}. --file-date is name (from the date in the name) or ?, --covers only " +
				"?, --retention a policy or ?; ? asks for each file, and - drops a field. --tag KEY:? asks for the " +
				"key's value. set ID changes the fields given, for the files filed from then on, or with none walks " +
				"each field in a terminal (as e does at an offer); an inbox's matches " +
				"are its own. copy ID adds a copy of a filing rule to an inbox, with the fields given changed. " +
				"remove ID removes it, and the questions waiting about the files it filed. A filing rule whose " +
				"inbox is in a synced directory is shared with the devices there; one they changed otherwise while " +
				"out of contact is in conflict and files nothing until set ID (with or without a change) writes it " +
				"as this device has it, or remove ID removes it.",
			"disable stops a rule acting, enable starts it again; either keeps its fields, and what it did. A " +
				"disabled directory rule counts as absent (a directory above may decide); a disabled filing rule " +
				"offers and files nothing. --all acts on every rule at DIR and below, or every rule.",
		},
		flags: []view.Term{
			{Name: "--directory DIR", Text: "add, set and remove: the rule's directory, a root or inside one; " +
				"add and copy ID of a filing rule: the directory its files arrive in"},
			{Name: "--name PATTERN", Text: "add, set and remove: the rule's pattern on file names (default *)"},
			{Name: "--retention POLICY", Text: "add, set and copy ID: the policy the rule gives (a filing rule: or ?, " +
				"or - to drop it)"},
			{Name: "--matches TEMPLATE", Text: "add, set ID and copy ID: the shape of the names a filing rule files"},
			{Name: "--rename-to TEMPLATE", Text: "the new name of a file it files (? asks, - drops)"},
			{Name: "--move-to TEMPLATE", Text: "the directory it moves a file to, relative to the root (? asks, - drops)"},
			{Name: "--file-date VALUE", Text: "name: from the date in the name; ? asks; - drops"},
			{Name: "--covers VALUE", Text: "?: asked for each file; - drops"},
			{Name: "--tag TAG", Text: "a tag the filing rule gives (KEY:? asks for the key's value); repeatable"},
			{Name: "--untag TAG", Text: "set ID and copy ID: a tag to take off the rule (KEY: every one of the key); " +
				"repeatable"},
			{Name: "--all", Text: "disable and enable: every rule at DIR and below, or every rule"},
			{Name: "--dry-run", Text: "add, move and copy: show the files they would set a policy on, and change nothing; " +
				"apply: show the offers and the files to file, and ask nothing"},
			{Name: "-y, --yes", Text: "apply: ask nothing; an offer is accepted only when asked, so none is; each file " +
				"is filed as far as its rule says, the ? fields left waiting"},
		},
		after: []string{
			"Every scan applies the rules to the files it sees with no retention, and says what they did; filo " +
				"report counts the files with a policy set by rules.",
			"Only apply asks: a directory rule only sets a retention. apply moves or renames a file only to file " +
				"it, within its root, never over another. Nothing is deleted except by filo dispose, which asks.",
		},
	},
}

// showOverview writes filo help.
func showOverview(v *view.Renderer) {
	v.Heading("filo", view.Where{}, overview.about)
	v.Blank()
	for _, a := range overview.areas {
		v.Section(a.title)
		v.Terms(2, helpCol, a.commands)
		v.Blank()
	}
	v.Paragraph(0, overview.after)
	v.Next("Next: filo help COMMAND for a command's flags and rules")
}

// showCommandHelp writes filo help COMMAND (and COMMAND -h): each of its parts in turn.
func showCommandHelp(v *view.Renderer, h commandHelp) {
	for i, p := range h.pages() {
		if i > 0 {
			v.Blank()
		}
		showPage(v, p)
	}
}

func showPage(v *view.Renderer, h commandHelp) {
	for _, u := range h.usage {
		v.Section(u)
	}
	for _, p := range h.before {
		v.Blank()
		v.Paragraph(2, p)
	}
	if len(h.flags) > 0 {
		v.Blank()
		v.Section("Flags")
		v.Terms(2, helpCol, h.flags)
	}
	for _, p := range h.after {
		v.Blank()
		v.Paragraph(2, p)
	}
}

// untag shares tag's help: one page for the pair.
func init() { commandHelps["untag"] = commandHelps["tag"] }
