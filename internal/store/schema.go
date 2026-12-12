package store

// SchemaVersion is the schema this build reads and writes. It is stored in meta.schema_version when a database is
// created. An older database with a migration in migrations is upgraded when it is opened; any other version is
// refused.
const SchemaVersion = 29

// Meta keys.
const (
	metaSchemaVersion = "schema_version"
	metaCreatedUTC    = "created_utc"
	metaHashAlgorithm = "hash_algorithm"
)

// schemaSQL creates an empty register. See docs/design/data-model.md.
const schemaSQL = `
CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);

CREATE TABLE roots (
    id INTEGER PRIMARY KEY,
    path TEXT NOT NULL UNIQUE,
    mount_path TEXT,
    added_utc TEXT NOT NULL,
    include_hidden INTEGER NOT NULL DEFAULT 0,
    ignores TEXT NOT NULL DEFAULT '[]'
);

CREATE TABLE scans (
    id INTEGER PRIMARY KEY,
    started_utc TEXT NOT NULL,
    finished_utc TEXT,
    root_id INTEGER NOT NULL REFERENCES roots(id),
    kind TEXT NOT NULL DEFAULT 'scan',  -- 'scan'; 'delete' for a delete run's record of what it did in a root;
                                        -- 'rename' for an update's renames in a root
    scope TEXT NOT NULL DEFAULT '',
    include_hidden INTEGER NOT NULL DEFAULT 0,
    ignores TEXT,
    files_seen INTEGER,
    new_count INTEGER,
    changed_count INTEGER,
    moved_count INTEGER,
    missing_count INTEGER,
    error_count INTEGER,
    elapsed_ms INTEGER
);

CREATE TABLE files (
    id INTEGER PRIMARY KEY,
    kind TEXT NOT NULL,
    size INTEGER NOT NULL,
    mtime_ns INTEGER NOT NULL,
    ctime_ns INTEGER NOT NULL DEFAULT 0,
    hash TEXT,
    unreadable_since_scan INTEGER REFERENCES scans(id),
    inode INTEGER,
    link_target TEXT,
    link_broken INTEGER NOT NULL DEFAULT 0,
    first_seen_scan INTEGER NOT NULL REFERENCES scans(id),
    file_date TEXT,                     -- YYYY-MM-DD: the date a retention period counts from
    retention TEXT,                     -- as given: a period (7y), 'forever' or YYYY-MM-DD
    keep_until TEXT,                    -- worked out from the two: YYYY-MM-DD or 'forever'
    reviewed_utc TEXT,
    reviewed_after_scan INTEGER REFERENCES scans(id),
    reviewed_hash TEXT,
    deleted_utc TEXT,                   -- when filo deleted it; its path is closed. NULL = not deleted by filo
    policy_id INTEGER,                  -- its retention policy (policies.id; then retention is NULL), NULL = none
    rule_id INTEGER,                    -- the rule that set its policy (rules.id); NULL = none, the rule removed, or
                                        -- its retention since set by hand
    rule_dated_utc TEXT,                -- when a rule dated it; once set, no rule dates it again
    trigger_id INTEGER,                 -- its trigger (triggers.id), NULL = none (schema 27)
    trigger_after TEXT                  -- the trigger cell's period; NULL = it ends when the trigger fires
);

CREATE TABLE paths (
    id INTEGER PRIMARY KEY,
    file_id INTEGER NOT NULL REFERENCES files(id),
    root_id INTEGER NOT NULL REFERENCES roots(id),
    path TEXT NOT NULL,
    valid_from_scan INTEGER NOT NULL REFERENCES scans(id),
    valid_to_scan INTEGER REFERENCES scans(id)
);
CREATE UNIQUE INDEX ux_paths_current ON paths(root_id, path) WHERE valid_to_scan IS NULL;
CREATE INDEX ix_paths_file ON paths(file_id);
CREATE INDEX ix_files_hash ON files(hash);

CREATE TABLE events (
    id INTEGER PRIMARY KEY,
    scan_id INTEGER NOT NULL REFERENCES scans(id),
    kind TEXT NOT NULL,
    file_id INTEGER,
    path TEXT,
    other_path TEXT,
    detail TEXT
);
` + reviewSQL + duplicatesSQL + policiesSQL + rulesSQL + tagsSQL + tagIndexSQL + syncedSQL + decisionsSQL + writersSQL + seenSQL + dirCursorsSQL +
	removedBySQL + journalTrustSQL + forgetIndexesSQL + tagKeysSQL + eventsIndexesSQL + triggersSQL

