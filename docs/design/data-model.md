# Data model (schema version 29)

The register as `internal/store/schema.go` creates it (`schemaSQL`), with the meaning of each column. Keep the
interval history and the partial unique index.

```sql
CREATE TABLE meta  (key TEXT PRIMARY KEY, value TEXT NOT NULL);
    -- schema_version, created_utc, hash_algorithm (sha256: a database with another is refused), last_write_utc;
    -- device_id, device_name, device_key (schema 14: this device's ID, name and ed25519 key seed, base64; made
    -- with the database or by the upgrade, and checked whenever read: see Sharing decisions between devices);
    -- publish_reviews_id, publish_tag_changes_id (schema 16: the last review and tag change written to the journals,
    -- or looked at and not for them; the upgrade sets them past every one made before), publish_policy_changes_id
    -- (schema 17, the same for the policy history), publish_events_id (schema 19, the same for the scans' and
    -- delete runs' events: identity facts)

CREATE TABLE roots (
    id INTEGER PRIMARY KEY,
    path TEXT NOT NULL UNIQUE,          -- absolute, symlinks resolved
    mount_path TEXT,                    -- the mount point the root lives under; NULL = the filesystem of /
    added_utc TEXT NOT NULL,
    include_hidden INTEGER NOT NULL DEFAULT 0,          -- the root's scan settings
    ignores TEXT NOT NULL DEFAULT '[]');                -- JSON array of the ignore list: names (any depth) and paths

CREATE TABLE scans (
    id INTEGER PRIMARY KEY, started_utc TEXT NOT NULL, finished_utc TEXT,
    root_id INTEGER NOT NULL REFERENCES roots(id),
    kind TEXT NOT NULL DEFAULT 'scan',  -- 'scan'; 'delete' for a delete run's record in a root, 'rename' for an
                                        -- update's renames in a root (schema 13)
    scope TEXT NOT NULL DEFAULT '',     -- relative to root; '' = the whole root
    include_hidden INTEGER NOT NULL DEFAULT 0, ignores TEXT,  -- the root's settings when it ran
    files_seen INTEGER, new_count INTEGER, changed_count INTEGER, moved_count INTEGER,
    missing_count INTEGER, error_count INTEGER, elapsed_ms INTEGER);

CREATE TABLE files (
    id INTEGER PRIMARY KEY,
    kind TEXT NOT NULL,                 -- 'file' | 'symlink'
    size INTEGER NOT NULL, mtime_ns INTEGER NOT NULL,   -- Unix nanoseconds
    ctime_ns INTEGER NOT NULL DEFAULT 0,                -- status change time; 0 = not known
    hash TEXT,                          -- NULL for symlinks and files never read; stale while unreadable_since_scan is set
    unreadable_since_scan INTEGER REFERENCES scans(id), -- NULL = read fine the last time it was hashed
    inode INTEGER,                      -- NULL for symlinks, or where the platform gives none
    link_target TEXT, link_broken INTEGER NOT NULL DEFAULT 0,
    first_seen_scan INTEGER NOT NULL REFERENCES scans(id),
    -- the current lifespan; the history is in reviews (and policy_changes)
    file_date TEXT,                     -- YYYY-MM-DD a retention period counts from; NULL = none
    retention TEXT,                     -- as given: a period (7y), 'forever' or YYYY-MM-DD; NULL = none or a policy
    keep_until TEXT,                    -- worked out from the retention, the cover and a fired trigger:
                                        -- YYYY-MM-DD or 'forever'; NULL = undated (waiting, with a waiting
                                        -- trigger; no end, with a period and a cover with no end)
    reviewed_utc TEXT,                  -- when the retention was last set; NULL = never
    reviewed_after_scan INTEGER REFERENCES scans(id), -- the latest scan the setting saw (an update: its export's)
    reviewed_hash TEXT,                 -- the content the retention was set on
    deleted_utc TEXT,                   -- when filo disposed it; its path is closed. NULL = not deleted by filo
    policy_id INTEGER,                  -- its policy (policies.id; retention is then NULL); NULL = none.
                                        -- Not a declared foreign key: the store keeps it pointing at a policy
    rule_id INTEGER,                    -- the rule that set its policy (rules.id); NULL = none, the rule removed,
                                        -- or its retention since set by hand
    rule_dated_utc TEXT,                -- when a rule set its policy; once set, no rule does it again
    trigger_id INTEGER,                 -- its trigger (triggers.id; schema 27); NULL = none. Not a declared
                                        -- foreign key: the store keeps it pointing at a trigger
    trigger_after TEXT,                 -- the trigger cell's period; NULL = it ends when the trigger fires
    covers_from TEXT,                   -- the dates it covers (schema 28; see The dates a file covers): its
    covers_to TEXT CHECK ((covers_from IS NULL) = (covers_to IS NULL) AND -- first and last day, YYYY-MM-DD;
        (covers_to IS NULL OR covers_from <= covers_to)));               -- an open end 0001-01-01 or
                                        -- 9999-12-31, never shown; both NULL = none

CREATE TABLE paths (
    id INTEGER PRIMARY KEY, file_id INTEGER NOT NULL REFERENCES files(id),
    root_id INTEGER NOT NULL REFERENCES roots(id),
    path TEXT NOT NULL,                 -- relative to the root, '/' separators
    valid_from_scan INTEGER NOT NULL REFERENCES scans(id),
    valid_to_scan INTEGER REFERENCES scans(id));       -- NULL = current location
CREATE UNIQUE INDEX ux_paths_current ON paths(root_id, path) WHERE valid_to_scan IS NULL;
CREATE INDEX ix_paths_file ON paths(file_id);
CREATE INDEX ix_files_hash ON files(hash);

CREATE TABLE events (
    id INTEGER PRIMARY KEY, scan_id INTEGER NOT NULL REFERENCES scans(id),
    kind TEXT NOT NULL,                 -- moved | missing | changed | possible_move | error | other_fs |
                                        -- deleted | same_as_deleted | copy_tags
    file_id INTEGER, path TEXT, other_path TEXT, detail TEXT);
CREATE INDEX ix_events_file ON events(file_id);   -- schema 26, with the one below: events is the table that grows
CREATE INDEX ix_events_scan ON events(scan_id);   -- fastest, and is looked up by file (a file's history, whether a
                                                  -- scan saw it change) and by scan (a scan's events, removing a root)

-- exports and the history of retentions
CREATE TABLE exports (
    id INTEGER PRIMARY KEY, created_utc TEXT NOT NULL,
    path TEXT,                          -- the CSV written
    after_scan INTEGER REFERENCES scans(id),           -- the latest finished scan at export
    kind TEXT NOT NULL DEFAULT 'retention');           -- 'files' (combined) or 'duplicates'; 'retention' and
                                                       -- 'tags' in a register from before 2026-11-27
CREATE TABLE export_rows (
    export_id INTEGER NOT NULL REFERENCES exports(id), file_id INTEGER NOT NULL REFERENCES files(id),
    hash TEXT,                          -- the content shown; the update refuses the row if it has changed
    keep_until TEXT,                    -- the date exported
    file_date TEXT, retention TEXT,     -- as exported (file_date as read from the name, marked !; retention a
                                        -- policy's name for a file on one); cells left as these are untouched
    dup_group INTEGER,                  -- duplicates exports: the group number in the CSV
    path_id INTEGER REFERENCES paths(id),              -- duplicates and combined exports: the path shown
    tags TEXT,                          -- combined exports: the tags cell as exported
    name TEXT,                          -- combined exports: the name cell as exported (schema 13)
    trigger TEXT,                       -- combined exports: the trigger cell as exported (schema 27)
    covers TEXT,                        -- combined exports: the covers cell as exported (schema 28)
    PRIMARY KEY (export_id, file_id));
CREATE INDEX ix_export_rows_file ON export_rows(file_id);   -- schema 24, with the two below: every column
CREATE INDEX ix_export_rows_path ON export_rows(path_id);   -- that points at files or paths is indexed, since
                                                            -- forgetting files looks each deleted row up in them
CREATE TABLE review_batches (
    id INTEGER PRIMARY KEY, created_utc TEXT NOT NULL,
    command TEXT NOT NULL,              -- 'update'; 'delete' for a retention typed at filo dispose's prompt;
                                        -- 'policies' (a move or rename); 'rules add', 'rules move', 'rules copy'
                                        -- 'scan' (policies set by rules) and 'set' (filo file set)
    detail TEXT);                       -- the CSV read, or what the command did
CREATE TABLE reviews (                  -- append-only: every retention ever set or cleared
    id INTEGER PRIMARY KEY, batch_id INTEGER NOT NULL REFERENCES review_batches(id),
    file_id INTEGER NOT NULL REFERENCES files(id), export_id INTEGER REFERENCES exports(id),
    keep_until TEXT,                    -- NULL = cleared
    hash TEXT,
    file_date TEXT, retention TEXT,
    trigger TEXT,                       -- the trigger cell as set (schema 27)
    covers TEXT);                       -- the cover as set, in its shortest spelling (schema 28)
CREATE INDEX ix_reviews_file ON reviews(file_id);

-- duplicates (see Duplicates)
CREATE TABLE always_hashes (            -- contents that belong everywhere: never a duplicate group
    hash TEXT PRIMARY KEY, added_utc TEXT NOT NULL);
CREATE INDEX ix_files_inode ON files(inode);            -- hard links
CREATE TABLE duplicate_records (        -- copies kept on purpose together; a file is one only while hash = files.hash
    file_id INTEGER PRIMARY KEY REFERENCES files(id), hash TEXT NOT NULL,
    set_id INTEGER NOT NULL, added_utc TEXT NOT NULL);
CREATE INDEX ix_duplicate_records_set ON duplicate_records(set_id);
CREATE TABLE excluded_dirs (            -- files under them (the whole subtree) never count as duplicates
    root_id INTEGER NOT NULL REFERENCES roots(id),
    path TEXT NOT NULL,                 -- relative to the root, '/'-separated; '' = the whole root; moved with
                                        -- the root when a new root takes it in
    added_utc TEXT NOT NULL, PRIMARY KEY (root_id, path));

-- named retention policies (see Lifespan, Named retention policies)
CREATE TABLE policies (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,          -- lower case: letters, digits, - and _, starting with a letter
    value TEXT,                         -- a period (7y), a date (YYYY-MM-DD) or 'forever'; NULL = none yet
    added_utc TEXT NOT NULL, changed_utc TEXT NOT NULL);
CREATE INDEX ix_files_policy ON files(policy_id);
CREATE TABLE policy_changes (           -- the history of policies
    id INTEGER PRIMARY KEY,
    kind TEXT NOT NULL,                 -- 'add', 'set', 'rename', 'move' or 'remove'
    policy TEXT NOT NULL,               -- its name at the time
    old_value TEXT, new_value TEXT,     -- for 'rename' and 'move', new_value is the policy moved to
    files INTEGER NOT NULL DEFAULT 0,   -- how many files the change touched
    changed_utc TEXT NOT NULL,
    command TEXT);                      -- 'journal': another device's change applied here (schema 17); NULL = here

-- triggers (schema 27; see Triggers)
CREATE TABLE triggers (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,          -- lower case: letters, digits, - and _, starting with a letter
    description TEXT NOT NULL DEFAULT '',
    review TEXT NOT NULL,               -- how often to review it while it waits: a period (3m)
    next_review TEXT NOT NULL,          -- YYYY-MM-DD: due for review from this date while it waits
    fired TEXT,                         -- YYYY-MM-DD it fired; NULL = waiting
    added_utc TEXT NOT NULL, changed_utc TEXT NOT NULL);
CREATE INDEX ix_files_trigger ON files(trigger_id);
CREATE TABLE trigger_changes (          -- the history of triggers
    id INTEGER PRIMARY KEY,
    kind TEXT NOT NULL,                 -- 'add', 'description', 'review', 'fired' (set, changed or taken
                                        -- back: new_value NULL), 'next', 'rename', 'move' (a merge), 'remove'
                                        -- or 'auto-removed'
    trigger TEXT NOT NULL,              -- its name at the time
    old_value TEXT, new_value TEXT,     -- the field's; for 'rename' and 'move', new_value is the trigger moved to
    files INTEGER NOT NULL DEFAULT 0,   -- how many files' keep_until the change changed
    command TEXT,                       -- 'journal': another device's change applied here; NULL = here
    changed_utc TEXT NOT NULL);
CREATE INDEX ix_trigger_changes_trigger ON trigger_changes(trigger, id); -- a trigger's last change, by name

-- directory rules (see Lifespan, Directory rules)
CREATE TABLE rules (
    id INTEGER PRIMARY KEY,
    root_id INTEGER NOT NULL REFERENCES roots(id),
    dir TEXT NOT NULL,                  -- relative to the root, '/'-separated; '' = the root itself
    pattern TEXT NOT NULL,              -- as typed; '*' for none
    pattern_key TEXT NOT NULL,          -- the pattern in lower case
    letters INTEGER NOT NULL,           -- the pattern's length, every character but * (for reading by hand;
                                        -- matching works it out again)
    policy_id INTEGER NOT NULL REFERENCES policies(id),
    added_utc TEXT NOT NULL,
    rid TEXT,                           -- schema 29: the shared ID (see File rules, "Rule IDs"), never NULL after
                                        -- the upgrade: derived inside a synced directory, else random
    disabled INTEGER NOT NULL DEFAULT 0,  -- schema 29: 1 = sets no policy, counts as absent
    UNIQUE (root_id, dir, pattern_key));
CREATE INDEX ix_files_rule ON files(rule_id);
CREATE UNIQUE INDEX ux_rules_rid ON rules(rid);

-- file rules (schema 29; see File rules)
CREATE TABLE filing_rules (             -- each field: a value, '?' (asked for each file) or NULL (not set)
    id INTEGER PRIMARY KEY,
    rid TEXT NOT NULL UNIQUE,           -- the shared ID, random
    root_id INTEGER NOT NULL REFERENCES roots(id),
    inbox TEXT NOT NULL,                -- relative to the root, '/'-separated; '' = the root itself
    matches TEXT NOT NULL,              -- the shape of an incoming name, a template; always set
    rename_to TEXT,                     -- a template for the new name
    move_to TEXT,                       -- a template for the directory it moves to, relative to the root
    file_date TEXT CHECK (file_date IN ('name', '?')),  -- 'name': from the date in the name
    covers TEXT CHECK (covers = '?'),   -- only asked, never worked out
    policy_id INTEGER,                  -- the retention, a policy; not a declared foreign key: the store keeps it
                                        -- pointing at a policy (one a rule names is never removed)
    retention_asked INTEGER NOT NULL DEFAULT 0 CHECK (retention_asked IN (0, 1) AND
        (retention_asked = 0 OR policy_id IS NULL)),
    disabled INTEGER NOT NULL DEFAULT 0,  -- 1 = offers and files nothing
    added_utc TEXT NOT NULL, changed_utc TEXT NOT NULL);
CREATE INDEX ix_filing_rules_inbox ON filing_rules(root_id, inbox);
CREATE INDEX ix_filing_rules_policy ON filing_rules(policy_id);
CREATE TABLE filing_rule_tags (
    rule_id INTEGER NOT NULL REFERENCES filing_rules(id),
    key TEXT NOT NULL,                  -- lower case; '' for a bare tag
    value TEXT NOT NULL, folded TEXT NOT NULL,  -- as spelled and folded, as tags; '?' = asked for each file
    PRIMARY KEY (rule_id, key, folded));
CREATE TABLE filing_questions (         -- what is waiting for an answer about a file a rule filed
    file_id INTEGER NOT NULL REFERENCES files(id),
    field TEXT NOT NULL,                -- a field as named in filing_rules, or 'tag:' and the key
    rule_id INTEGER NOT NULL REFERENCES filing_rules(id),
    asked_utc TEXT NOT NULL,            -- when it began waiting
    PRIMARY KEY (file_id, field));
CREATE INDEX ix_filing_questions_rule ON filing_questions(rule_id);
CREATE TABLE filing_declines (          -- offers declined, so they are not made again
    root_id INTEGER NOT NULL REFERENCES roots(id),
    inbox TEXT NOT NULL,
    matches TEXT NOT NULL,              -- the shape of the name declined
    declined_utc TEXT NOT NULL,
    PRIMARY KEY (root_id, inbox, matches));

-- tags (see Tags)
CREATE TABLE tags (                     -- a file has a tag while it has the row; rows of a file filo disposed stay
    file_id INTEGER NOT NULL REFERENCES files(id),
    key TEXT NOT NULL,                  -- lower case; '' for a bare tag
    value TEXT NOT NULL,                -- as spelled: the tag's spelling, the same on every file
    folded TEXT NOT NULL,               -- the value case-folded, what it is matched on
    added_utc TEXT NOT NULL,
    PRIMARY KEY (file_id, key, folded));
CREATE INDEX ix_tags_tag ON tags(key, folded);
CREATE TABLE tag_changes (              -- append-only: every tag added or removed, for the journal (Sharing decisions)
    id INTEGER PRIMARY KEY,
    kind TEXT NOT NULL,                 -- 'add' or 'remove'
    file_id INTEGER NOT NULL REFERENCES files(id),
    key TEXT NOT NULL, value TEXT NOT NULL,
    command TEXT NOT NULL,              -- 'tag', 'untag', 'rename', 'update', or 'scan' (taken from copies)
    changed_utc TEXT NOT NULL);
CREATE INDEX ix_tag_changes_file ON tag_changes(file_id);
CREATE TABLE tag_keys (                 -- schema 25: each key's definition (Tags, "Tag key definitions")
    key TEXT PRIMARY KEY,               -- lower case; a bare tag has none
    type TEXT NOT NULL,                 -- 'date', 'string', 'list' or 'unknown'
    several INTEGER NOT NULL DEFAULT 0, -- 1: several values per file; 0: once
    set_utc TEXT,                       -- when the person set it, kept with no file; NULL: deduced from the values,
                                        -- and none once no file not deleted by Filo has the key (the row goes at
                                        -- the next tag change of the key)
    held INTEGER NOT NULL DEFAULT 0,    -- 1: deduced on another device and taken in from its journal while no file
                                        -- here had the key: kept with no file until the journal removes it
    changed_utc TEXT NOT NULL);
CREATE TABLE tag_key_values (           -- schema 25: a list key's allowed values
    key TEXT NOT NULL REFERENCES tag_keys(key),
    value TEXT NOT NULL,                -- as first spelled
    folded TEXT NOT NULL,               -- matched on, as a tag's value
    added_utc TEXT NOT NULL,
    PRIMARY KEY (key, folded));

-- tag index pages (see Tag index pages)
CREATE TABLE tag_indexes (
    id INTEGER PRIMARY KEY,
    root_id INTEGER NOT NULL REFERENCES roots(id),
    dir TEXT NOT NULL,                  -- relative to the root; '' = the root itself
    name TEXT NOT NULL,                 -- NAME.html and .NAME/
    added_utc TEXT NOT NULL,
    data_hash TEXT,                     -- the data of the last full write; NULL = never written in full
    written_utc TEXT,                   -- when its pages were last brought up to date
    problem TEXT,                       -- why the last writing failed; NULL = it did not
    removed_by TEXT,                    -- removed on that device while this one's pages are left (schema 21;
                                        -- replaced schema 17's writer); NULL = kept
    UNIQUE (root_id, dir, name));
CREATE TABLE tag_index_files (          -- every file and directory Filo wrote in an index
    index_id INTEGER NOT NULL REFERENCES tag_indexes(id),
    path TEXT NOT NULL,                 -- relative to the index's directory: 'index.html', '.index/_/index.html'
    hash TEXT,                          -- the file's SHA-256 as written; NULL = a directory
    PRIMARY KEY (index_id, path));

-- Sharing decisions between devices (schema 15).
CREATE TABLE synced_dirs (              -- the synced directories this device knows, by the ID in their mark
    id INTEGER PRIMARY KEY,
    sync_id TEXT NOT NULL UNIQUE,
    root_id INTEGER NOT NULL REFERENCES roots(id), dir TEXT NOT NULL,  -- where it is here ('' = the root)
    state TEXT NOT NULL,                -- 'joined', or 'ignored' (a mark the person chose not to join)
    mark BLOB,                          -- the mark's line, to write back if it is lost
    added_utc TEXT NOT NULL);

CREATE TABLE found_marks (              -- marks the scans saw, neither joined nor ignored; written only when they change
    root_id INTEGER NOT NULL REFERENCES roots(id), dir TEXT NOT NULL,
    sync_id TEXT,                       -- NULL: a .filo with no readable mark (problem says why)
    problem TEXT, found_utc TEXT NOT NULL,
    PRIMARY KEY (root_id, dir));

CREATE TABLE devices (                  -- every device met in a journal: key and name from its line 1
    dev TEXT PRIMARY KEY, key TEXT NOT NULL, name TEXT NOT NULL, created_utc TEXT,
    snoozed_until TEXT);                -- the question whether to retire it waits until then

CREATE TABLE journals (                 -- each device's standing in each journal, and what this device has read of it
    synced_id INTEGER NOT NULL REFERENCES synced_dirs(id), dev TEXT NOT NULL,
    seq INTEGER NOT NULL DEFAULT 0,     -- the last line accepted (0: none yet, as for a device vouched for here)
    byte_offset INTEGER NOT NULL DEFAULT 0,  -- just after it in the file
    problem TEXT,                       -- why reading stopped, if it did (status files are read from .filo/ each run)
    trusted_utc TEXT,                   -- schema 22: trusted in this journal; NULL = its lines are not accepted
    vouched_by TEXT,                    -- the device whose trust line made it trusted here; NULL = at a join or by hand
    untrusted_utc TEXT, untrusted_by TEXT,  -- schema 22: not trusted on purpose (not reported); lines after are refused
    untrusted_seq INTEGER,              -- its last line accepted before the untrust
    retired_utc TEXT, retired_by TEXT,  -- retired in this journal by a device trusted there
    retired_seq INTEGER,                -- its device retired: its lines after this one are refused here
    PRIMARY KEY (synced_id, dev));
-- The upgrade to schema 22 moves devices.trusted_utc, vouched_by, retired_utc and retired_by to every journals row
-- of the device, so a device trusted before is trusted in each journal it was met in, and nothing changes until the
-- person untrusts it somewhere.

CREATE TABLE journal_lines (            -- every line accepted, byte for byte, so a lost journal can be written back
    synced_id INTEGER NOT NULL REFERENCES synced_dirs(id), dev TEXT NOT NULL, seq INTEGER NOT NULL,
    raw BLOB NOT NULL,
    PRIMARY KEY (synced_id, dev, seq));

-- Shared file decisions (schema 16).
CREATE TABLE shared_files (             -- a file's shared ID in a synced directory, and the file it is here
    synced_id INTEGER NOT NULL REFERENCES synced_dirs(id), fid TEXT NOT NULL,
    file_id INTEGER REFERENCES files(id),  -- NULL = not matched here yet
    PRIMARY KEY (synced_id, fid));      -- and unique (synced_id, file_id) where file_id is set
CREATE INDEX ix_shared_files_file ON shared_files(file_id);  -- schema 24

CREATE TABLE decisions (                -- every file decision line, read or written, by what it decides
    synced_id INTEGER NOT NULL REFERENCES synced_dirs(id), dev TEXT NOT NULL, seq INTEGER NOT NULL,
    fid TEXT NOT NULL,
    key TEXT NOT NULL,                  -- 'date', 'retention', or 'tag:' with the tag's key and folded value
    hash TEXT, path TEXT,               -- the file's content and path (relative to the synced directory) then
    value TEXT NOT NULL DEFAULT '',     -- '' = cleared, or a tag removed
    decided_utc TEXT,                   -- the line's time: shown, never used to decide
    current INTEGER NOT NULL DEFAULT 1, -- 0 once a line read replaces it; two current of different values: a conflict
    applied INTEGER NOT NULL DEFAULT 0, -- 1 once applied to the file here, or this device's own
    PRIMARY KEY (synced_id, dev, seq));

CREATE TABLE replaced (                 -- lines named as replaced by a line read before they were read themselves
    synced_id INTEGER NOT NULL REFERENCES synced_dirs(id), dev TEXT NOT NULL, seq INTEGER NOT NULL,
    PRIMARY KEY (synced_id, dev, seq));

CREATE TABLE settings_seen (            -- schema 18: each setting's value this device last wrote or applied; only a
    synced_id INTEGER NOT NULL,         -- value here that differs is a change of its own to write (0: a policy,
    key TEXT NOT NULL, value TEXT NOT NULL,  -- which is global)
    PRIMARY KEY (synced_id, key));

CREATE TABLE dir_cursors (              -- schema 20: how far this device's publishing has got in each synced
    synced_id INTEGER PRIMARY KEY,      -- directory; none: from the register's cursors (meta). A directory that
    reviews INTEGER NOT NULL, tag_changes INTEGER NOT NULL,  -- cannot be written is caught up on its own
    policy_changes INTEGER NOT NULL, events INTEGER NOT NULL);
```

"Present" means a file has a path interval with `valid_to_scan IS NULL`; there is no status column. "New" means
`first_seen_scan` equals the scan. Disposal does not ask when a scan last covered a file: it refuses files flagged
unreadable and re-checks the file itself at the moment of deleting (decided 2026-11-13; an earlier note here also
refused files no recent scan covers, which the re-hash makes unnecessary). Each schema version and its upgrade is in
`internal/store/schema.go` (`migrations`); `history.md` tells what each changed.

Indexes (schema 26, item 53): a table that grows with every file or every scan is indexed for each column it is
looked up by, so no query that runs once per file or per scan reads a whole large table. A store test reads the
query plan (`EXPLAIN QUERY PLAN`) of the register's frequent queries (scan, report, info, export, the dispose
candidates, the sharing of decisions) and fails on a full read of `files`, `paths` or `events` it does not expect.
Small tables (`scans`, `roots`, `duplicate_records`) are not indexed beyond their keys. Indexes are this device's
own: nothing about them is in a journal, and the upgrade to 26 only creates them.

Location history gives snapshots without storing them: the tree at any scan is the set of intervals that cover it.