// reviewSQL is the export and review tables, as of schema version 13.
const reviewSQL = `
CREATE TABLE exports (
    id INTEGER PRIMARY KEY,
    created_utc TEXT NOT NULL,
    path TEXT,
    after_scan INTEGER REFERENCES scans(id),
    kind TEXT NOT NULL DEFAULT 'retention'  -- 'retention' or 'duplicates' ('separate' in schema 7: no longer written)
);

CREATE TABLE export_rows (
    export_id INTEGER NOT NULL REFERENCES exports(id),
    file_id INTEGER NOT NULL REFERENCES files(id),
    hash TEXT,
    keep_until TEXT,
    file_date TEXT,
    retention TEXT,
    dup_group INTEGER,                      -- duplicates exports: the group number in the CSV
    path_id INTEGER REFERENCES paths(id),   -- duplicates and combined exports: the path shown
    tags TEXT,                              -- tags exports: the cell as exported
    name TEXT,                              -- combined exports: the name cell as exported (schema 13)
    trigger TEXT,                           -- combined exports: the trigger cell as exported (schema 27)
    PRIMARY KEY (export_id, file_id)
);

CREATE TABLE review_batches (
    id INTEGER PRIMARY KEY,
    created_utc TEXT NOT NULL,
    command TEXT NOT NULL,
    detail TEXT
);

CREATE TABLE reviews (
    id INTEGER PRIMARY KEY,
    batch_id INTEGER NOT NULL REFERENCES review_batches(id),
    file_id INTEGER NOT NULL REFERENCES files(id),
    export_id INTEGER REFERENCES exports(id),
    keep_until TEXT,
    hash TEXT,
    file_date TEXT,
    retention TEXT,
    trigger TEXT                            -- the trigger cell as set (schema 27)
);
CREATE INDEX ix_reviews_file ON reviews(file_id);
`

// migrations[v] upgrades a database from version v to v+1. Each runs in one transaction with the version bump.
var migrations = map[int]string{
	// 1 -> 2: status change time (0 = not known: filled in quietly by the next scan) and the unreadable flag.
	1: `
ALTER TABLE files ADD COLUMN ctime_ns INTEGER NOT NULL DEFAULT 0;
ALTER TABLE files ADD COLUMN unreadable_since_scan INTEGER REFERENCES scans(id);
`,
	// 2 -> 3: the current review decision on each file, and the export and review history.
	2: `
ALTER TABLE files ADD COLUMN review_date TEXT;
ALTER TABLE files ADD COLUMN action TEXT;
ALTER TABLE files ADD COLUMN retain_until TEXT;
ALTER TABLE files ADD COLUMN reviewed_utc TEXT;
ALTER TABLE files ADD COLUMN reviewed_after_scan INTEGER REFERENCES scans(id);
ALTER TABLE files ADD COLUMN reviewed_hash TEXT;
` + reviewSQLv3,
	// 3 -> 4: one date per file. review_date and retain_until become keep_until (the later of the two, so nothing is
	// kept for less time); a recorded delete becomes keep_until = the day it was decided, so it is a deletion
	// candidate. Roots get their scan settings. Export rows keep the date they were exported with, not a reason.
	3: `
ALTER TABLE files ADD COLUMN keep_until TEXT;
UPDATE files SET keep_until = CASE
    WHEN action = 'delete' THEN coalesce(substr(reviewed_utc, 1, 10), review_date, retain_until)
    WHEN retain_until IS NOT NULL AND (review_date IS NULL OR retain_until > review_date) THEN retain_until
    ELSE review_date END;
ALTER TABLE files DROP COLUMN review_date;
ALTER TABLE files DROP COLUMN action;
ALTER TABLE files DROP COLUMN retain_until;

ALTER TABLE reviews ADD COLUMN keep_until TEXT;
UPDATE reviews SET keep_until = CASE
    WHEN action = 'delete' THEN (SELECT substr(b.created_utc, 1, 10) FROM review_batches b WHERE b.id = batch_id)
    WHEN retain_until IS NOT NULL AND (review_date IS NULL OR retain_until > review_date) THEN retain_until
    ELSE review_date END;
ALTER TABLE reviews DROP COLUMN review_date;
ALTER TABLE reviews DROP COLUMN action;
ALTER TABLE reviews DROP COLUMN retain_until;
UPDATE review_batches SET command = 'update' WHERE command = 'import';

ALTER TABLE export_rows DROP COLUMN reason;
ALTER TABLE export_rows ADD COLUMN keep_until TEXT;

ALTER TABLE roots ADD COLUMN include_hidden INTEGER NOT NULL DEFAULT 0;
ALTER TABLE roots ADD COLUMN ignores TEXT NOT NULL DEFAULT '[]';
`,
	// 4 -> 5: a retention (a period counted from file_date, forever or a date) works out keep_until. An existing
	// keep_until becomes the retention it was: its date, or forever.
	4: `
ALTER TABLE files ADD COLUMN file_date TEXT;
ALTER TABLE files ADD COLUMN retention TEXT;
UPDATE files SET retention = keep_until WHERE keep_until IS NOT NULL;
ALTER TABLE export_rows ADD COLUMN file_date TEXT;
ALTER TABLE export_rows ADD COLUMN retention TEXT;
UPDATE export_rows SET retention = keep_until WHERE keep_until IS NOT NULL;
ALTER TABLE reviews ADD COLUMN file_date TEXT;
ALTER TABLE reviews ADD COLUMN retention TEXT;
UPDATE reviews SET retention = keep_until WHERE keep_until IS NOT NULL;
`,
	// 5 -> 6: deletion. A file filo deleted keeps its row, marked deleted; a delete run is recorded as a scan of
	// kind 'delete' in each root it deleted from, so a deleted file's path can be closed and its event recorded.
	5: `
ALTER TABLE files ADD COLUMN deleted_utc TEXT;
ALTER TABLE scans ADD COLUMN kind TEXT NOT NULL DEFAULT 'scan';
`,
	// 6 -> 7: duplicates. Exports get a kind (existing ones are retention exports), duplicates exports record each
	// row's group and path, and the decisions have tables of their own.
	6: `
ALTER TABLE exports ADD COLUMN kind TEXT NOT NULL DEFAULT 'retention';
ALTER TABLE export_rows ADD COLUMN dup_group INTEGER;
ALTER TABLE export_rows ADD COLUMN path_id INTEGER REFERENCES paths(id);
` + duplicatesSQLv7,
	// 7 -> 8: the duplicates redesign (docs/design/duplicates.md). No decisions to delete are stored: the marks and
	// the decision history go, with the review batches only they used. Separate contents become always. Sets of
	// records and excluded directories get tables. The marks not carried out are counted first, for the run's
	// warning (upgradeNote7).
	7: alwaysSQL + `
INSERT INTO always_hashes (hash, added_utc)
    SELECT sh.hash, b.created_utc FROM separate_hashes sh JOIN review_batches b ON b.id = sh.batch_id;
DROP TABLE separate_hashes;
DROP TABLE duplicate_marks;
DROP TABLE duplicate_reviews;
DELETE FROM review_batches WHERE id NOT IN (SELECT batch_id FROM reviews);
` + recordsSQL,
	// 8 -> 9: named retention policies (docs/design/lifespan.md, docs/design/named-retention-policies.md). Only new tables
	// and a column: every file keeps its own retention, and no file is on a policy yet.
	8: `
ALTER TABLE files ADD COLUMN policy_id INTEGER;
` + policiesSQL,
	// 9 -> 10: directory rules (docs/design/lifespan.md, docs/design/directory-rules.md). Only a new table and columns: no
	// file has been dated by a rule yet.
	9: `
ALTER TABLE files ADD COLUMN rule_id INTEGER;
ALTER TABLE files ADD COLUMN rule_dated_utc TEXT;
` + rulesSQL,
	// 10 -> 11: tags (docs/design/tags.md). Only new tables and a column: no file has a tag yet.
	10: `
ALTER TABLE export_rows ADD COLUMN tags TEXT;
` + tagsSQL,
	// 11 -> 12: tag index pages (docs/design/tag-index-pages.md). Only new tables: no index exists yet.
	11: tagIndexSQL,
	// 12 -> 13: renaming by the name cell (docs/design/tags.md, "Renaming a file by its name cell"). The name cell
	// as exported; a combined export made before has none, so its rows cannot ask for a rename.
	12: `
ALTER TABLE export_rows ADD COLUMN name TEXT;
`,
	// 13 -> 14: the device's identity in meta (docs/design/sharing.md). No SQL: migrate
	// makes the random ID and key (insertDevice).
	13: ``,
	// 14 -> 15: synced directories, the devices sharing them, and their journals (docs/design/sharing.md). Only new
	// tables: no directory is synced yet.
	14: syncedSQL,
	// 15 -> 16: shared file decisions (docs/design/sharing.md). New tables, and the
	// publish cursors, set past every decision made so far (migrate): only decisions made from now on are written to
	// the journals as they are made; the ones before are seeded when a directory is marked or joined.
	15: decisionsSQL,
	// 16 -> 17: sharing policies and tag indexes (docs/design/sharing.md): which device
	// writes an index's pages (NULL: this one), the command a policy change came from (NULL: a command here; 'journal':
	// another device's, applied), and the publish cursor for policy changes, set past every one made so far.
	16: writersSQL,
	// 17 -> 18: the settings values this device last wrote or applied (docs/design/sharing.md). A new table only.
	17: seenSQL,
	// 18 -> 19: the publish cursor for scan and delete events (docs/design/sharing.md,
	// identity facts), set past every event so far by migrate. No SQL.
	18: ``,
	// 19 -> 20: the publish cursors of each synced directory. A new table only: a directory with none starts from the
	// register's cursors.
	19: dirCursorsSQL,
	// 20 -> 21: a tag index in a synced directory is written by every device (docs/design/tag-index-pages.md, "A tag
	// index in a synced directory"): the writer goes, and removed_by, a new state, takes its place.
	20: removedBySQL,
	// 21 -> 22: trust per journal (docs/design/sharing.md, "Trust, per journal"): each
	// device's standing moves onto its journal rows, copied from devices, so nothing changes until the person
	// untrusts a device somewhere.
	21: journalTrustSQL,
	// 22 -> 23: the ignore list's entries take wildcards (docs/design/roots.md, "The ignore list"): the names saved
	// before have their *, ? and [ escaped by migrate, so each still matches only the name it was. No SQL.
	22: ``,
	// 23 -> 24: indexes on the columns that point at files and paths and had none, so forgetting files (filo roots
	// ignore, filo roots remove) no longer reads those tables once per row it deletes. Indexes only.
	23: forgetIndexesSQL,
	// 24 -> 25: tag key definitions (docs/design/tags.md, "Tag key definitions"). New tables, which migrate fills
	// with each key's definition deduced from all its values here (a mix of dates and others: unknown).
	24: tagKeysSQL,
	// 25 -> 26: indexes on events by file and by scan (docs/design/data-model.md): events grows with every scan, and
	// is looked up both ways. Indexes only.
	25: eventsIndexesSQL,
	// 26 -> 27: triggers (docs/design/triggers.md). New tables and columns, and the publish cursor of the trigger
	// changes, made by migrate (addTriggers): no file has a trigger yet. No SQL here.
	26: ``,
	// 27 -> 28: the dates a file covers (docs/design/covers.md). New columns, made by migrate
	// (addCovers): no file has a cover yet. No SQL here.
	27: ``,
	// 28 -> 29: file rules (docs/design/file-rules.md). New columns on the directory rules and new tables, made by
	// migrate (addFilingRules), which also gives every directory rule its shared ID: no filing rule exists yet. No
	// SQL here.
	28: ``,
}

// filingRuleColumns is the columns schema version 29 adds to tables made by earlier versions: a directory rule's
// shared ID (filled in by addFilingRules, never NULL after it) and whether it is disabled, and each synced
// directory's publish cursor of the question changes. addFilingRules adds each that is not there yet.
var filingRuleColumns = []struct{ table, column, decl string }{
	{"rules", "rid", "TEXT"},
	{"rules", "disabled", "INTEGER NOT NULL DEFAULT 0"},
	{"dir_cursors", "filing_questions", "INTEGER NOT NULL DEFAULT 0"},
}

// filingRulesSQL is the file rules' tables, added in schema version 29 (docs/design/file-rules.md). A filing rule
// files the files that arrive in its inbox, a directory of a root ('/'-separated, relative to the root, ” for the
// root itself). Each field is worked out, '?' (asked for each file) or NULL (not set): matches (the shape of an
// incoming name, a template, always set), rename_to (a template for the new name), move_to (a template for the
// directory it moves to, relative to the root, as inbox is), file_date ('name': from the date in the name), covers
// (only '?'), and the retention, a policy (policy_id, not declared a foreign key, as files.policy_id: the store
// refuses to remove a policy a rule names) or asked (retention_asked). filing_rule_tags is a rule's tags, a value as
// spelled and folded (tags.Fold) as tags are, or '?' for a key asked for each file. filing_questions is what is
// waiting for an answer about a file a rule filed, one row per field (a field's name as in filing_rules, or 'tag:'
// and the key). filing_question_changes is their history, as tag_changes is the tags': the file, the field, the
// rule's shared ID (” when the question was answered or dropped) and the command ('journal': another device's
// applied here; ”: a command here). filing_declines is the offers declined in an inbox, by the shape of the name. ix_events_filed finds the files a
// rule filed, by its ID in their filed event's detail. IF NOT EXISTS lets the
// upgrade tests replay it on a register created with them.
const filingRulesSQL = `
CREATE UNIQUE INDEX IF NOT EXISTS ux_rules_rid ON rules(rid);

CREATE TABLE IF NOT EXISTS filing_rules (
    id INTEGER PRIMARY KEY,
    rid TEXT NOT NULL UNIQUE,
    root_id INTEGER NOT NULL REFERENCES roots(id),
    inbox TEXT NOT NULL,
    matches TEXT NOT NULL,
    rename_to TEXT,
    move_to TEXT,
    file_date TEXT CHECK (file_date IN ('name', '?')),
    covers TEXT CHECK (covers = '?'),
    policy_id INTEGER,
    retention_asked INTEGER NOT NULL DEFAULT 0 CHECK (retention_asked IN (0, 1) AND
        (retention_asked = 0 OR policy_id IS NULL)),
    disabled INTEGER NOT NULL DEFAULT 0,
    added_utc TEXT NOT NULL,
    changed_utc TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS ix_filing_rules_inbox ON filing_rules(root_id, inbox);
CREATE INDEX IF NOT EXISTS ix_filing_rules_policy ON filing_rules(policy_id);

CREATE TABLE IF NOT EXISTS filing_rule_tags (
    rule_id INTEGER NOT NULL REFERENCES filing_rules(id),
    key TEXT NOT NULL,
    value TEXT NOT NULL,
    folded TEXT NOT NULL,
    PRIMARY KEY (rule_id, key, folded)
);

CREATE TABLE IF NOT EXISTS filing_questions (
    file_id INTEGER NOT NULL REFERENCES files(id),
    field TEXT NOT NULL,
    rule_id INTEGER NOT NULL REFERENCES filing_rules(id),
    asked_utc TEXT NOT NULL,
    PRIMARY KEY (file_id, field)
);
CREATE INDEX IF NOT EXISTS ix_filing_questions_rule ON filing_questions(rule_id);

CREATE TABLE IF NOT EXISTS filing_question_changes (
    id INTEGER PRIMARY KEY,
    file_id INTEGER NOT NULL REFERENCES files(id),
    field TEXT NOT NULL,
    rid TEXT NOT NULL,
    command TEXT NOT NULL,
    changed_utc TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS ix_filing_question_changes_file ON filing_question_changes(file_id);

CREATE INDEX IF NOT EXISTS ix_events_filed ON events(detail) WHERE kind = 'filed';

CREATE TABLE IF NOT EXISTS filing_declines (
    root_id INTEGER NOT NULL REFERENCES roots(id),
    inbox TEXT NOT NULL,
    matches TEXT NOT NULL,
    declined_utc TEXT NOT NULL,
    PRIMARY KEY (root_id, inbox, matches)
);
`

// coversColumns is the columns schema version 28 adds: a file's cover, its first and last day (an open end as
// covers.OpenStart or covers.OpenEnd), both set or both NULL and never ending before they start; the covers cell as
// exported and as set. addCovers adds each that is not there yet.
var coversColumns = []struct{ table, column, decl string }{
	{"files", "covers_from", "TEXT"},
	{"files", "covers_to", "TEXT CHECK ((covers_from IS NULL) = (covers_to IS NULL) AND " +
		"(covers_to IS NULL OR covers_from <= covers_to))"},
	{"export_rows", "covers", "TEXT"},
	{"reviews", "covers", "TEXT"},
}

// triggerColumns is the columns schema version 27 adds to tables made by earlier versions: a file's trigger and the
// cell's period, the trigger cell as exported and as set, and each synced directory's publish cursor of the trigger
// changes. addTriggers adds each that is not there yet.
var triggerColumns = []struct{ table, column, decl string }{
	{"files", "trigger_id", "INTEGER"},
	{"files", "trigger_after", "TEXT"},
	{"export_rows", "trigger", "TEXT"},
	{"reviews", "trigger", "TEXT"},
	{"dir_cursors", "trigger_changes", "INTEGER NOT NULL DEFAULT 0"},
}

// triggersSQL is the triggers, added in schema version 27 (docs/design/triggers.md). A trigger is a named event the
// person confirms has fired; a file using it has files.trigger_id set (not a declared foreign key: the store keeps it
// pointing at a trigger, and removing a trigger clears it) and files.trigger_after, the cell's period (NULL: the file
// ends when the trigger fires). Its keep_until stays stored: the retention's date while the trigger waits, the earlier
// of that and the fired date plus the period once it has fired. trigger_changes is the history, as policy_changes is
// a policy's: kind 'add', 'description', 'review', 'fired' (a fired date set, changed or taken back: new_value NULL),
// 'next', 'rename', 'move' (a merge), 'remove' or 'auto-removed', the trigger's name at the time, the field's old and new value, how many files' keep_until
// changed, and the command ('journal': another device's change applied here; NULL: a command here). IF NOT EXISTS lets
// the upgrade tests replay it on a register created with them.
const triggersSQL = `
CREATE TABLE IF NOT EXISTS triggers (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,              -- lower case: letters, digits, - and _, starting with a letter
    description TEXT NOT NULL DEFAULT '',
    review TEXT NOT NULL,                   -- how often to review it while it waits: a period (3m)
    next_review TEXT NOT NULL,              -- YYYY-MM-DD: due for review from this date while it waits
    fired TEXT,                             -- YYYY-MM-DD it fired; NULL = waiting
    added_utc TEXT NOT NULL,
    changed_utc TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS ix_files_trigger ON files(trigger_id);

CREATE TABLE IF NOT EXISTS trigger_changes (
    id INTEGER PRIMARY KEY,
    kind TEXT NOT NULL,
    trigger TEXT NOT NULL,
    old_value TEXT,
    new_value TEXT,
    files INTEGER NOT NULL DEFAULT 0,
    command TEXT,
    changed_utc TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS ix_trigger_changes_trigger ON trigger_changes(trigger, id);
`

// eventsIndexesSQL is the indexes added in schema version 26. events is the table that grows fastest, and is read by
// file (a file's history, whether a scan saw it change, forgetting files) and by scan (a scan's events, removing a
// root); without these each lookup reads the whole table. IF NOT EXISTS lets the upgrade tests replay it on a
// register created with them.
const eventsIndexesSQL = `
CREATE INDEX IF NOT EXISTS ix_events_file ON events(file_id);
CREATE INDEX IF NOT EXISTS ix_events_scan ON events(scan_id);
`

// tagKeysSQL is the tag key definitions, added in schema version 25 (docs/design/tags.md, "Tag key definitions").
// tag_keys is each key's definition: its type, and whether a file may have several values of it. set_utc is when the
// person set it, which keeps it with no file; NULL is a definition deduced from the key's values, which goes with
// the key's last value on a file not deleted by filo: a deduced row whose key no such file has is read as none, and
// replaced when the key comes back, unless held: taken in from another device's journal while no file here had the
// key, it is kept with no file until the journal removes it (docs/design/sharing.md, tag key definitions). tag_key_values is a list key's allowed values, spelled as first given and
// matched folded (tags.Fold), as tags are. A bare tag has no definition. IF NOT EXISTS lets the upgrade tests replay
// it on a register created with them.
const tagKeysSQL = `
CREATE TABLE IF NOT EXISTS tag_keys (
    key TEXT PRIMARY KEY,                   -- lower case, never ''
    type TEXT NOT NULL,                     -- 'date', 'string', 'list' or 'unknown'
    several INTEGER NOT NULL DEFAULT 0,     -- 1: several values per file; 0: once
    set_utc TEXT,                           -- when the person set it; NULL: deduced
    held INTEGER NOT NULL DEFAULT 0,        -- 1: deduced on another device, kept with no file here
    changed_utc TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS tag_key_values (
    key TEXT NOT NULL REFERENCES tag_keys(key),
    value TEXT NOT NULL,
    folded TEXT NOT NULL,
    added_utc TEXT NOT NULL,
    PRIMARY KEY (key, folded)
);
`

// forgetIndexesSQL is the indexes added in schema version 24: one on every column that points at files or paths and
// had none. With foreign keys on, SQLite looks up each deleted files or paths row in these columns; without an index
// that reads the whole table once per row, and export_rows grows by a row per file with every export. IF NOT EXISTS
// lets the upgrade tests replay it on a register created with them.
const forgetIndexesSQL = `
CREATE INDEX IF NOT EXISTS ix_export_rows_file ON export_rows(file_id);
CREATE INDEX IF NOT EXISTS ix_export_rows_path ON export_rows(path_id);
CREATE INDEX IF NOT EXISTS ix_shared_files_file ON shared_files(file_id);
`

// journalTrustSQL is trust per journal, added in schema version 22: whether a device is trusted, untrusted on purpose
// or retired in each synced directory's journal, and who vouched for it there. A device trusted before is trusted in
// every journal it was met in.
const journalTrustSQL = `
ALTER TABLE journals ADD COLUMN trusted_utc TEXT;
ALTER TABLE journals ADD COLUMN vouched_by TEXT;
ALTER TABLE journals ADD COLUMN untrusted_utc TEXT;
ALTER TABLE journals ADD COLUMN untrusted_by TEXT;
ALTER TABLE journals ADD COLUMN untrusted_seq INTEGER;
ALTER TABLE journals ADD COLUMN retired_utc TEXT;
ALTER TABLE journals ADD COLUMN retired_by TEXT;
UPDATE journals SET
    trusted_utc = (SELECT d.trusted_utc FROM devices d WHERE d.dev = journals.dev),
    vouched_by = (SELECT d.vouched_by FROM devices d WHERE d.dev = journals.dev),
    retired_utc = (SELECT d.retired_utc FROM devices d WHERE d.dev = journals.dev),
    retired_by = (SELECT d.retired_by FROM devices d WHERE d.dev = journals.dev);
INSERT INTO journals (synced_id, dev, trusted_utc, vouched_by)
    SELECT DISTINCT v.synced_id, d.dev, d.trusted_utc, d.vouched_by FROM devices d JOIN journals v ON v.dev = d.vouched_by
    WHERE d.trusted_utc IS NOT NULL AND NOT EXISTS (SELECT 1 FROM journals k WHERE k.dev = d.dev AND k.synced_id = v.synced_id);
`

// removedBySQL is what schema version 21 makes of tag_indexes.writer (schema 17), the one device that wrote a synced
// index's pages: every device writes them now, so the column becomes removed_by, set when another device removed
// the index while pages this device wrote are left (NULL: kept). No index is removed by the upgrade.
const removedBySQL = `
ALTER TABLE tag_indexes RENAME COLUMN writer TO removed_by;
UPDATE tag_indexes SET removed_by = NULL;
`

// dirCursorsSQL is the publish cursors of each synced directory, added in schema version 20: how far this device has
// written its decisions and facts to its journal there, so a directory that could not be written (its journal ahead,
// left for later) is caught up on its own, and the others are never written again what they have already. A
// directory with no row starts from the register's cursors (meta), which move on with every run.
const dirCursorsSQL = `
CREATE TABLE dir_cursors (
    synced_id INTEGER PRIMARY KEY,
    reviews INTEGER NOT NULL,
    tag_changes INTEGER NOT NULL,
    policy_changes INTEGER NOT NULL,
    events INTEGER NOT NULL
);
`

// seenSQL is the settings seen, added in schema version 18: for each setting (a policy: synced_id 0, as a policy is
// global; the others by synced directory), the value this device last wrote to a journal or applied from one. Only a
// value here that differs from it is a change of this device's to write: a value taken in (the safe side of a
// conflict, a policy from another synced directory) is never written back as one.
const seenSQL = `
CREATE TABLE settings_seen (
    synced_id INTEGER NOT NULL,
    key TEXT NOT NULL,
    value TEXT NOT NULL,
    PRIMARY KEY (synced_id, key)
);
`

// writersSQL is what schema version 17 adds to tables made by earlier versions: tag_indexes.writer, the device
// that writes an index's pages (NULL: this one), and policy_changes.command ('journal': another device's change,
// applied here; NULL: a command here).
const writersSQL = `
ALTER TABLE tag_indexes ADD COLUMN writer TEXT;
ALTER TABLE policy_changes ADD COLUMN command TEXT;
`

// syncedSQL is the synced directories, added in schema version 15. A synced directory is known by the ID in its mark
// (sync_id); on this device it is a directory of a root, joined, or a mark the person chose to ignore (root_id and dir
// then say where it was found). mark is the mark's line as read or written, to write back if it is lost.
// found_marks are the marks the scans have seen that are neither joined nor ignored (sync_id NULL: a .filo with no
// readable mark, problem says why). devices are every device met in a journal, by ID, with its key and name from its
// line 1; trusted_utc is set when the person trusted it at a join, or a trusted device vouched for it (vouched_by);
// retired_utc when a trusted device retired it (retired_by). journals is what this device has read of each journal
// of each synced directory (its own too): up to which line, at which byte, why reading stopped if it did, and, for a
// retired device, the last of its lines a retire line kept there (each synced directory's journal of a device has its
// own numbering). Status files are not kept: they are read from .filo/ on every run, so a device's hourly status
// writes nothing to the register (and takes no snapshot). journal_lines are those lines, byte for byte as
// read (or written), so a journal lost or damaged can be written back.
const syncedSQL = `
CREATE TABLE synced_dirs (
    id INTEGER PRIMARY KEY,
    sync_id TEXT NOT NULL UNIQUE,
    root_id INTEGER NOT NULL REFERENCES roots(id),
    dir TEXT NOT NULL,
    state TEXT NOT NULL,                    -- 'joined' or 'ignored'
    mark BLOB,
    added_utc TEXT NOT NULL
);

CREATE TABLE found_marks (
    root_id INTEGER NOT NULL REFERENCES roots(id),
    dir TEXT NOT NULL,
    sync_id TEXT,
    problem TEXT,
    found_utc TEXT NOT NULL,
    PRIMARY KEY (root_id, dir)
);

CREATE TABLE devices (
    dev TEXT PRIMARY KEY,
    key TEXT NOT NULL,
    name TEXT NOT NULL,
    created_utc TEXT,
    trusted_utc TEXT,
    vouched_by TEXT,
    retired_utc TEXT,
    retired_by TEXT,
    snoozed_until TEXT
);

CREATE TABLE journals (
    synced_id INTEGER NOT NULL REFERENCES synced_dirs(id),
    dev TEXT NOT NULL,
    seq INTEGER NOT NULL DEFAULT 0,
    byte_offset INTEGER NOT NULL DEFAULT 0,
    problem TEXT,
    retired_seq INTEGER,                    -- the device retired: its lines after this one are refused
    PRIMARY KEY (synced_id, dev)
);

CREATE TABLE journal_lines (
    synced_id INTEGER NOT NULL REFERENCES synced_dirs(id),
    dev TEXT NOT NULL,
    seq INTEGER NOT NULL,
    raw BLOB NOT NULL,
    PRIMARY KEY (synced_id, dev, seq)
);
`

// tagIndexSQL is the tag index pages, added in schema version 12. An index is declared on a directory of a root
// ('/'-separated, relative to the root, the empty path for the root itself) and named: its pages are NAME.html and
// .NAME/ in that directory. data_hash is the hash of the data its pages were last written from in full (NULL: never,
// or the last writing failed, with why in problem). tag_index_files is every file and directory Filo wrote for it,
// with each file's SHA-256 as written (NULL for a directory): Filo replaces or removes only those, and only while
// they are unchanged.
const tagIndexSQL = `
CREATE TABLE tag_indexes (
    id INTEGER PRIMARY KEY,
    root_id INTEGER NOT NULL REFERENCES roots(id),
    dir TEXT NOT NULL,
    name TEXT NOT NULL,
    added_utc TEXT NOT NULL,
    data_hash TEXT,
    written_utc TEXT,
    problem TEXT,
    UNIQUE (root_id, dir, name)
);

CREATE TABLE tag_index_files (
    index_id INTEGER NOT NULL REFERENCES tag_indexes(id),
    path TEXT NOT NULL,
    hash TEXT,
    PRIMARY KEY (index_id, path)
);
`

// tagsSQL is the tags, added in schema version 11. A file has a tag while it has a row in tags: its key (lower case;
// the empty string for a bare tag), its value as spelled, and the value folded (tags.Fold), which it is matched on, so a file has
// each tag once in any case. The spelling is the tag's, the same for every file (the store gives a new file the
// spelling the tag has already). Rows of a file deleted by filo stay, and are left out of every listing. tag_changes
// is the history: every tag added or removed, by which command ('tag', 'untag', 'rename', 'update', 'scan' for the
// tags a new file took from its copies, 'duplicates apply' for the tags a copy kept took from a copy deleted), for the
// journal of decisions shared between devices (roadmap item 9c).
const tagsSQL = `
CREATE TABLE tags (
    file_id INTEGER NOT NULL REFERENCES files(id),
    key TEXT NOT NULL,
    value TEXT NOT NULL,
    folded TEXT NOT NULL,
    added_utc TEXT NOT NULL,
    PRIMARY KEY (file_id, key, folded)
);
CREATE INDEX ix_tags_tag ON tags(key, folded);

CREATE TABLE tag_changes (
    id INTEGER PRIMARY KEY,
    kind TEXT NOT NULL,                     -- 'add' or 'remove'
    file_id INTEGER NOT NULL REFERENCES files(id),
    key TEXT NOT NULL,
    value TEXT NOT NULL,                    -- as spelled
    command TEXT NOT NULL,
    changed_utc TEXT NOT NULL
);
CREATE INDEX ix_tag_changes_file ON tag_changes(file_id);
`

// rulesSQL is the directory rules, added in schema version 10. A rule names a policy for the files under a directory
// of a root ('/'-separated, relative to the root, the empty path for the root itself) whose name matches its pattern
// (as typed; '*' for none). pattern_key is the pattern in lower case: a directory's patterns are unique in any case.
// letters is the pattern's length, every character but * (rules.Length; the column was named before a ? counted),
// stored for reading the register by hand: matching works it out again. A rule keeps its policy in use: the store
// refuses to remove a policy a rule names. files.rule_id is not declared a foreign key: removing a rule sets it to
// NULL, and files.rule_dated_utc stays, so no rule dates that file again.
const rulesSQL = `
CREATE TABLE rules (
    id INTEGER PRIMARY KEY,
    root_id INTEGER NOT NULL REFERENCES roots(id),
    dir TEXT NOT NULL,
    pattern TEXT NOT NULL,
    pattern_key TEXT NOT NULL,
    letters INTEGER NOT NULL,
    policy_id INTEGER NOT NULL REFERENCES policies(id),
    added_utc TEXT NOT NULL,
    UNIQUE (root_id, dir, pattern_key)
);
CREATE INDEX ix_files_rule ON files(rule_id);
`

// policiesSQL is the named retention policies, added in schema version 9. A file on a policy has files.policy_id set
// and files.retention NULL; its keep_until is worked out from the policy's value and stored, as for a retention of
// its own. files.policy_id is not declared a foreign key, so the store keeps it pointing at a policy (a policy in use
// is never removed). policy_changes is the history: kind 'add', 'set', 'rename', 'move' or 'remove', the policy's
// name at the time, its old and new value (for 'rename' and 'move', new_value is the policy moved to) and how many
// files the change touched.
const policiesSQL = `
CREATE TABLE policies (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,              -- lower case: letters, digits, - and _, starting with a letter
    value TEXT,                             -- a period (7y), a date (YYYY-MM-DD) or 'forever'; NULL = none yet
    added_utc TEXT NOT NULL,
    changed_utc TEXT NOT NULL
);
CREATE INDEX ix_files_policy ON files(policy_id);

CREATE TABLE policy_changes (
    id INTEGER PRIMARY KEY,
    kind TEXT NOT NULL,
    policy TEXT NOT NULL,
    old_value TEXT,
    new_value TEXT,
    files INTEGER NOT NULL DEFAULT 0,
    changed_utc TEXT NOT NULL
);
`

// duplicatesSQL is the duplicates tables as of schema version 8. A content is always (never a duplicate group) while
// its hash is in always_hashes. A file is one of a set of records while its row's hash is the file's hash, so an
// edited record leaves its set by itself. An excluded directory is a path relative to its root ('/'-separated, the
// empty path for the whole root): files under it, the whole subtree, never count as duplicates.
const duplicatesSQL = alwaysSQL + `
CREATE INDEX ix_files_inode ON files(inode);
` + recordsSQL

// alwaysSQL is the contents always, added in schema version 8 (from version 7's separate_hashes).
const alwaysSQL = `
CREATE TABLE always_hashes (hash TEXT PRIMARY KEY, added_utc TEXT NOT NULL);
`

// recordsSQL is the sets of records and the excluded directories, added in schema version 8.
const recordsSQL = `
CREATE TABLE duplicate_records (
    file_id INTEGER PRIMARY KEY REFERENCES files(id),
    hash TEXT NOT NULL,
    set_id INTEGER NOT NULL,
    added_utc TEXT NOT NULL
);
CREATE INDEX ix_duplicate_records_set ON duplicate_records(set_id);

CREATE TABLE excluded_dirs (
    root_id INTEGER NOT NULL REFERENCES roots(id),
    path TEXT NOT NULL,
    added_utc TEXT NOT NULL,
    PRIMARY KEY (root_id, path)
);
`

// duplicatesSQLv7 is the duplicates tables of schema version 7, the first design: a mark counted only while its
// hash was the file's hash. Migration 6 -> 7 creates them; 7 -> 8 replaces them.
const duplicatesSQLv7 = `
CREATE TABLE duplicate_marks (
    file_id INTEGER PRIMARY KEY REFERENCES files(id),
    hash TEXT NOT NULL,
    export_id INTEGER REFERENCES exports(id),
    batch_id INTEGER NOT NULL REFERENCES review_batches(id)
);

CREATE TABLE separate_hashes (
    hash TEXT PRIMARY KEY,
    export_id INTEGER REFERENCES exports(id),
    batch_id INTEGER NOT NULL REFERENCES review_batches(id)
);

CREATE TABLE duplicate_reviews (
    id INTEGER PRIMARY KEY,
    batch_id INTEGER NOT NULL REFERENCES review_batches(id),
    export_id INTEGER REFERENCES exports(id),
    file_id INTEGER REFERENCES files(id),
    hash TEXT NOT NULL,
    decision TEXT NOT NULL
);
CREATE INDEX ix_duplicate_reviews_file ON duplicate_reviews(file_id);
CREATE INDEX ix_files_inode ON files(inode);
`

// reviewSQLv3 is the review tables as schema version 3 added them; migration 3 -> 4 reshapes them.
const reviewSQLv3 = `
CREATE TABLE exports (
    id INTEGER PRIMARY KEY,
    created_utc TEXT NOT NULL,
    path TEXT,
    after_scan INTEGER REFERENCES scans(id)
);

CREATE TABLE export_rows (
    export_id INTEGER NOT NULL REFERENCES exports(id),
    file_id INTEGER NOT NULL REFERENCES files(id),
    reason TEXT NOT NULL,
    hash TEXT,
    PRIMARY KEY (export_id, file_id)
);

CREATE TABLE review_batches (
    id INTEGER PRIMARY KEY,
    created_utc TEXT NOT NULL,
    command TEXT NOT NULL,
    detail TEXT
);

CREATE TABLE reviews (
    id INTEGER PRIMARY KEY,
    batch_id INTEGER NOT NULL REFERENCES review_batches(id),
    file_id INTEGER NOT NULL REFERENCES files(id),
    export_id INTEGER REFERENCES exports(id),
    review_date TEXT,
    action TEXT,
    retain_until TEXT,
    hash TEXT
);
CREATE INDEX ix_reviews_file ON reviews(file_id);
`
