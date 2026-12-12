# Filo: history

**The past.** Of three documents, this is the past: `history.md` (how Filo got here), `design.md` (the present:
what it is) and `roadmap.md` (the future: what it is not yet).

How Filo was built: the build log, decisions that were replaced, and the notes that explain how the design got to
where it is. Nothing here describes Filo as it is; that is `design.md`. Work not done yet is in `roadmap.md`.

## Status, as of 2026-11-17

Iteration 1 (scan, register, report) is done: it passes its test-tree criterion, and on 2026-11-11 a real home
directory (5,582 files, about 3.7 GB) scanned completely and rescanned quickly, reporting only real changes. Iteration
2 was reshaped on 2026-11-12 from a review queue into one keep-until date per file (the retention CSV, `filo export
retention` and `filo update`), with root settings stored on the root; it passes its test-tree criterion, and setting
dates on the real home directory is still to be done. A C# prototype exists as a reference spec only; its schema and
reconcile rules were carried over. The second shape of the retention CSV (`file_date`, `retention`, schema version
5) is implemented. Iteration 3 (deletion) was designed on 2026-11-12 and implemented on 2026-11-13 (schema version
6); it passes its test-tree criterion and has not yet been run on real files. Register snapshots (rolling copies of
the database next to it) were added on 2026-11-13. The order of the next work was agreed the same day (section 5).
The duplicates CSV was designed on 2026-11-13/14 and taken ahead of that order (schema version 7); a gap found on
2026-11-14 (a second export shows decided groups blank) led to a redesign on 2026-11-16 (Duplicates: `filo delete
FILE.csv`, no stored decisions to delete, four kinds of keep), built on 2026-11-15/16 in five slices (schema version
8). The terminal output was designed on 2026-11-15 and built first (Terminal output). Named retention policies
(schema version 9) and directory rules (schema version 10) were designed and built on 2026-11-16/17. A security review
raised six issues on GitHub (#13-#18), fixed on 2026-11-19 on branch `security-review` (see "Security review fixes"),
and two more (#21, #22), fixed the same day on branch `security-fix` (see "Security fixes: #21 and #22").
Last updated: 2026-11-19.

## Build log

The iterations and the items of the roadmap as they were built, moved from `design.md` section 5 on 2026-11-17.
Item numbers are the roadmap's. Section numbers and names are those of `design.md` at the time: section 5 was this
list, section 6 the open questions (now in `roadmap.md`), section 7 "Rejected or deferred" (now `design.md`,
Rejected, and the deferred ideas in `roadmap.md`; the deferred revert is roadmap item 27a).

1. **Scan, register, report** (read-only). Done 2026-11-11. Done when: on a generated test tree, every kind of change (rename, move,
   edit, delete, duplicate, symlink, unreadable directory, unreadable file) is reported exactly on rescan
   (`scripts/testtree.sh`, checked by the walk and reconcile tests); a first scan of the real home
   directory completes and shows the size of the backlog; a second scan takes seconds to a couple of minutes.
2. **Lifespan: one keep-until date per file**, set through the retention CSV (reshaped 2026-11-12 from a review
   queue). Done when: on a test tree, an export, edit and update round trip records exactly the dates set, refuses
   with one clear line each a changed file, an impossible or ambiguous date, a stale export and an added row; a
   cleared date asks first; a file past its date is listed by `filo delete`, and once edited needs a new date instead
   (`TestRetentionRoundTrip` in `internal/cli`, plus the store and retention package tests). The second shape of the
   CSV (`file_date`, `retention`, display-only `keep_until`, dates from file names, past dates allowed; schema
   version 5) is done, and the round trip covers periods, `file_date` from names, the display column and clears.
   Still to do: on the real home directory, every file gets a retention or `forever`, a directory at a time (filter
   on `directory`, fill down), through a few directory-sized exports.
3. **Delete.** Done 2026-11-13 on a test tree; not yet run on real files. `filo delete [DIR] [-y]` deletes the candidates after the prompt, with the re-hash check, deleted rows,
   the "freed" line in the report and empty directories removed (see Disposal). Done when: on a test tree, a confirmed
   run deletes exactly the unchanged candidates; a file changed, unreadable, replaced or moved after its retention was
   set is skipped with one clear line each; directories emptied by the run are removed up to the root but not an empty
   directory that was already there or one holding a hidden file; a restored file comes back as a new row with the hint;
   `-y` and no-terminal behave as designed. Checked by `TestDeleteRoundTrip` and `TestDeleteInterruptedAtPrompt` in
   `internal/cli` and the `internal/dispose` tests, and by hand on `scripts/testtree.sh` with a changed and an
   unreadable candidate.
4. **Register snapshots.** Done 2026-11-13 (see Register snapshots): `TestKeep` and the snapshot tests in
   `internal/store`, `TestSnapshots` in `internal/cli`, and by hand with a throwaway database.
5. **Duplicates CSV** (taken ahead of the order below on 2026-11-14; see Duplicates). Done when: on a test tree, an
   export, edit, update and delete round trip deletes exactly the copies marked Y; refuses an all-Y group, a partly
   decided group, a sorted row, a moved or changed copy and a Y with a longer retention than every N; asks before
   recording anything refused or any separate content; marks a content separate and undoes it; and `filo delete`
   skips a group whose kept copy was deleted or changed after the update (`TestDuplicatesRoundTrip` in
   `internal/cli`, plus the store tests).

**Next, in order** (agreed 2026-11-13; revert, the earlier iteration 4, was deferred, see section 7; items 1 and 2
put first on 2026-11-15). Each is an open question below until it is designed.

1. Terminal output (designed 2026-11-15, see Terminal output): `internal/view` and its components, then the commands one
   at a time (`delete`, `update`, `report`, `scan` and `roots`, `export` and help). `internal/view` and `delete` done on
   2026-11-16 (component tests in `internal/view`, golden files `internal/cli/testdata/delete-*.txt`); `update`,
   retention and duplicates CSVs both, done on 2026-11-16 (golden files `testdata/update-*.txt`; every question in
   `delete` and `update` goes through one helper, `askChoice`). `report` done on 2026-11-16 (golden file
   `testdata/report.txt`: every section, an empty one as one line ending in "none" (Roots and Register snapshots say
   "none yet" with what to do; Duplicates says "no groups" when it still lists separate or marked contents); recent
   events as a list with scan and event columns). Done when each command's mocked scenarios have golden tests of the
   plain output, and read as designed by hand in a terminal, a 40-column terminal, piped through `cat` and with
   `NO_COLOR=1`. First, since the duplicates re-plan changes what `update` and `delete` print and can then use the
   components. `scan` done on 2026-11-15 (golden file `testdata/scan.txt`: every kind of change with a kind cut at
   ten, a clean directory scan, a disk mounted inside the root, every root with one unmounted; the progress line in
   `TestProgress`; reviewed 2026-11-15). `roots` done on 2026-11-15 (golden file `testdata/roots.txt`: no roots,
   add with --no-scan and with a mount point, taking in four roots with one now skipped, the list, set covering more,
   unchanged and skipping more; `TestRootsAddInterrupted` for Ctrl-C in the first scan; the report's Roots section
   now shows each root's settings, from the same renderer). `export` done on 2026-11-15 (golden file
   `testdata/export.txt`: a retention export with a file_date read from a name, nothing to export, a duplicates
   export with a path that needs quoting, `--separate` with nothing marked; see Terminal output, Export). Help and
   errors done on 2026-11-15 (golden files `testdata/help*.txt`, one per page, wrapped at 80 columns; usage errors
   one line with their help in `TestUsageAndHelp`; `TestErrorLine`; `TestOutputGoesThroughTheRenderer`). Nothing
   prints outside the components now, and `safeText` is retired: the terminal output is done.
2. Duplicates redesign (2026-11-16, see Duplicates). Done on 2026-11-16: `filo delete FILE.csv` carries out a duplicates CSV with no
   stored decisions to delete; the `action` column (`delete`, `keep`, `always`); records and always; `filo
   duplicates` with excluded directories; schema version 8. Done when every scenario in its table has a test, and the
   README explains the four kinds of keep and the rules. After item 1, so its output uses the components.
   Planned on 2026-11-15, in five slices, each with its scenario tests written first, from the table: (1) the
   register, schema 8 (the tables, the new group definition, the report's "Not counted" line; the first design's
   marks, `filo update` on a duplicates CSV, the marked copies in `filo delete` and `--separate` go in the same slice,
   since their tables go; F2, the upgrade); (2) the CSV (`action` column, `keep` filled in for records, reading the
   words, the group rules, the structure checks and refusing an older or a retention CSV; C2, C3, C5, F3); (3)
   `filo delete FILE.csv` (the check against the disk, the retention rule, the kept-copy check at the moment of
   deleting through `dispose`, recording records and always, the output as mocked; A, B, D, E, C1, C4); (4)
   `filo duplicates` list, `exclude` and `include` (mockup to agree first); (5) README, help and status. Between
   slices 1 and 3 duplicates cannot be deleted at all (accepted: the real-data run waits for the redesign anyway);
   slices 1 to 4 stay on one branch, so `main` never sits in that gap nor points at a `filo duplicates` not yet
   built (changed from 1 to 3 after the review of slice 1: its messages name `filo delete FILE` and `filo
   duplicates`, true only once those slices land). The branch's build is not run on the real register before slice
   3: the upgrade's warning is shown once, and its advice (export again to decide) can only be followed from then. Slice 1 done on 2026-11-15
   (`TestDuplicateGroups` for the group definition, F2 and F3; `TestMigrateFromV7` and `TestMigrateFromV7Quiet` for
   the upgrade; `TestNotCounted`, `TestAbsorbMovesExclusions`; `TestUpdateRefusesDuplicatesCSV`; and by hand: a
   register made by the release before, with a mark and a separate content, upgraded by this build, the warning
   once, nothing deleted). The tests of the first design's flow went with it; their scenarios return in slices 2
   and 3, the bind-mounted copy in the check at the moment of deleting among them. Reviewed the same day: a copy is a record if any of
   its paths is (hard links held as two file rows, and bind-mounted paths merged by the export, which then decides
   again which contents are groups), and "not counted" counts only what would otherwise be a group. Slice 2 done on
   2026-11-15: `duplicates.ReadCSV` refuses a CSV of the first design, a retention CSV and one without an action
   column; `duplicates.Plan` applies the group rules and the structure checks to the rows, against the groups the
   register recorded for each export (`store.ExportedGroups`), and notes each group's exported copies with no row in
   the CSV for slice 3's check against the disk (C1). Tests: `TestParseAction`, `TestPlanGroupRules` (every row of
   the rules table, C3), `TestPlanStructure` (C2, C5, C1), `TestWriteCSV` (F3), `TestReadCSVRefusesOtherCSVs`, and
   `TestDuplicatesCSVRoundTrip` from export to plan; the export's words as agreed (Duplicates, Output). A CSV may
   hold groups of several exports, each row checked against its own (agreed 2026-11-15); and it may be partial: groups
   deleted from it are not planned and blank ones are left alone, so a CSV can be worked through and run several
   times.
   Slice 2 reviewed on 2026-11-16: a row listed twice now refuses every group it is listed in and its exported
   group whichever row comes first (before, with the original first, its group was still decided: sorting changed
   the outcome); both orders are in `TestPlanStructure`. And a file given different actions in two exports in one CSV now refuses
   both groups (B3 in `TestPlanStructure`).
   Slice 3 done on 2026-11-16: `filo delete FILE.csv` (`internal/cli/dupdelete.go`; a regular file as the argument
   is a duplicates CSV, a directory is DIR as before), with `store.ExportedCopies` (each exported copy and its state
   in the register now), `store.RecordSet` and `store.AddAlways`, and `fsid.Links` for the hard-link rule. A run
   exits 1 when the CSV refuses a group (as `filo update` does for a refused row), 0 when groups are only skipped.
   Tests: `TestDuplicatesDeleteRunTwice` (A1, A2), `TestDuplicatesDeleteSeveralCSVs` (B1-B3),
   `TestDuplicatesDeleteEditedCSV` (C1 both ways, C4), `TestDuplicatesDeleteChangedFiles` (D1-D4, an unreadable
   copy kept and an unreadable directory), `TestDuplicatesDeleteInsideARun` (E1-E4), `TestDuplicatesDeleteSameFile`
   (a bind mount after the export, a hard link), `TestDuplicatesDeleteAsking`, and the golden files
   `testdata/delete-duplicates-{yes,again,select}.txt`; checked by hand on a throwaway tree, run twice. Reviewed
   the same day, all nine findings fixed (`TestDuplicatesDeleteReviewFindings`, and a hard link made during the
   check in `dispose`'s `TestDeleteDuplicate`): one group in two overlapping exports with the same actions is
   carried out once (the later says "the same as group N of export M"); a refused group exits 1 also when nothing is
   done; records asked for with one copy to keep left say "nothing to record"; the hard-link rule is checked again
   at the last look (`dispose.OnlyLink`; where links cannot be counted, nothing is deleted); an argument that is not
   a directory is a CSV, so a mistyped name fails as "open FILE"; readability and hard links are checked only for a
   group with something to delete, and one readable copy to keep is enough; groups are matched in one pass; the
   "moved since the export (now X)" path is the first by root and path. The help for `filo delete` still names DIR only (slice 5).
   Slice 4 done on 2026-11-16: `filo duplicates`, `exclude DIR` and `include PATH` (`internal/cli/dupcmd.go`,
   `internal/store/notcounted.go`), as in the mockups under Duplicates, Output. The list shows the contents always
   and the sets of records with two or more copies present, as the report's "not counted" line counts them (a set
   or a content with one copy left keeps nothing out, so it is not listed; it stays stored). `include` on a file
   that is both a record and always undoes the record and says the content is still always; a file not in the
   register is an error ("run filo scan"); a directory that is not excluded but has exclusions under it says so.
   Exclusions are matched by exact path prefix (never as LIKE patterns). Tests: `TestDuplicatesList`,
   `TestDuplicatesExclude`, `TestDuplicatesInclude`, `TestDuplicatesUsage`, and the golden file
   `testdata/duplicates.txt`. Reviewed the same day; nine of ten findings fixed (`TestDuplicatesReviewFindings`):
   `include` finds a PATH no longer on disk by its path alone (`store.Locate`), so the exclusion of a directory since
   deleted or unmounted can still be removed, and a record whose directory went still included; the list counts as the
   report does (a content always is listed as always only; a set with a new copy is a group again, so not listed,
   though `include` still removes it); `include` sees a file's copy as the list does (a hard link of a record is a
   record; copies counted the same way, excluded ones left out); `filo duplicates` has its help page
   (`testdata/help-duplicates.txt`); the "dir or under it" test is one SQL fragment (`atOrUnder`); `store.AbsPath`;
   "1 file … counts". Not changed: `exclude` and `include` count the groups before and after (the design's sanity
   check), and the list counts each exclusion on its own (they are few).
   Slice 5 done on 2026-11-16: the README's Duplicates section (the rule, the four kinds of keep, the group rules,
   retentions across copies, the list and its checks, `filo duplicates`), its status, commands, exit codes and
   roadmap; the help overview lists `delete FILE` and `duplicates`, `filo delete`'s page covers a duplicates CSV
   (golden files `help.txt`, `help-delete.txt`, `help-export.txt`). The redesign is done: every scenario in its
   table has a test (A-F: slices 1-3; the plan's C2, C3, C5 in `internal/duplicates`). Still to do: run it on the
   real register (back up first; the upgrade to schema 8 warns once), then merge the branch.
3. Named retention policies (designed 2026-11-16, see Lifespan, Named retention policies), on branch
   `retention-policies`, in four slices, each with its scenario tests written first: (1) the register and store,
   schema 9 (the tables, policies worked out into `keep_until`, the status *needs a file_date*, `policy_changes`;
   G1, B3, F1, E2's status); (2) the retention CSV (policy names in the cell, `filo update`'s create question, the
   refusals, the export; A1-A3, B1, B2, B4, B5, E3); (3) `filo policies` (list, add, set, move, remove, show and
   their questions; A4, C1-C4, D1, D2, E1, E2); (4) the report's line and count, the README (with the date rule),
   the help. Done when every scenario has a test.
   Slice 1 done on 2026-11-16 (`internal/store/policies.go`, schema 9): `PolicyName`, `AddPolicy`, `Policies`,
   `Policy`, `PreviewPolicy` and `SetPolicy`, `PreviewMove` and `MovePolicy`, `RemovePolicy`, `PolicyFiles`; a file
   on a policy reads with the policy's name as its retention (`FileItem.Policy`, `PolicyValue`), also in the
   duplicates CSV; the status *needs a file_date*; `SetRetention` (filo delete's prompt) takes a file off its policy.
   `RemovePolicy` gives the deleted and missing files still on the policy its value as a retention of their own, so a
   missing file that comes back keeps its keep_until. `files.policy_id` is not declared a foreign key (ALTER TABLE
   cannot drop such a column, which the upgrade tests need); the store keeps it pointing at a policy. Tests:
   `TestPolicyName`, `TestAddPolicy` (A4), `TestPolicyKeepUntil` (B3, F1, E2's status), `TestSetPolicy` (C1-C4 in the
   store), `TestMoveAndRemovePolicy` (D1, D2), `TestSetRetentionLeavesThePolicy` (B4 in the store),
   `TestMigrateFromV8` (G1); by hand, a register made by the `main` build upgraded by this one (schema 9, the
   pre-upgrade snapshot). Reviewed the same day; nine of ten findings fixed (`TestPolicyReviewFindings`,
   `TestDuplicatesDeleteNeedsFileDate`), the tenth (a policy file's name in the CSV is refused by `filo update`) is
   slice 2's: `filo update` setting a retention of its own takes a file off its policy too; `SetPolicy` and
   `MovePolicy` count present files (as the previews do) and the history counts the dates changed; removing a period
   policy gives a missing file with no file_date no retention, rather than a period with nothing to count from;
   policies are read inside the transaction that changes them; a `Filter.PolicyID` replaces loading every file; one
   SQL spelling of a file's retention (`retentionColumns`), so the duplicates code sees the policy's value; policy
   names are checked in ASCII before lowering (no Kelvin sign as k); the preview leaves the status out. **In the
   duplicates rules** (agreed 2026-11-16): a copy to delete that needs a file_date refuses its group ("needs a
   file_date first"), since its retention's end is not known.
   Slice 2 done on 2026-11-16: a policy name in the retention CSV (`retention.ParseRetention` returns it in lower
   case; `store.IsPolicyRef` tells it from a period, a date and `forever`); `store.UpdateRetentionWith` puts the file
   on the policy and works keep_until out from its value, lists the new policies (`NewPolicy`) and creates them only
   if `ConfirmPolicies` says yes (declined, or no terminal: those rows are left alone; a dry run lists them); a row
   naming a period policy with no file_date is refused, which also refuses clearing the file_date (E3); the stored
   retention is read as the policy's name, so an export of a policy file updates untouched (the review's tenth
   finding). `filo update` shows the "New policies" block and asks `Create 2 policies? [y/N]` before the clears.
   `filo delete`'s new-retention prompt takes a policy name too: an existing policy puts the file on it, an unknown
   one is refused there ("no such policy"), since that prompt does not create one; `KeepUntil` refuses a name, as a
   safety net. Every policy name is a valid cell now, so a lone `y` or `indefinitely` would be a new policy: the
   question catches them. Tests: `TestParseRetention`, `TestUpdateRetentionPolicies` (A1, A2, B1, B2, B4, B5, E3),
   `TestSetRetentionPolicy`, `TestUpdatePolicies` (golden `testdata/update-policies.txt`). Reviewed the same day,
   all ten findings fixed: a file_date suggested from the name is kept for a policy whose value is a period (the rule
   looked at the name, so such rows could never apply); `filo update` counts the files put on a policy with no value
   apart ("they need a retention until it has one"); filo delete's prompt says when a policy has no value yet, shows
   policy names in its refusal, and treats only "no such policy" and "needs a file_date" (`NeedsFileDateError`) as
   refusals, any other error ending the command; an update looks each policy up once (`policyCache`) and keeps its
   ID for the write; `policyJoin` with `retentionColumns` is the one spelling, used by `filo update`'s check too.
   **In the duplicates rules** (agreed 2026-11-16): a copy to delete on a policy with no value yet refuses its group
   too ("its policy payslip has no value yet"). Tests: new cases in `TestUpdatePolicies`, `TestDeletePromptPolicies`,
   `TestDuplicatesDeleteNeedsFileDate`.
   Slice 3 done on 2026-11-16: `filo policies` (`internal/cli/policies.go`), as mocked: the list (a `view.Table`:
   name, value, "from each file's file_date" for a period, files, and a `!` note: needs a retention, passed, N without
   a file_date; the heading counts those needing attention), `add`, `set` (a change with nothing to ask about is one
   `Done` line; shortening that puts files past their date, or a period leaving files without a file_date, shows them
   and asks; `-y`; no terminal changes nothing), `move` (asks for a rename too: `Rename bils to bilz (1 file)?`; a
   merge shows what it would do to dates and ends `Next: filo policies remove OLD`), `remove` (refused in one line
   while in use), `show` (files needing a file_date first, with the `Next:` to fix them). A passed date policy with
   files is flagged too ("its files are past their retention"). The help page `filo help policies`; the overview
   waits for slice 4. Tests: `TestPoliciesAdd` (A4), `TestPoliciesList` (E1, E2's flag), `TestPoliciesSet`
   (C1-C4), `TestPoliciesMoveRemove` (D1, D2), `TestPoliciesShow`, `TestPoliciesUsage`, golden
   `testdata/policies.txt` and `help-policies.txt`. Reviewed the same day: seven of eight findings fixed
   (`TestPoliciesReviewFindings`); the eighth (hard links counted twice) does not apply, since a hard link is a file
   row of its own. A move onto the same policy (`bills` to `BILLS`) is refused; a question after a cut list offers
   `l` (`askYesNo`, now also behind `filo update`'s two questions; `confirmChange` for the policies ones); a merge
   into a policy with no value lists the files that would lose their keep_until (`PolicyPreview.LoseDate`) and
   asks; one wording for a policy with no value ("no value"); the list works out today once.
   Slice 4 done on 2026-11-16: the report's Retention section names the policies whose files need a file_date (`! 1
   file needs a file_date: its policy counts from it (bills, 7y)`; the status reads "no file_date for their policy"
   in the needs-a-retention count) and ends with `N policies, M need attention (filo policies)` when there are any
   (`report.PolicyAttention`, shared with `filo policies`); the help overview lists the policies commands, `filo
   delete`'s page states the date rule, the export page names policy names; the README has a "Retention policies"
   section and the date rule. Test: `TestReportPolicies`; goldens `help.txt`, `help-delete.txt`, `help-export.txt`.
   Reviewed the same day (the whole branch), all nine findings fixed (`TestOldCSVAfterMove`,
   `TestReportPoliciesReviewFindings`): a `move` or rename records a history row per file (`reviews`, batch
   `policies`), so a row of a CSV exported before it and edited since is refused ("changed after export"), and an
   old CSV never puts a file back on the old name; the report's policies line shows with no files too, marked `!`
   when a policy needs attention, and names the policies of exactly the files it counts as needing a file_date; a
   `set` question names both what it puts past and what it leaves without a file_date. **Named retention policies are
   done**: every scenario in the table has a test. Next: merge; then directory rules (item 4).
4. Directory rules: a policy for the files under a directory, applied by every scan (designed 2026-11-16, see
   Lifespan, Directory rules; schema 10). Four slices on branch `directory-rules`, one PR when all four are done, so
   it brings a complete feature. Scenario tests first in each slice.
   1. *Register and matching*: schema 10; matching in a new package `internal/rules` (globs on the name in any case,
      letter count, nearest directory first, ties reported); the store adds, changes, removes, moves and copies rules
      and dates files by them; rules get a root's prefix when a root is added above it; `filo policies` remove and move
      take rules into account. Nothing calls the rules yet. Scenarios C1-C3, D3, G1, F3. Done on 2026-11-16:
      `internal/rules` (`Pattern`, `Letters`, `Match`, `Resolve`, `Compare`; a `[` or `\` in a pattern is itself (a `\`
      refused since 2026-11-17, and `Letters` is now `Length`, see after slice 3), and `**` is `*`); schema 10
      (`TestMigrateFromV9`); `store.AddRule`, `SetRule`, `RemoveRule`, `Rules`, `MoveRules`
      (move and copy), each of the three that apply rules with a preview that runs the same work in a transaction it
      rolls back (`PreviewAddRule`, `PreviewMoveRules`); dating in `store/ruledate.go`. Tests: `TestResolve`,
      `TestCompare`, `TestMatch`, `TestAddRule`, `TestSetAndRemoveRule`, `TestMoveRules`, `TestPoliciesAndRules`,
      `TestRuleDating`, `TestRuleTies`, and the absorb test (F3). Reviewed the same day, nine of ten findings fixed (one
      of them, hard links, undone the same day: it took a hard link for one file with two paths, while Filo keeps each
      link as a file of its own; the person chose each link dated by its own directory's rule, C4); files under a
      directory the latest scan covering it could not read left alone by `add`, `move` and `copy` too
      (`TestRuleDatingUnreadDirs`); a rule's directory checked for the register's form and its root for being
      registered; a move up allowed; `*?` stored as `?*`; a root's rules indexed once, and `add` reading only its
      directory. The tenth (the duplicate check before the insert repeats the unique constraint) kept: it gives the
      one-line error, with the same key. Slice 2 must refuse `add`, `move` and `copy` in a root that cannot be reached
      (not mounted), which the store cannot see.
   2. *`filo rules`*: the list (`[DIR]`, the order tried, counts, flags), `add` (a policy created if needed,
      `--dry-run`), `set`, `remove`, as mocked (agreed 2026-11-16), and the help page; refused in a root that cannot be
      reached. Scenarios A, B4, D, F1.
      Done on 2026-11-16: `internal/cli/rules.go`, `view.Groups` (a table of rows under directory names),
      `store.RuleTies` (the list's "Not applied"); the help page `filo help rules`. `set` and `remove` say the files
      "keep the policy it set", not the rule's old policy by name: a rule set more than once may have dated
      them with different ones. `add`'s line ends with the root, as every heading does. Tests: `TestRulesGolden`
      (`testdata/rules.txt`), `TestRulesAdd`, `TestRulesSetRemove`, `TestRulesListScope`. Not tested: refusing a
      root that is not mounted (it is `store.Resolve`'s, and needs a real mount).
   3. *Applied by every scan*: the scan's sections on what it set and did not (as mocked, agreed 2026-11-16); `filo
      report` counts the files with a policy set by rules, lists the ties and suggests `filo rules add`. Scenarios B,
      C2, F2.
      Done on 2026-11-16: `store.ApplyScanRules` applies the rules in the scan's transaction, after its changes, to
      every file in its scope with no retention, stamped with the scan (`ApplyScan` does the same, returning the scan
      ID only); `reconcile.Summary.Rules`; the scan's count lines, "Policies set by rules" (`view.HeadedTable`) and
      the ties; the report's count, ties and next step; a retention set by hand (CSV, `filo delete`, a removed
      policy's value) takes a file off its rule (`files.rule_id` cleared, the mark kept); `FileItem.RuleID`. In the
      report the tie line comes after "Where most need one", which stays right under the line it explains. Tests:
      `TestScanAppliesRules`, `TestRetentionByHandLeavesTheRule`, `TestScanSummaryRules`, `TestHeadedTable`,
      `TestScanRulesGolden` (`testdata/scan-rules.txt`), `TestReportRules`.
      Reviewed the same day, six of eight findings fixed: `filo update` (and a retention given at `filo delete`)
      keeps a file on its rule while its policy stays the rule's, so filling in a `file_date` does not take it off;
      applying the rules reads only the files with no retention (`Filter.Ruleless`) before classifying, so a scan
      holds the write lock for those only; one tie wording for scan and report (`report.TieWhy`); the report's tie
      rows name the rules' directory; a scan whose only finding is a tie gets a next step. Kept: `ApplyScan` beside
      `ApplyScanRules` (both apply the rules; the tests want the scan ID only), and the headed table's trailing
      padding (`write` already drops it).
      Changed after the PR review of slices 1-3 (2026-11-17): a `?` counts toward a pattern's length (only `*` does
      not), and a `\` in a pattern is refused as a `/` is; each refusal of a pattern names the check that failed.
   4. *`move` and `copy`*, then the README (a "Directory rules" section, quoting patterns) and the help overview.
      Scenarios E.
      Done on 2026-11-17: `filo rules move OLD NEW` and `copy OLD NEW` with `--dry-run` (`store.MoveRules`,
      `PreviewMoveRules` from slice 1), said as agreed: `Done   moved 2 rules from bank to banking · policy set on 1
      file`, a dry run as `add`'s (`would move`, the files, "nothing was changed"). OLD may be gone from disk (found
      by its path, `store.Locate`: the rename that calls for a move); NEW must be on disk in a root that can be
      reached. With two roots both directories are named in full. A refusal because NEW or a directory below it has
      rules lists them under their directories before the error line. The help page and the overview list both;
      the README has a "Directory rules" section. Tests: `TestRulesMoveCopy` (E1-E3, a dry run, another root, the
      arguments), `TestRulesMoveGolden` (`testdata/rules-move.txt`). **Directory rules are done**: every scenario in
      the table has a test. Next: the PR, then removing empty directories (item 13).
11. Replacing an existing `-o` file after asking (decided 2026-11-16, see Lifespan). Done on 2026-11-16:
    `TestExportReplace` (no terminal, no, Enter, yes, a directory, a symlink, a device, `-y`) and
    `TestWriteExportReplace` (a failed write and a file changed after asking leave the old file as it was).
12. Every export scans first, `--no-scan` to skip it (decided 2026-11-16 for `export duplicates`, widened the same
    day to `export retention`; see Lifespan, "A scan first"). Done on 2026-11-16: `TestExportScansFirst` (a file
    saved since the last scan, DIR only, every root for duplicates, `--no-scan` and its line, a failed root, Ctrl-C)
    and the golden file `testdata/export.txt`.

## Duplicates: how the redesign was built

**Built** (on branch `duplicates-redesign`, in five slices, see section 5). Slice 1, the register: schema 8, the
group definition below, the report's "not counted" line; the first design's `filo update` of a duplicates CSV, its
marks in `filo delete` and `--separate` are gone. Slice 2, the CSV: the `action` column, `keep` filled in
for records, and reading it into a plan per group (`duplicates.Plan`). Slice 3: `filo delete FILE.csv` carries a
duplicates CSV out. Slice 4: `filo duplicates`, `exclude` and `include`. Slice 5: the README and the help. See "The first design, and why it changed" at the end
of this section.

## Duplicates: the first design, and why it changed

**The first design, and why it changed** (2026-11-13/14, built; redesigned 2026-11-16). `filo update` recorded each
  group's Y/N decisions as marks in the register (two or more N marked the content separate, everywhere), and
  `filo delete` deleted the marked copies later, alongside retention candidates. A second export then showed decided
  groups blank, though the marks were stored. A fix that filled the cells in from the register (branch
  `fix-duplicates-includes-copy-decision`, kept at a4ffe5f) went through six code review rounds, each finding new
  cases, and was abandoned on 2026-11-15: the same decision lived in three places (the register, the CSV and the
  disk), each able to change on its own. Designing from the flow and its scenarios instead led to keeping no
  decisions to delete at all, and to splitting "separate" into records (these copies) and always (the content), since
  insurance terms kept as two records should not make every future copy of them acceptable.

## Schema versions

`ctime_ns` and `unreadable_since_scan` are schema version 2,
the first migration (two `ALTER TABLE ... ADD COLUMN`s; existing rows start with ctime 0, so the first scan after the
upgrade rehashes nothing extra and records each file's ctime quietly). Version 3 adds the review columns on `files`
(all NULL for existing rows, so every file starts undated) and the four review tables. Version 4 (2026-11-12) merges
`review_date` and `retain_until` into `keep_until`, taking the later of the two so nothing is kept for less time; a
recorded `delete` becomes `keep_until` = the day it was decided, so the file is a deletion candidate; the same in
`reviews`; `export_rows` loses `reason` and gains `keep_until`; `import` batches are renamed `update`; roots gain
their settings (defaults for existing roots: hidden skipped, no extra ignores). Columns are dropped with `ALTER TABLE
... DROP COLUMN`. Version 5 (2026-11-12) adds `file_date` and `retention` to `files`, `export_rows` and
`reviews`; each existing `keep_until` becomes the retention it was (its date, or `forever`). Version 6 (2026-11-13)
adds `files.deleted_utc` (the deleted rows are the history of deleted files) and `scans.kind` (existing scans are
`scan`); see Disposal. Version 7 (2026-11-14) adds `exports.kind` (existing exports are `retention`),
`export_rows.dup_group` and `path_id`, and the three duplicates tables; see Duplicates.
Version 8 (2026-11-15) is the duplicates redesign: it drops `duplicate_marks`, `duplicate_reviews` and
`separate_hashes` (each separate content becomes always, in `always_hashes`), deletes the review batches only they
used, and adds `duplicate_records` and `excluded_dirs`; the run that upgrades warns once about decisions not carried
out. Version 9 (2026-11-16) adds `files.policy_id` and the tables `policies` and `policy_changes`. Version 10
(2026-11-16) adds `files.rule_id`, `files.rule_dated_utc` and the table `rules`.

## Duplicates: showing the decisions recorded

An open question raised 2026-11-14 and resolved 2026-11-16 by the duplicates redesign: nothing waits in the register
to be shown (see "the first design, and why it changed" above). Points the abandoned branch
(`fix-duplicates-includes-copy-decision`, a4ffe5f) found that the redesign's build had to keep in mind: records are
matched by hash, so a file restored to the content it was kept on would rejoin its set; a copy with hard links is one
copy, named by its first path; `created_utc` strings do not sort as times (order by ids); the same content in two
groups of one CSV (rows pasted from two exports) must not give contradictory actions.

## Security review fixes

A security review of the code raised six issues on GitHub (#13-#18). They were fixed on 2026-11-19 on branch
`security-review`, one commit per issue, no schema change; the design is in `design.md` (Register, Retention CSV,
Scan, Disposal), each part naming its issue.

- **#15, the database path** (`a9ba70f`): the database's directory is resolved before the lock is taken; the database
  and its WAL, SHM and journal files must be regular files owned by the user, not symlinks (modernc's SQLite has no
  way to open with `SQLITE_OPEN_NOFOLLOW`, so the check is an `lstat` just before the open). Tests:
  `TestDBFilesChecked`, `TestDBDirSymlinkResolved`. Untested: the refusal of a file owned by another user (a test
  cannot make one).
- **#18, a bounded CSV reader** (`0a1ed61`): `sheet.ReadAll` (at most 256 MB read) and limits checked before any row is
  parsed: 1,048,576 rows and 16,384 fields (a spreadsheet's maximum), 1 MB a row. Tests: `TestReadAllLimit`,
  `TestLimits`, `TestReadCSVLimits` (retention and duplicates).
- **#16, the CSV read once** (`4927312`): `sheet.ReadFile` (refused from its size) and `ParseCSV` in both parsers, in
  place of `os.ReadFile` and a second copy in `ReadCSV`. Tests: `TestReadFile`, `TestCSVTooLarge` (update and
  delete).
- **#14, the walk** (`d5b6d6e`): the issue said `statID` follows symlinks; it is an `lstat`, and the directory was
  followed by `os.ReadDir`. The walk now opens each directory through the one above it (`os.Root`) and checks it is
  the one `lstat` saw; a scan's hash jobs carry their root (`hasher.Job.Root`, `OpenIn`). Error messages keep the
  absolute path (`open /…`, not `openat rel`). Tests: `TestDirSwappedForSymlink` (the regression test the issue
  asked for, through a `beforeOpen` hook), `TestJobInRoot`.
- **#13, deletion** (`6b98d95`): the file's directory is opened from the root down and every check and the removal go
  through it. On Linux the removal is `unlinkat` by a raw syscall, since the standard `syscall` package has it only
  without flags (`golang.org/x/sys/unix` would be cleaner, but it would be a new direct dependency); other Unix
  systems use `os.Root.Remove` after an `lstat` (untested). Tests: `TestDeleteDirSwappedBeforeUnlink` (the old code
  was shown to delete the file outside the root), `TestPruneDirSwapped`.
- **#17, Go 1.27.4** (`bd5a6dc`): `go.mod`, the container image and the README. With `GOTOOLCHAIN=local` the 1.27.3
  container refuses the new `go.mod`, so the container must be rebuilt; the checks from this commit on were run with
  the 1.27.4 toolchain downloaded into the module cache.

**Review** (`code-review`, level medium, over the six commits): nine findings, seven fixed in three commits.

- Sheet (`44139af`): the limit check flipped its quoted state on every quote, so after a bare quote (`12" ruler`) it
  stopped counting rows and named the wrong error; it now follows csv's quote rules and leaves a quote csv refuses to
  csv. Tests: new cases in `TestLimits`.
- Walk and hash (`b317e7b`): a directory gone between its `lstat` and its opening was taken to be gone, so its files
  could be marked missing (now skipped as changed); a root or scope that cannot be opened stopped the walk (a failed
  listing again, as before); hashing opens each file's directory once per worker run of files, then the file by its
  bare name, instead of two whole-path lookups; `OpenIn`'s comment overclaimed (a directory swapped for a symlink
  staying inside the root is followed). Tests: a dangling-symlink case in `TestDirSwappedForSymlink`,
  `TestScopeCannotBeOpened`.
- Dispose (`a108ac7`): a directory moved out of the root while the file was hashed, with a new one made in its place,
  left the open directory outside the root and the file was unlinked there; the last look now checks that every
  directory from the root down is still the one opened (`heldDir.stillAt`), and the pruning does too. The duplicate
  guard's hard-link count was taken before the kept copy's look; it is live again. Tests:
  `TestDeleteDirMovedOutOfRoot`, `TestDeleteDuplicateLinkAfterKeptLook` (an `afterKeptLook` hook). Both tests, and
  the walk's dangling-symlink case, were checked to fail on the code before the fix.
- Not changed: a directory that can be entered but not read (mode 711) now makes `filo delete` refuse the files under
  it and flag them unreadable, where it used to delete them; nothing is deleted, and a scan cannot list such a
  directory either. And the go 1.27.4 requirement in the old container, which is #17's purpose.

## Security fixes: #21 and #22

Two more issues from the security review, fixed on 2026-11-19 on branch `security-fix`, no schema change; the design
is in `design.md` (Register, Scan, Disposal, Accepted risks).

- **#22, the database directory** (`a78b4e6`): the issue asked for a descriptor-based open; modernc's SQLite opens the
  database and its companion files by path, so the gap between the check and the open is closed by refusing a
  database directory not owned by the user or writable by the group or others, before the lock is taken. `--db
  /tmp/f.db` is refused, so the dev examples (CLAUDE.md, README, `testtree.sh`) moved to `T=$(mktemp -d)`. Test:
  `TestDBDirOthersCanWriteRefused`.
- **#21, the file swapped before the unlink** (`4aad35c`, `ce24731`): discussed first. Anyone who can swap the entry
  can already delete it, so the case that matters is an editor or Syncthing renaming a new version into place in that
  instant, which Filo would delete unseen. Rejected: renaming the file in place (`notes.txt.RANDOM`; the new name is
  still in a directory others can write to) and `chmod 0700` on the file (a file's mode does not protect its name).
  Built: the file is moved into a private directory next to it (`/tmp` would be another filesystem), checked there,
  unlinked, and the empty directory removed (no recursive delete); on a mismatch it is moved back with
  `renameat2(RENAME_NOREPLACE)`, a raw syscall with its number per architecture taken from `golang.org/x/sys` (not
  added as a dependency). Putting it back rather than leaving it hidden: Syncthing would delete a hidden file
  everywhere. A scan reports a leftover `.filo-delete-*` directory and never walks it. Tests:
  `TestDeleteFileSwappedBeforeUnlink` (the issue's regression test, through `beforeUnlink`; checked to fail on the
  old plain unlink), `TestPrivateDirSwapped`, `TestDeletingDirReported`.

**Review** (`code-review`, level medium, over the three commits): five findings, four fixed in one commit.

- Dispose (`3ceda4d`): a full disk or used-up quota made every delete fail (the private directory could not be made),
  and so did filesystems without Unix modes (the 0700 directory came out 0755 or 0777); the directory now needs only
  to be the user's and not writable by others, and where none can be had the file is unlinked at its name as before
  #21. A private directory refused that way was left behind (now removed); a file checked that could not be unlinked
  in the private directory stayed hidden (now put back). The Linux-only tests did not build on other platforms (now
  in `dispose_linux_test.go`). Tests: `TestNoPrivateDir`, `TestUnlinkInPrivateFails`.
- Not changed: a group-writable database directory is refused even when its group is the user's own private group
  (Debian and Ubuntu with umask 002); telling that apart needs the group's members, which Go's standard library does
  not give, and the error says `chmod go-w`.
- Untested: everything on platforms other than Linux on amd64, and a real FAT or network filesystem (simulated by
  changing the directory's mode).

## Showing and setting a file's details: how item 37 was built

Designed with the person on 2026-11-20 (roadmap item 37, with the mockups of every output agreed first), built on
branch `item-37` on 2026-11-21 in six slices, one PR, each slice reviewed once (`code-review`, medium).

1. *`filo show FILE`* (`store.ShowFile`; `view.Subject`, `Part`, `Fields`; `internal/show`; `internal/cli/show.go`).
   Review: five findings, four fixed: a file in a directory filo cannot read is shown from the register, the path
   line saying why (it was an error); a symlink compared as a scan compares it (target and broken state, not ctime:
   `walk.Broken`, shared with the walk); "unchanged" adds "the next scan reads it again" for a file with no hash or
   flagged unreadable; a missing file found through a symlinked way into its root, as one on disk is. The fifth (the
   view commit before the internal package that renders through it) changed CLAUDE.md instead: the view may come
   first when a package renders through it.
2. *`filo show DIR [-r]`* (`store.ShowDir`, `HasFilesUnder`; `view.List`, `Block`; `show.Dir`). Review: seven
   findings, six fixed: a directory on disk the register holds nothing under is an error, as a file is (it showed as
   empty); a directory whose files all moved out is not one with something to show; the files grouped once, not
   gone through per directory (a large root with -r would have taken minutes); a rule on a directory with no file
   yet gets its block under -r; rule ties shown under the rules; the help says which flags are for files and which
   for directories. Kept: a path that is a symlink to a directory is the symlink, an entry of its own.
3. *`filo set`, file date and retention* (`store.SetFiles`; `view.Over`; `internal/cli/set.go`). Review: seven
   findings, five fixed: a moved file's old path no longer sets it ("not at this path any more"); only a path outside
   every root is a refusal, other lookup errors are errors; the clear question counts only the retentions cleared; no
   empty table in a dry run with nothing to change; `filo show` of a missing or deleted file no longer points to
   `filo set`; a path given twice counts once. Kept: the question asked inside the transaction (`filo update` does the
   same). Then the person decided that a policy not there yet is created with no value, without asking, and said so
   (it was refused).
4. *`filo set --duplicates`*. Review: eight findings, all fixed, five of them one cause: the decision was read from
   the named files' own rows, when it belongs to the content as a whole. Rebuilt on that: it was always, or records if
   any copy is one (hard links one copy), or counted; always and counted replace the content's sets of records, and
   ask; records leaves exactly one set, the copies named, so no set of one is left. Also one refusal per file, no
   empty review batch, and the Unchanged heading naming both kinds of flag.
5. *`filo get`* (`show.Fields`, `File.Value`; `view.Line`, `Pairs`, `Record`; `internal/cli/get.go`). Review: nine
   findings, eight fixed: `--duplicates` the content's decision, empty with no content to decide on; `--modified`
   empty when not known; a path's trailing space as `\x20`; with -0 only the path raw. Then the person removed `-0`
   (its rows were no list of names for `xargs -0`, and it was the one name written unescaped): everything `get`
   prints is escaped; NUL-separated names wait for `filo files -0` (item 19).
6. *README and help*: a section "One file at a time", the commands table, `filo set`'s options, the exit codes.
   Review: five findings, all fixed (the exit codes, the get layouts, the item's section in design.md written as
   "as built" notes rather than slices).

Tests: store `TestShowFile`, `TestShowFileRule`, `TestShowDir`, `TestShowDirTies`, `TestSetFiles`,
`TestSetReplacesARulesPolicy`, `TestSetDuplicates`, `TestSetDuplicatesWholeContent`; view `TestSubjectPartFields`,
`TestSubjectResetsTheRoot`, `TestListAndBlock`, `TestFilesOver`, `TestGetOutput`; show `TestTimeLeft`, `TestLook`,
`TestRender`, `TestRenderDir`, `TestLookDir`, `TestValue`; CLI `TestShowGolden` (`testdata/show.txt`), `TestShow`,
`TestShowWritesNothing`, `TestShowDirGolden` (`show-dir.txt`), `TestShowDir`, `TestSetGolden` (`set.txt`), `TestSet`,
`TestSetDuplicatesGolden` (`set-duplicates.txt`), `TestGet`, and the help pages.

## Finding files: how item 19 was built

Designed with the person on 2026-11-21, topic by topic (the name, what `--name` matches, DIR, piped output and
escaping, the terminal list, what is listed, the exit status, the scan first), built on branch `find` the same day in
one slice, one PR, reviewed once (`code-review`, medium). Changed from the roadmap's version of 2026-11-19: the command
is `filo find`, not `filo files` (the person's choice); a terminal shows every match, not 10 and "… N more"; it scans
first, as exports do; and a scan that found nothing now takes no snapshot, so a `find` (or an hourly timer) does not
leave a copy of the register each time. A new item came out of the session: 38, HTML pages listing files by tag,
placed straight after 18a.

Commits, lower layers first: the roadmap (the name, item 38); the design moved in; the store (`commitRecord`, so a
scan that found nothing takes no snapshot; `FindFiles`); `internal/find` (`Match`, `Select`, then `Render`);
`view.PathLines` and `RawPaths`, the second the one unescaped output; `internal/cli/find.go` (`lastScanLine` now
takes a filter, for exports and find); the README.

Review: seven findings, six fixed. A mistyped DIR (a path never in the register) is an error, as for `filo show`
(it scanned its root and printed "no files", exit 0); a symlink given as DIR is refused with what to give instead (it
was called a file); hard links are matched on inode, size and modified time (a stale inode reused by another file hid
it) and counted over the whole root, not only DIR; a byte that is not valid UTF-8 matches only itself in a pattern;
CLAUDE.md and `TestWritesGoThroughTheHelpers` name `commitRecord` as the one commit that takes no snapshot. Not
changed: a failed write to stdout already exits 1 for every command (`Run` checks stdout's first error).

Tests: store `TestNoSnapshotForAScanThatFoundNothing`, `TestFindFiles`, `TestFindFilesLinks`; find `TestMatch`,
`TestSelect`, `TestRender`; view `TestPathLines`, `TestRawPaths`; CLI `TestFindGolden` (`testdata/find.txt`),
`TestFindPiped`, `TestFindRefusals`, `TestSnapshots` (no snapshot after a scan with no changes), and the help pages.
Run by hand on a throwaway tree (`scripts/testtree.sh`): piped, `-0 | xargs -0 ls -l`, a terminal through `script`,
an unreadable directory, and the snapshot count after a `find` with nothing changed.

## Tags: how item 18a was built

Designed with the person on 2026-11-19/20 (one mechanism for tags and projects, `key:value` or a bare value, the
spelling rules, the commands, the tags CSV, single-file registration, tags following the file and its copies), and
built on branch `tags` on 2026-11-22 in six slices, one PR, each slice reviewed once (`code-review`, medium). The
person asked to go from slice to slice without waiting, and to stop only for a question; none came up. The same day
they settled that a project note (18b) is not a tag, and noted an idea: tasks and events on a CalDAV server, each
with a link to its files (Later d).

Settled while building, by Claude, and written into `design.md` (outputs were not mocked with the person first, as
the roadmap had planned, since they asked not to be stopped; to look over): the spelling first typed is the tag's on
every file, and `filo tag` says when it gave a typed tag another spelling; `filo tag` takes the files first, the
arguments on the disk, so a tag that names something in the current directory is read as a file; tag and untag are
all or nothing and do not ask; `untag` and `tags rename` take `key:` for every value; a bare search finds bare tags
only; a file not seen yet is registered as a scan whose scope is the file; the scan says so only when copies' tags
differed; `filo tags` is laid out as `filo policies`; `filo show` lists the tags; `filo update` asks before removing
tags. It had no `-y` at first, as clearing a retention has none; once the item was done the person asked for one
(2026-11-22), and `-y` now answers that question only (with a retention CSV it is a usage error).

Slices and commits, lower layers first:
1. *The register and the spelling rules*: the design moved in; `internal/tags` (`Parse`, `ParseSearch`,
   `ParseRemoval`, `Fold`, `Match`); schema 11 (`tags`, `tag_changes`, `export_rows.tags`) with `TagFiles`,
   `UntagFiles` and `FileTags`. Review: five findings, four fixed (the `*` matcher moved into `tags.Match`, which
   `find.Match` calls, so `--name` and `--tag` match alike; a tag typed twice in two spellings is reported; deleted
   files are refused; a comment gofmt had garbled). Not changed: a key whose lower case is not a key cannot happen,
   as `strings.ToLower` maps a letter to a letter (`İ` to `i`); a test pins it.
2. *`filo tag` and `untag`*: `walk.SkipsPath`; a new file's tags from its copies (`Store.Copies`, `NewFile.Tags`);
   reconcile giving new files their copies' tags, the `copy_tags` event, and possible moves noting the old file's
   tags; `PrepareFile` and `Register`, registering one file by itself; `filo scan`'s line; the commands. Review: nine
   findings, all fixed (a file the scan finds missing is no copy, so tags never cross a move the scan did not pair;
   a copy in another root, perhaps unmounted, no longer refuses a file as moved; one file by two paths is one file;
   a registered file counts as tagged; a file back at its own path is worded so; the copy_tags event has its own
   word; and wording).
3. *`filo tags` and rename*: `TagSummary`, `RenameTag`, the commands. Review: six findings, five fixed (files
   respelled by a rename are counted apart; a key rename respells too; the merge count's wording; a key renamed to
   itself is a usage error; help came in slice 6). Not changed: the three queries of `filo tags` cannot see another
   writer's change halfway, as every run holds the register's lock.
4. *`filo find --tag` and `--no-tag`*: found files carry their id; `find.Query`; tags after the path; a Tags part in
   `filo show`; the flags. Review: eight findings, seven fixed (a file's hard links, each a file in the register,
   are matched on their tags together; filo's own notes go in brackets after the tags; show counts the tags and
   lists one a line, and a deleted file's are labelled; an empty `--tag` is worded; tags are not read when nothing
   uses them). The help came in slice 6.
5. *The tags CSV*: `TagItems`, `RecordTagsExport`, `UpdateTags`; a row already applied is unchanged (found by the
   CLI test before the review); `internal/tagcsv`; an older retention CSV is not a tags CSV missing its column;
   `filo export tags` and the update. Review: seven findings, all fixed (a row left as exported is unchanged
   whatever happened since; a tag starting with an apostrophe survives the round trip; a file under two exports in
   one CSV is refused; Ctrl-C at the question is an interrupt; a dry run shows the spelling the run would give; and
   `design.md` corrected where it promised `-y` and "no terminal: nothing changes").
6. *Help and README*. Review: six findings, all fixed (a README example's unquoted tag; help gaps for update, find,
   tag and show; the `-y` in `design.md`, as in slice 5).

Tests: tags `TestParse`, `TestParseSearch`, `TestMatches`, `TestFoldAndSame`; walk `TestSkipsPath`; store
`TestMigrateFromV10`, `TestTagFiles`, `TestUntagFiles`, `TestCopies`, `TestFoundAndShownTags`, `TestTagSummary`,
`TestRenameTag`, `TestRenameKeyRespells`, `TestTagItemsAndExport`, `TestUpdateTags`; reconcile `TestScanCopiesTags`,
`TestPossibleMoveNotesTags`, `TestRegisterFile`, `TestPrepareFileRefuses`, `TestPrepareFileHardLinkAndCopy`,
`TestPrepareFileCopyInAnotherRoot`; find `TestSelectTags`, `TestRender`; show `TestRender`; tagcsv
`TestWriteAndParse`, `TestParseCSVRows`, `TestKinds`; CLI `TestTagGolden` (`testdata/tag.txt`), `TestTagRefusals`,
`TestTagUsage`, `TestTagsGolden` (`tags.txt`), `TestFindTags` (`find-tags.txt`), `TestTagsCSVGolden`
(`tags-csv.txt`), `TestTagsCSVKinds`, `TestTagsUpdateInterruptedAtPrompt`, `TestScanCopyTags`, and the help pages.
Run by hand on a throwaway tree: tagging, a copy registered by `filo tag` taking its original's tags, find by tag
(terminal and piped), `filo tags`, `filo show`, and a move that keeps the tags.

## Tag index pages: how item 38 was built

Proposed by the person on 2026-11-21 as HTML pages written by `filo export tags -o DIR`; on 2026-11-22 they replaced
that with indexes declared once on a directory and kept up to date by Filo, so the links are relative and work on any
device that syncs the directory (they tested a relative link on their phone first: it opened the file). Designed with
the person topic by topic the same day: `filo indexes add [DIR] [--name NAME]`, list, `remove` (asks) and `refresh`
(their name for it); `NAME.html` and `.NAME/` skipped by every scan by exact path, not by the root's ignore names;
Filo replaces or removes only its own unchanged files (by hash); the hard rule widened for them; pages written after
every run that commits, the data hashed first (the person's idea, first as XML and XSLT; `html/template` chosen
instead: no dependency, no cgo, escaping by context); a failure exits 1; page names a slug plus a hash; the "no …"
pages told apart by place and wording; rows without size or retention; a local stylesheet for phones. The outputs of
`filo indexes` were mocked with the person before building: a successful update says nothing; `remove` that leaves
files exits 1. Built on branch `tag-index` on 2026-11-22, one slice, reviewed once (`code-review`, medium).

Settled while building, by Claude, and written into `design.md`: a key's page is `.NAME/<key>/index.html` and the
bare tags' are under `.NAME/_/` (a key may start with `_`, so `.NAME/_untagged.html` and a key page could clash); the
pages are written at the end of a run, before its snapshot (`closeStore`), not after chosen commands; dates from a
modification time are UTC, so every device writes the same pages; temporary files are written in `.NAME/`; the
failure line reads "the change is made, but … was not brought up to date: …"; the pages were built before the
commands, so `add` writes real pages from its first commit. A change that does not alter what an index shows writes
nothing, so a page edited by hand is flagged only when its data next changes, or by `refresh`.

Commits, lower layers first: the design moved in; schema 12 (`tag_indexes`, `tag_index_files`), the index paths among
the register's own paths (`OwnPaths` now reads the register); `IndexFiles`; `internal/tagindex`: the data, page names
and hash, rendering (embedded template and stylesheet), writing and removing with the ownership checks, `Update`;
`view.TableRow.Below`; `filo indexes`; the pages following every change; help; README; the hard rule in `CLAUDE.md`
with `TestOnlyWriteTouchesTheDisk`. Review: nine findings, all fixed: a root absorbed by `filo roots add` of a parent
now takes its tag indexes (before, the add failed on the foreign key); `filo indexes` lists an index whose data cannot
be built instead of failing; a directory Filo cannot remove keeps its record unless it holds other files; an unchanged
index is skipped before rendering; temporary files in `.NAME/`; non-ASCII keys get a hashed directory name (two Unicode
forms of one key are one name on APFS and NTFS); add's directory problem worded; remove's closing line as designed;
and `remove` of an index whose root cannot be reached (a drive not mounted, lost or formatted) now says its files
cannot be removed and would be registered should they come back, and asks whether to remove the index anyway (the
person's decision; an index whose directory is gone is removed with nothing more to say).

Tests: store `TestMigrateFromV11`, `TestValidIndexName`, `TestAddTagIndex`, `TestRecordAndRemoveTagIndex`,
`TestOwnPathsHoldIndexes`, `TestIndexFiles`, and `TestAbsorbKeepsHistoryAndReviews` with indexes; reconcile
`TestTagIndexFilesNotRecorded`; tagindex `TestBuild`, `TestHash`, `TestPageName`, `TestKeyDir`, `TestRender`
(`testdata/sample.txt`), `TestRenderEmpty`, `TestRenderEscapes`, `TestWrite`, `TestWriteLeavesWhatIsNotFilos`,
`TestWriteUnreachable`, `TestWriteKeepsADirectoryWithAFiloFileLeft`, `TestTempFilesInThePagesDirectory`,
`TestRemoveAndPlan`, `TestUpdate`, `TestOnlyWriteTouchesTheDisk`; view `TestTableBelow`; CLI `TestIndexesGolden`
(`indexes.txt`), `TestIndexPagesNotScanned`, `TestIndexPagesFollowChanges`, `TestIndexesRefusals`,
`TestIndexRemoveAway` (`indexes-remove-away.txt`), and the help pages. Run by hand on a throwaway tree: adding an
index, a tag updating the pages without a word, a scan finding no new file. Not tested: an index whose data cannot be
built (two tags with one page name, which the hash makes all but impossible to produce); the pages in a real browser
or on a phone.

## Makefile and install script

Added 2026-11-23 on branch `improvements`: a Makefile (`make build`, a static `CGO_ENABLED=0` build; `make install`)
and `scripts/install.sh`, which copies `bin/filo` to `~/.local/bin` on the host. A review the same day found that the
first commit had no `install` target (its message named one) and passed `-X main.version` to a variable `cmd/filo`
does not have, which the linker ignores; the target was added and the stamp moved to roadmap item 22 (`filo
version`). Checked by hand: `make build`, and `scripts/install.sh` with `HOME` set to a throwaway directory, from the
repo and from `/`.

## Export headings and marked file_dates

A friction fix from real use, discussed and built 2026-11-24 on branch `improvements`. The export's heading,
`Retention export   export 18 · 5,222 files`, said "export" twice and did not show that 18 was an ID; it became
`Export #18 (retention)`, with `Scan #17` and `export #18` in update headings to match. The `!` line asked to check
2,766 dates read from file names, but the CSV gave no way to find them, and filling `7y` down a directory accepted
every guess unseen; such a date is now written `!2023-07-14` and counts only once the `!` is removed. Considered and
left out: an info line or per-directory lines in the CSV (they break sort, filter and fill-down), a separate Y/N
"reviewed" column (filling it down checks nothing), and recording in the register where each file_date came from
(the mark keeps unchecked guesses out of it). Links to files from the CSV stay roadmap item 29.

Commits: the design, the update reading marked dates, the export writing them, the README, the headings. The code
review (medium) found a test that could no longer fail (it looked for the old heading), a refusal calling an edited
marked date "read from the file name", "accept one" in the plural `!` line, help text saying a marked date "is not
used" where a period on it is refused, no test of a marked date on a period policy, and `#` only in headings; on
the last, the number became `#N` in every message (refusals, report, show, scan events), and the design and README
now say to format the `file_date` column as text before removing the marks (checked by hand in LibreOffice Calc on 2026-11-24: removing the `!` kept
the date as `YYYY-MM-DD`; Excel not checked). Tests: a
table of the update's cases for marked dates in `internal/store`, marked cells in the CSV parser, the plural `!`
line, golden files, and a run by hand on a throwaway tree.

## The stall after commands

A friction fix from real use, found and built 2026-11-25 on branch `improvements`. Commands stalled after their work
was done. The guess was the tag index pages, with a single page reading JSON proposed instead. Measured on a
throwaway tree of 20,000 tagged files, the stall was a query: the hard-link count in `store.FindFiles` searched
`paths` by root for each file, as SQLite has no statistics to prefer `ix_files_inode`, so it read every current path
of the root once per file (more than 100 s for the query alone). Every command that changes the register ran it once
an index existed, since an index's data is built before its hash says whether the pages need writing; `filo find`
and the tags export ran it too. Writing `+lp.root_id` makes it search files by inode and then their paths: 0.2 s
for the 20,000 files. After the fix, a run that changes what an index shows took 1.4 to 1.8 s on that tree, nearly
all of it rendering 26 MB of pages (mostly the pages of files with none of a key's values); a run that does not
change it, about 0.2 s. The single page was not needed for speed.

Commits: the fix and a test of the query's plan. The code review (medium) found no bug in the query; on the test,
it found that the check read past the subquery's steps (a later outer step could fail a good plan), did not require
the paths step to use `ix_paths_file`, and matched SQLite's exact plan wording; all three were fixed. Tests: the plan
check, for every root, a root and a scope, failing without the `+`; `TestFindFilesLinks` unchanged; and timings by
hand on the throwaway tree.

## Faster tags updates and index pages

A performance review after the stall fix, built 2026-11-25 on branch `improvements`. Profiled on a throwaway tree of
20,000 tagged files with one tag index. Two changes, picked from the review's list; the others (planner statistics
with `PRAGMA optimize`, fewer pages, cheaper snapshots, one query for `FileTags`) were left, the first three needing a
design decision.

- The tags CSV update compiled the same few queries again for each row: a third of its time. `store.stmtCache`
  prepares each distinct query once in the transaction, and a tag's spelling is looked up once per spelling as
  written while the rows are checked. `UpdateTags` on 20,000 rows: 2.7 s to 1.2 s.
- Rendering a changed index was nearly all `html/template`, one page at a time. `tagindex.Render` now makes every
  page and then executes them on every processor, longest first; the pages are the same bytes. `filo indexes
  refresh` (and `filo tag` under the index) with 97 MB of pages: 6.0-7.1 s to 2.4 s on 8 processors. What is left is
  mostly the single largest page (4.3 MB), which renders on one processor.

Commits: the statement cache, the parallel rendering. The code review (medium) found no bug; it found that a failed
page's name in the error had changed, that the longest-first order ignored pages of rows, and that the cache's
comment did not say a failed prepare runs the query again uncached: all three fixed. Not done: stopping early when a
page fails, and a test that the error is the same on every run (a page cannot fail with the embedded template).
Tests: `TestStmtCache`, a case of a spelling repeated over rows in `TestUpdateTags` (a dry run shows each as written),
`TestRenderParallel` (one processor and eight give the same pages), the unchanged golden file, the race detector on
both packages, and timings by hand on the throwaway tree.

## Duplicated code merged

A review for duplicated lines, built 2026-11-25 on branch `improvements`. A scan for runs of six or more identical
lines in the non-test code found little copying; most runs were import blocks, OS-specific twins and a migration's
copy of a table, all left as they are. Three were merged:

- The retention, tags and duplicates CSVs each wrote the byte order mark and header, and a file's directory, name,
  size and modified cells, themselves; the retention and tags updates each read the id and export and checked for
  text past the columns; and three packages had the same `Problem` type. These are now `sheet.NewWriter`,
  `sheet.FileCells`, `sheet.ReadIDs` and `sheet.Problem` (the tags update no longer copies its problems into
  retention's to list them).
- `filo set` and `filo update` each built the "now past its retention" list; both call `nowPast`. The update, from a
  CSV, shows the first ten in a terminal; `filo set`, a command naming its files, shows every one (the user's
  decision, now in `design.md`).
- `store.IndexFiles` repeated `TagItems`' steps; it calls it.

Proposed and not done: one helper for the "all, select, list, none" question that `filo delete` and `filo delete
FILE.csv` each have (the destructive path, left for a separate decision), and smaller ones (the prompter setup,
hand-written row loops).

Commits: `IndexFiles` on `TagItems`, the sheet parts, the CSVs using them, `nowPast`. The code review (medium) found
no bug; two nits (`sheet.Problem`'s comment named only updates; `nowPast`'s parameter `max` hid the built-in) were
fixed. The rename of `max` was made by a text replacement that also changed the same text in the clears list, and
was committed without the checks passing: commit `18a463f` does not build, and the commit after it fixes it. Found
by the review and older than this work: with a root at `/`, the CSVs wrote a directory cell such as `//etc`;
`FileCells` now joins with `filepath.Join` (fixed after the series, at the user's request, with two cases added to
`TestFileCells`). Tests: `TestNewWriter`, `TestFileCells`, `TestReadIDs`; the CSV golden files and the message tests of the
retention and tags updates, unchanged.

## One CSV with every column

A friction fix, built 2026-11-27 on branch `improvements`, the first of three parts agreed that day (then roadmap 39,
renaming by the `name` cell, and 40, removing the retention and tags exports). Editing a retention CSV the person kept
seeing tags to set, and dates while tagging; `filo export [DIR] -o FILE` now writes `file_date`, `retention`,
`keep_until` and `tags` in one CSV, recorded as an export of kind `files` (no schema change). Decided with the person:
`-y` means the same for clearing a retention, removing a tag and creating a policy, and the update shows them all
before it writes anything and asks once; no records nothing. Decided while building, and checked with the person
afterwards: a row refused by either half is refused whole; a CSV with both columns is combined only if its rows name a
combined export (so a retention CSV with a `tags` column of the person's own stays one); a combined CSV that lost a
column is refused as a whole; a symlink's row cannot take tags.

Commits, lower layers first: the roadmap items, the design (and the symlink rule), `FilesItems` and
`RecordFilesExport`, a refactor giving `checkRow` and `checkTagRow` the export kind and moving the writes into
`createPolicies`, `applyRetentions` and `applyTagChanges`, `UpdateFiles`, package `filecsv` (with `retention.ReadRow`
and `tagcsv.GuardCell` exported for it), `ExportKinds`, and the CLI. The code review (medium) found one important
issue, fixed: a combined CSV whose rows were all refused for their cells was read as a retention CSV, with the wrong
reasons; `filecsv.Parsed.Exports` now names every export a row names. Nits fixed: a file listed twice, one copy
refused for its cells, had the other applied; a lost `tags` column given `-y` got the `-y` usage error; that error
was out of date; messages named the kind `files` (now "combined"); a question that could not be shown read as "not
confirmed"; the `./tags` wording. One nit was the person's decision: with no terminal and no `-y`, nothing recorded
now exits 1 (a no typed at the question stays 0). Tests: `TestFilesItemsAndExport`, `TestUpdateFiles`,
`TestExportKinds`, the `filecsv` tests, `TestFilesCSVGolden` (`files-csv.txt`), `TestFilesCSVKinds`,
`TestFilesUpdateInterruptedAtPrompt`, and the help golden files. Checked by hand on a throwaway tree: export, update
without a question, the no-terminal refusal, a dry run and `-y`.

## Renaming by the name cell

Roadmap 39, built 2026-11-27 on branch `improvements`, the second of the three parts agreed that day. A changed
`name` cell in the combined CSV renames the file in its own directory. The design was settled in seven topics: the
hard rule (one package, `internal/dispose`, now changes the user's files in two ways, deleting from `filo delete` and
renaming in place from `filo update`); the check (the very file the last scan saw, no re-hash); the names allowed
(the person chose to allow a change of spaces at the start or end, and to refuse hiding or unhiding, not every
leading dot); recording (a scan of kind `rename`, a `moved` event, schema 13 with `export_rows.name`); the order
(the register's changes first, then each rename, recorded straight after; a rename not made keeps its row's other
changes); the output (old and new names side by side, quoted when a space starts or ends one); edge cases (hard
links, symlinks, Syncthing, no `renameat2` off Linux). The Direction's "standard tools" rule was clarified by the
person: it rules out clones of file commands, not changes through the export and bulk update.

Added while building, each with its own design commit: a name cell doubles a leading apostrophe, as the tags cell
does; a combined export row keeps the path it showed (`path_id`); in a chain or swap both rows are refused.

Commits: the design; schema 13; `dispose.CheckName`; `sheet.Row.Raw` (a cell with its spaces); the `filecsv` name
cell; `dispose.Rename`; `store.RenameRun` and the exported path; the update's rename checks; `dispose.CheckRename`;
the view's `Renames`; a store fix naming a refused row's file; the CLI. Commit `26b0b0a` was made with a test
failing (its output was piped through `grep`, which hid the exit code); `9ce2e19` fixes the test, with no code
change, and every commit after was checked on the test's own exit code.

The code review (medium) found three important issues, all fixed: a Ctrl-C landing between a rename and its record
could leave the file renamed on disk but not in the register (the record now ignores cancellation); a rename could
give a file the path of one of Filo's own files (a tag index's pages, the database), which no scan records (now
refused, from `OwnPaths`); a register write failing part-way hid what the run had done (now shown, then the error).
Nits fixed: a rename that a scan cannot put right is listed under "Not renamed", and on a system without
`renameat2` every rename is refused before the question (that change went into commit `e5311cb`, whose message names
only the Ctrl-C fix); an untouched name cell of an export from before schema 13 no longer refuses its row; a name
starting with `'` is made valid UTF-8; no "0 of 0 renames" after Ctrl-C; a hidden name's dot is not an extension.
One was the person's decision: a rename of a name a spreadsheet may have reformatted (`0012`, `1E5`, `1-2`) is
noted in the summary, not refused. Also at the person's request: `TestOnlyDisposeChangesUserFiles`, which parses
every Go file of the module and fails on a call that removes or renames on the disk outside `internal/dispose` and
the three files that handle only Filo's own files (checked by planting such calls). Until then no test guarded the
rule that only `internal/dispose` deletes; an earlier message in the design talk had said one did.

Tests: `TestCheckName`, `TestRename`, `TestRenameNeverReplaces`, `TestRenameSymlink`, `TestCheckRename`,
`TestRenameRecordedAfterCtrlC`, `TestRowRaw`, `TestNameCell`, `TestNameColumn`, `TestMigrateFromV12`,
`TestRenameRun`, `TestFilesExportRecordsPath`, `TestUpdateFilesRenames`, `TestRenames`, `TestRenameRowNotes`,
`TestRenameGolden` (`rename.txt`), `TestRenameNoTerminal`, `TestOnlyDisposeChangesUserFiles`. Checked by hand on a
throwaway tree: two renames from the CSV (one only removing a trailing space), a dry run, `-y`, and a scan after
finding no changes.

## No special case for bin and obj

Roadmap 41, built 2026-11-27 on branch `improvements`, agreed while designing 42 (moving by the `directory` cell),
whose check of what the next scan sees would otherwise have had to repeat it. Until then a scan skipped `bin` and
`obj` in a directory holding a `.csproj` or `.fsproj`: a hard-coded case, which the person judged "a can of worms".
Now they are scanned like any directory. **On upgrading**, the next scan of a root holding a .NET project registers
everything its build directories hold, as new files needing a retention (and Debug and Release copies of one output
as duplicates); adding `--ignore bin --ignore obj` to the root's settings, with its other settings given again since
`filo roots set` replaces them all, keeps them out.

Commits: the roadmap item, the design, the walk (`skipName` and `SkipsPath` lose the case; `SkipsPath` its root
parameter, used only to look for project files), the README. The test tree's `bin/out.dll` is now scanned, so its
first scan finds 16 files. The code review (medium) found one important issue, fixed: the README's `--ignore` hint,
typed as given, replaced the root's other settings (`roots set` replaces them all). Nits fixed: an ignored name skips
files too; the README's sample scan count; the replaced decision moved here from `design.md`. Tests:
`TestSkipsPath`, the walk table's "bin and obj beside a project file are directories like any other",
`TestTestTree` (walk, reconcile) and `TestEndToEnd` with the new count.

## Moving by the directory cell

Roadmap 42, built 2026-11-27 on branch `improvements`, after 41. A changed `directory` cell in the combined CSV moves
the file within its root, making the directories it needs. Designed in seven topics with the person: within the
file's own root only; directories made as needed, listed as new first (the person chose this over existing
directories only); what the next scan sees (the scan's own rule, which led to 41: the person asked that `bin`/`obj`
be dropped from the scan rather than repeated); nothing re-done for directory rules (a retention of its own overrides
any directory's, the person added); emptied directories removed as `filo delete` does (the person's decision, over
leaving them: an emptied `inbox/` goes too); absolute cells only; edge cases (relative symlinks refused, breaking
symlinks noted, Syncthing noted for 9a).

Commits: the design; the store's move checks (behind an option, so no commit in between moved anything); `dispose.
CheckPath`; the `Mover` (a rename is now a move within one directory; `pruneDirs` shared with `filo delete`); the guard
test extended to making directories, each of Filo's own files allowed only the calls it needs; `filecsv` reading the
directory cell; the view's `Moves`; the symlinks a move breaks; the CLI. No schema change: the directory cell as
exported is worked out again from the path the export recorded.

Found while building: the first end-to-end run hung. The question is asked inside the update's transaction, and the
summary read the symlinks through the store, which has one connection; they are now read inside the transaction.

The code review (medium) found two important issues, both fixed: a combined export that recorded no path had every
row refused (its directory cell is now compared with the file's directory now); and the path checks judged the
directories and name the file already had, so a plain rename under an oddly named directory was refused (only what
changes is judged now). Nits fixed: on a filesystem that ignores case, a directory spelled otherwise than on disk is
refused (not tested: the dev container's filesystems are case-sensitive); a move into Filo's own directory names the
directory; a file on another filesystem is refused before the question; a directory changed only by spaces is noted;
the unused `Rename` and `CheckRename` became test helpers. One was older than this work: a rename breaks symlinks too,
and now says so.

Tests: `TestCheckPath`, `TestMove`, `TestMoveUnmakesDirs`, `TestMovePrunes`, `TestOnlyDisposeChangesUserFiles` (now
with directories made; checked by planting calls), `TestDirInRoot`, `TestUpdateFilesMoves`, `TestMoves`,
`TestMoveRowNotes`, `TestMoveGolden` (`move.txt`), and the rename tests, now through the `Mover`. Checked by hand on a
throwaway tree: three files moved (one renamed too), four directories made, the emptied `notes/` removed, and the next
scan found no changes.

## Removing the retention and tags exports

Roadmap 40, built 2026-11-27 on branch `improvements`, after 42, once the person had used the combined CSV ("filo
export works brilliantly"). `filo export retention` and `filo export tags` and their updates went, leaving `filo
export [DIR] -o FILE` and `filo export duplicates`. The open question, whether `filo update` kept reading an old
retention or tags CSV for a while, was settled by the person: refuse them. At first with a pointer to `filo export`;
then, since only the person had used them, with no hint at all: an old CSV is "not a filo CSV", and `retention` and
`tags` after `export` are directory names like any other (only `./duplicates` needs the `./`). `-y` now means the
same for every update.

Commits: the design (Lifespan and Retention CSV columns now describe the combined CSV's retention half; the tags
CSV's cell rules moved under "The combined CSV"); `filecsv.LostColumn`, which tells a combined CSV that lost a column
without the old readers; the CLI; the README, which had not yet described the combined CSV, renames or moves; the old
CSVs' readers and writers in `retention`, `tagcsv` and `filecsv` (the retention reader's row tests moved to
`filecsv.ParseCSV`); the store's own functions for the old exports (`RecordExport`, `UpdateRetention(With)`,
`RecordTagsExport`, `UpdateTags`, the `retention` and `tags` kind constants), its tests moved to `UpdateFiles`
through two helpers; the last mentions (the `;` refusal now says it separates tags in a CSV). No schema change:
older registers keep exports of the old kinds, whose rows the combined update refuses by kind.

The code review (medium) found six nits. Fixed: Named retention policies still described the old update's own
policy question; a `group` column of the person's own hid a lost column; a row typed past the last column did not
count its export, so a lost column was reported as "not a filo CSV"; the overview help for `update` left out `-y`,
names and directories; a test comment said the register was not opened before an old CSV is refused (it is read, to
tell it from a combined CSV that lost a column). Not fixed, by the person's decision: `export retention` is read as a
directory, with no pointer.

Tests: `TestLostColumn`, `TestParseCSVRetentionHalf`, `TestParseCSVLimits`, `TestGuardCell`, `TestParseCell`,
`TestUpdateNotAFilesCSV`, `TestFilesCSVKinds` (both columns lost; `./duplicates`; a directory named `tags`),
`TestUpdateWithGroupColumn`, `TestTagItems`, `TestUpdateTags` and `TestUpdatePolicies` (now on the combined update:
a declined question records nothing), the round trips and goldens through `filo export` (`update.txt`,
`update-dry.txt` and `update-clear.txt`, renamed from `update-retention*`; `tags-csv.txt` removed). Checked by hand on
a throwaway tree: `export retention` exports a directory named `retention`, an old retention CSV is not a filo CSV.

## The tag index's find page

Roadmap 44, designed with the person and built on 2026-11-27 on branch `improvements` (the person: one feature
branch and one PR at the end of the week), right after 40. With about 100 tags, browsing one tag at a time was the
friction. Designed topic by topic: matching (either value within a key, keys and bare tags all, counts that narrow);
placement (the person first asked for one page at `~` with directories as a filter, maybe no indexes; since every
device opens the index from the synced `~/Files`, indexes stay as they are and each page gets a directory filter;
the person keeps one at `~` and one at `~/Files`; offering an index at the top of a synced directory is noted for
9a); the tag picker (one box suggesting tags, collapsed keys, chips); everything inline in `NAME.html` (the person
had checked a script and an external stylesheet run on all five devices); untrusted names (JSON, `textContent`,
links from Go, a Content-Security-Policy with no network); a preview pane (the person's idea); one machine keeps a
synced index until 9c (Filo runs on the laptop only for now). The device check with a test page was skipped.

Commits: the design; Node 26 LTS in the Containerfile (the person agreed to the dependency, for tests only; the image
build itself was not run here, only its download, checksum and extraction); the script's logic with `node --test`
tests run from `TestFindScript`; the find page (the list of keys moved to `.NAME/index.html`, a "Find files" link
on every static page, `layout` 2); a gofmt fix for the previous commit, which was committed although `gofmt -l`
flagged it (the check chain now stops before committing); the preview pane; README and help.

The code review (medium) found three important issues. Fixed: tags were suggested only among files whose names held
the typed text, so typing a tag's name usually suggested nothing (the page test had typed a word that was in a file
name); "Show more" never hid (a rule's `display` beat the `hidden` attribute); Chrome blocks its PDF viewer in a
sandboxed frame, so PDFs now preview in an embed declared `application/pdf` (the person's choice; design.md
changed). Nits fixed: the header lost its tag count; a tag missing from the index's list would have been shown as
another tag (now an error); a stale comment; a test helper that could panic; HEIC pictures outside Safari (the pane
switches to "No preview" on a load error, the person's choice). Fixing the policy test also showed it had passed
only by luck: `html/template` writes a `+` in an attribute as `&#43;`, and the test now reads the attribute as a
browser does.

Tests: `find_test.js` (matching, facets, suggestions, subdirectories, the address, the kind of preview, and the
drawing code on a fake DOM), `TestFindScript`, `TestRenderFindPage` (the policy against what is inlined, the data),
`TestRenderEscapes` (hostile names in the data, a tag named `</script>`), the goldens. Checked on a throwaway tree:
the page's data parses and its script's hash is in the policy. Not checked in a browser or on the devices yet: how
the page looks and behaves there, PDF previews on each device.

**The PDF preview on the iPad** (2026-11-27). The person found the page worked on the desktop and laptop, but on the
iPad, in Textastic, the preview was white and Open did nothing. Checked with throwaway pages copied to the iPad (not
committed), one question at a time. Textastic serves the page from its own local web server
(`http://localhost:8080/External/<id>/…`); once it was opened from there, Open, pictures and text files all worked
with the policy unchanged. Open doing nothing was most likely a one-off: the first page checked once loaded as
`about:blank` with no address, so no relative link could work, and never did again. What stayed broken was the PDF:
the console showed `connect-src` blocking it, since Safari's PDF viewer fetches the embedded file. With `connect-src
'self'` an `embed` (and an `object`) showed both pages of a two-page test PDF; a frame, sandboxed or not, showed only
the first. The person agreed to the change: the policy was there so the page never loads scripts or stylesheets
from the internet and works offline, not to stop it reaching the server that serves it. Replaces "no network" above
with "nothing from any other origin".

Commits: the design; the policy; one review (medium), no bugs, five nits fixed: the design overclaimed ("cannot send
a name anywhere"), asserted untested what `'self'` matches on a `file:` page, and held dated device notes (now here);
a test that the script has no call that could fetch (it fails on a planted `fetch`); and this note. Tests:
`TestRenderFindPage` (the policy, no fetching call), the goldens. Not checked yet: a PDF in the real find page on the
iPad, and the other devices since the change.

## Security review of 2026-11-27

A security review of the whole code, asked for by the person on 2026-11-27, looking for exploits, each tried on a
throwaway tree. Built on 2026-11-27/28 on branch `improvements`, straight from the review (no roadmap items: the
person chose to do them at once). Found sound: disposal through the opened directories, `view.Escape`, the pages'
`html/template` and Content-Security-Policy, parameterised SQL, `O_EXCL` output files and the private register.

- **A tag index written through its opened directories** (`7fdfdf5` design, `13e3f99`, `8197278` review fixes).
  `internal/tagindex` looked with `os.Lstat` and then acted by path, so a `.NAME/` swapped for a symlink between the
  two was followed. Reproduced: a refresh of 300 changed pages, racing a loop that swapped `.index` with a symlink
  (`mv -T --exchange`), left three temporary page files in a directory outside the index and 170 pages unwritten.
  Now every change goes through `os.Root`s opened from the index's directory down, each a real directory and the one
  lstat saw, opened as soon as it is made or checked; the same race left nothing outside. Tests:
  `TestWriteNeverFollowsASwappedDirectory` (a hook swaps `.index`, then `.index/a`, before the first write),
  `TestWriteForgetsFilesOfADirectoryNoLongerFilos`, and `TestOnlyWriteTouchesTheDisk` now refusing path-based changes
  in `write.go` too (it fails on the old code).
- **No renaming or moving of hidden files by the CSV** (`37d1a3c` design, `1ee9576`, `0562ae5` and `1875100` review
  fixes). The rule was that a rename or move never hides or unhides a file, so in a root with `--include-hidden` a
  move between hidden directories passed. Reproduced with an edited CSV: `.ssh/id_ed25519` moved into
  `Sync/.stversions/` (and the emptied `.ssh` removed), and `Sync/.peer/authorized_keys`, as another Syncthing device
  could leave it, moved into a new `.ssh/`. Now a file with a hidden part on its path is never renamed or moved, nor
  given a hidden path; its retention and tags still apply. This replaced the "hidden to hidden is renamed" row of the
  rename table. Test: `TestUpdateNeverMovesHiddenFiles` (both moves, the rename of `inbox/.notes`, and the key's
  retention still set).
- **Moves leave the directories they empty** (`491ce8e` design, `410747b`). Not a security fix: raised by the person
  in the same discussion, since clearing an inbox through the CSV removed the inbox. Replaces their decision recorded
  with the moves (roadmap 42), "an emptied `inbox/` goes too". `filo delete` still removes what its run empties; a
  hidden `.keep` keeps a directory a delete would empty. Test: `TestMoveLeavesDirectories`.
- **Not acted on.** The formula guard looks only at a cell's first character, so a name such as `report;=1+1;x.txt`
  goes into the CSV unquoted and a spreadsheet splitting at `;` would make `=1+1` a cell. The person's LibreOffice
  splits at commas (a tags cell, `;`-separated, stays whole) and leaves "Evaluate formulas" off, so nothing was
  changed; excluding such names from the export, and listing them, was the fix kept in reserve. The find page's PDF
  preview is an `embed` with no sandbox: a server that sniffs content could show a `.pdf` holding HTML as a page of
  the same origin. The servers used (Textastic's, files opened locally) go by the extension.

One review (medium), six nits, five fixed: `NAME.html`'s rename went by path through `.index` with no check that it
was still the directory opened, and a swap showed `os.Root`'s "path escapes from parent" (now checked before and
after the rename, reported in Filo's words); a page in a directory that is no longer Filo's stayed recorded and was
reported on every run; a design clause and `extension()`'s case for a hidden name, both dead once hidden files are not
renamed; a garbled README sentence. Not fixed: every opened key directory stays open until the end of the run, one
descriptor each; an index has a few keys, and Go raises the soft limit on open files to the hard one.

## Bash completion: how item 36 was built

Roadmap 36, agreed 2026-11-20 and designed with the person on 2026-11-28, one open point at a time (where the flag
list lives, tags, what each argument completes, speed), then built the same day on branch `improvements` (the
person's choice: with the week's fixes, not on a branch of its own).

Commits: the design (`5ebcd43`); the store's read-only open and the entries of a directory (`c999eb8`); package
`complete`, the text side (`8828336`); the Renderer's raw answer (`054cb2d`); the help test (`367a58b`); a leading
`~/` left unescaped (`3da6722`); the CLI, `filo completion bash` and `filo __complete` (`bb57787`); the tags in use
without their counts (`6bf8945`, `0b3d47d`); CLAUDE.md's hard rule naming the second raw output (`79e7572`).

- **Decided in the design session**: the help as the list of flags (one flag table every command parses from was
  not taken: it rewrites about 20 commands' parsing for a V5 feature; nor a separate completion list, a third copy);
  Filo working out the word itself from the line, so bash's split at `:` never matters and the `bash-completion`
  package is not needed; tags in two steps, matched in any case; `untag` offering only the files' own tags; `tags
  rename NEW` offering the tags in use; files not present still completing, capped.
- **Changed while building**: the script passes the line cut at the cursor (`${COMP_LINE:0:COMP_POINT}`), not the
  cursor's position, so Filo never has to know whether bash counts it in characters or bytes. `set` and `get` take
  their command's flag list, so no usage line was rewritten. `tag` and `untag` complete files on disk only (a file not
  on disk would be read as a tag). The cap on files not present takes the paths registered last, not those gone
  last, so SQLite reads the table from its newest row and stops: 11 ms at the top of a 120,000-file root, against
  44 ms sorting by the closing scan. A read-only open of a database in WAL mode made the WAL and shared-memory files
  and left them, so with no WAL file it opens immutable as well. Completing a tag first read `filo tags`' summary,
  whose counts read every file: 95 ms on 100,000 files, 3 ms with `TagsInUse`.
- **The help test** checks each usage line one way only (the flags it names exist): `policies`, `rules` and
  `indexes` share one flag set between subcommands and refuse a flag given to the wrong one with their own, tested,
  messages. It found `roots add --workers` missing from the help and the README.
- **Review** (medium, one round): ten findings, all fixed. Important: registered paths in the `~/` and relative forms
  found nothing with a symlinked home or current directory (the register keeps paths resolved); a deleted directory
  under a symlinked path never completed (resolving failed on the missing part); a directory only the register knows
  got a space, not its `/`, from bash in files mode. Nits: `untag` of a symlink looked up its target; file names
  matched in any case among tags; `--db=~/x` expanded `~`, which the shell does not; `completion` offered `--db`;
  `~` with no home directory read the current directory; `!` inside an open double quote (history expansion); an
  unreachable `-h` arm.
- **Tests**: `TestOpenReadOnly`, `TestEntriesIn`, `TestEntriesInUsesTheIndex` and `BenchmarkEntriesIn` (store);
  `TestParse`, `TestInsert`, `TestRest`, `TestParseUsage` and friends (complete); `TestCompletions` (view);
  `TestHelpListsTheRealFlags`; `TestCompleteCommandsAndFlags`, `TestCompletePaths`, `TestCompleteTags`,
  `TestCompleteRegistered`, `TestCompleteWithoutARegister`, `TestCompleteThroughSymlinks`, `TestCompleteEdges`,
  `TestEveryPlaceholderHasASource`, `TestSlots`; and `TestCompletionScriptInBash`, the script in a real bash with a
  `filo` built from the tree. Checked by hand, not by a test: in an interactive bash under a pseudo-terminal, Tab
  gave lines whose arguments came out whole (`~/` expanded; `bills 2026/gas.pdf`, `a:b.txt` and `sender:British
  Gas` one argument each), since readline's quoting runs only in an interactive terminal; and the timing on a
  throwaway tree of 100,000 files: about 18 ms for a path and 3 ms for a tag, start-up included.

## Sharing decisions between devices: how item 9 was built

Designed with the person on 2026-11-28 in one session, topic by topic (trust, what a synced directory is, what is
shared, conflicts, timing, identity, the journal format, commands, slices), merging roadmap items 9a, 9b and 9c, and
built the same day on branch `sync`, in seven slices, each reviewed once (medium) with its fixes in their own commits.

- **Slice 1, the device**: schema 14, a device ID, ed25519 key and name in `meta`; `filo device`, `device name`,
  `device new`. Review: a register with part of an identity is refused, not completed; restoring a snapshot from
  before schema 14 makes a new device (written into the design).
- **Slice 2, the journal format** (`internal/journal`): signed, chained lines; `.filo/` reached only through the
  directory opened; `TestOnlyJournalWritesSyncedFiles`. Review: keys limited to lower case (encoding/json matches
  keys in any case, so `KIND` read as `kind`); an append only at the size expected (a torn append is rewritten, not
  joined onto); non-blocking opens (a FIFO); a write refused where the number of hard links cannot be read.
- **Slice 3, marking and trust**: schema 15; `filo synced` (add, remove, ignore, a moved directory), the join
  prompt, `filo devices` (trust, retire); scans note marks. During the work: a retirement's cut kept per journal (each
  synced directory's journal of a device has its own numbering); status files read from `.filo/` each run, not kept
  (keeping them took a register snapshot every hour). Review: retirements settled before anything else read in a
  run, whichever journal holds them; a join refuses a journal under a trusted device's ID with another key; a
  directory whose place lost its mark while a scan found it elsewhere gets nothing written back; an unmounted place
  is never taken for a move.
- **Slice 4, file decisions**: schema 16; dates, retentions and tags written as they are made and applied as they
  arrive; conflicts (the safe side, `show`, `report`, the CSV's `conflict` column, never a delete candidate). During
  the work: shared file IDs derived from the synced directory, content and path (two devices deciding at once agreed
  on nothing with random ones); every command reads the journals on open and writes at close. Review: cursors kept
  when a directory cannot be reached; a tag spelled otherwise is no conflict; a tag on a file not hashed matches by
  path.
- **Slice 5, settings**: schema 17; policies (global), rules inside, excluded directories, contents always kept,
  sets of records, a tag index's writer (`filo indexes take`); the copy, move or leave question for rules above.
  Review (eight important findings, one cause): comparing what this device held with what was in effect wrote back the
  safe side of conflicts (ending them) and carried policies between directories; schema 18 keeps the value each
  setting last had here, and only a change from it is written.
- **Slice 6, facts**: schema 19; moves and settled edits (seen on two scans in a row, and not a content arriving by
  sync) and deletes by Filo; `filo delete`'s origins and last seen; the not-seen warning and retire question; the
  update's note on a move out of a synced directory. Review: an unsettled edit no longer holds up every later fact.
- **Slice 7, seeding and recovery**: seeding on mark and join; the restored-or-copied question (`TakeOwn`, or a new
  ID starting its own journals); `filo devices restore`; device-name completion. Review: seeding writes only what this
  device decided, compares settings with values not applied yet, replaces this device's own earlier lines, and goes
  by the shared IDs the other devices gave; decisions made while a directory is blocked are written once it is not.
- **Tests**: a fake sync service copying `.filo/` between two or three registers' trees (in `internal/share` and
  end to end in `internal/cli`): half lines, forged, edited, reordered and replayed lines, lost and torn journals, a
  restored and a copied register, vouching, retiring, conflicts, journals and files arriving in either order, the
  person's decide-then-move scenario. Left on purpose: the end-to-end tests are scenarios, not table-driven.
- **A review of the whole branch (high)**, at the person's request, found eight more, all fixed with tests:
  leaving a synced directory failed on a foreign key once it had decisions; one directory that could not be written
  made every other replay old decisions over newer ones (schema 20: each synced directory's own publish cursors); a
  retirement stood after the retire line behind it stopped counting; a rejoining device's old lines were not kept as
  its own; a directory's decision could end sets of records and contents always kept outside it; a retired device
  started a journal on joining; a journal under this device's ID with another key was overwritten; facts that
  disagree were counted as conflicts. No further review round, as agreed.
- **Not done, in the roadmap**: replaying lines a newer Filo wrote after an upgrade (devices on mixed versions),
  compacting journals, handing over a tag index beyond `take`.

## Export never inside a git repository or a synced directory, unless asked

Asked for by the person on 2026-11-28, after item 9 was merged: a CSV of file names, paths and decisions written
inside a git working tree could be committed and pushed by mistake. Designed and built the same day on branch
`git-guard`: `filo export` and `export duplicates` refuse an `-o FILE` whose directory, resolved, or one above it
holds `.git` (a directory or a worktree's file), before the scan; no `git` is run and `.gitignore` is not read, and
there is no override (a home directory that is a repository is the accepted limit). The medium review found three
nits, all fixed: a part of the path that cannot be resolved is refused rather than walked past, two more test cases,
and the CLI tests fail clearly when the temporary directory is inside a repository. Tests: table-driven end to end
(`.git` at or above the directory, a worktree's `.git` file, a symlink into a repository, a directory not made yet,
one that cannot be looked into, a duplicates export, and outside any repository).

Then, at the person's request after talking it over (a guard is worth having before an accident; moving the CSV there
afterwards is a second, deliberate step): `--in-git` to allow a repository, and the same guard for a synced directory
(one holding a synced directory's mark, at or above FILE, or one joined here whose mark is lost), allowed with
`--in-synced`, each flag for its own place only. Its medium review found six nits, fixed: each test case checks its
own refusal, a joined directory with a lost mark is caught through the register, the paths in the message match the
design, the test harness also refuses a synced temporary directory, no errno in the cli, and the help says a synced
directory is one marked for Filo.

## Export IDs that name their device

Asked for by the person on 2026-11-28, after item 9 was merged: a CSV exported on one machine must not be read back on
another, since export numbers are local to one register and only the hash check stood in the way, row by row.
Designed with the person the same day, one topic at a time (plain-number CSVs refused with no transition; the
terminal keeps `Export #18`; the whole CSV refused for another device, mixed devices or none), and built on branch
`csv-include-device-id` in four commits: the design, `internal/sheet` (`ExportCell`, `ReadExport`, `CheckDevice`),
both CSVs writing and reading the new cell, and the `filo update` and `filo delete FILE.csv` wiring with help. No
schema change. Tests: the cell's form (refused: plain numbers, upper case, a device ID with bits past its 16 bytes,
numbers below 1), `CheckDevice`'s cases (this device, another, mixed, none, no rows, a broken quote after another
device's rows), each reader's per-row refusal, and an end-to-end test with two registers (update and delete refused
on the other, a dry run too, the device named once known, mixed and plain-number CSVs refused, nothing recorded or
deleted) checked to fail with the check disabled; and a manual run of `bin/filo` on two throwaway registers.

Its medium review found five nits. Fixed: the device is checked before the CSV is parsed, so a broken CSV from
another device is told as such first; `filo update` of another device's duplicates CSV says to delete it there; and,
the person's decision, the device is named with its ID after its name (two devices of one name, or a name a journal
made up). Left as they are: an old combined CSV that lost a column stays "not a filo CSV" (by its columns it cannot
be told from the removed retention and tags exports' CSVs, which the design calls that), and `CheckDevice` opening
the CSV with fewer wanted columns than the parser (a header splitting both ways under two separators, which no
spreadsheet writes).

## A tag index in a synced directory written by every device

Raised by the person on 2026-11-28, after item 9 was merged: with one writer per synced index, the laptop put away
meant changes made on the desktop never reached the index on the iPad and the phones. Designed with the person the
same day, one topic at a time: every device renders from its own register (the journals and the sync service
already bring it what the others know); the person's idea of one data file per device, merged by Filo or by the
find page, was weighed (merged by Filo it adds nothing the register lacks; merged in the browser it costs the
one-file page and the viewers' limits) and kept in mind should conflict copies become a nuisance. Then: a signed
written file per device, first planned in `.NAME/` and moved to `.filo/written.<device-id>` once the code was read
(the journal's rules, and `.NAME/` stays only pages); today's render rule kept (its own data hash, so no
ping-pong); add, remove and refresh from any device, `take` removed, a removal taken in with this device's pages left
kept as removed there; `filo indexes` naming the last writer and, at the person's request, the synced directory and
the devices sharing it.

Built on branch `indexes-in-synced-dirs` in two slices, each reviewed once (medium):

- **Slice 1, every device writes a synced index**: the design; the written file's format (`internal/journal`);
  adopting another trusted device's files as written (`internal/tagindex`); schema 21 (`writer` to `removed_by`),
  the setting's new values with item 9's read as kept, and `take` gone; publishing and reading the written files.
  Found while testing: a conflict copy of `NAME.html` lands beside it as the person's file, not in `.NAME/` (design
  corrected). Its review found five: a trusted list could name a path outside the index (only the index's own paths
  are adopted now); `remove`'s list left out other devices' pages; the upgrade would have turned a schema-20 local
  forget into a removal for all (it stays local); a written file of another key under this ID is left alone; a line
  long JSON escapes made is split again, and a path listed twice refused. Two more were slice 2's work.
- **Slice 2, removal and the listing**: `·` lines under a table row (`internal/view`); a removal taken in with this
  device's pages left (`removed_by`, reported, never deleting); who last wrote a page and who shares the synced
  directory; the listing, `refresh` refusing a removed index, `add` keeping it again. Its review found four: the
  listing read the main page without checking it is a regular file (a FIFO would block it: `tagindex.PageHash`
  now); an index removed elsewhere stayed flagged once its pages were gone (forgotten at the next import); the last
  writer is the latest of several that wrote the same page; and the design's message gave `~/Sync` where the code
  gives the full path. Left as they are: which device is named among several current removals, `add` of a removed
  index reporting rather than refusing what it cannot replace, the written file listing pages left from a removed
  index (still this device's, safe to adopt if added again), and the short device name in the listing's table.
- **Tests**: the written file's form and refusals, adopting files (and never one outside the index), the setting's
  values old and new, publishing and reading the lists (trusted, untrusted, tampered, retired, another key), a
  removal with pages left, and end-to-end with two devices whose pages and `.filo/` are copied as a sync service
  would: each replaces the other's pages (failing without the other's list), `remove` lists and removes them, the
  listing, and a removal elsewhere with pages left. Not run with a real sync service.

## The command review: how item 45 was built

Agreed with the person on 2026-11-28 as the next item after item 9 ("C": review and simplify the commands, then a
short README), and designed with them on 2026-11-29, one topic at a time: the conventions (POSIX, GNU, clig.dev),
a grouping by area and then by workflow, at most two words a command, the commands used every day at the top
level. The person added three things on the way: `roots remove` (a directory added by mistake had no way out but
the database), trust per journal (a directory synced with another person's device must not let that device decide
elsewhere, and a device untrusted later must stop deciding without having to join again), and the rules every new
command follows (design.md, Commands and scheduling). Names weighed: `dispose` over `delete` (a bare delete could
mean Filo or its register), `retention` over `policies` (other policies may come), `info` for a file or a directory,
`file set|get`, `journal` over `share` and `synced` (Filo neither shares files nor syncs), `duplicates apply` (it
records keep and always as well as deleting); `rules add` by flags (`--directory`, `--name`, `--retention`); `indexes
add|remove DIR` required, its name `--page`; restoring a snapshot named `snapshots restore` when item 43 is built,
not `filo restore`.

Built on branch `improve-commands` in six slices, each reviewed once (medium):

- **Slice 1, the design**, and the rules for a new command.
- **Slice 2, the renames**: dispose, duplicates export and apply, retention (rename, info), rules by flags, info,
  file set and get (a help page of parts, for two subcommands with different flags), journal (with the next step to
  take), indexes, long forms of every short flag, the review stub gone, `filo help` by area. Its review found: `filo
  file` lost its subcommand behind a flag and refused `-h`; a suggested `journal trust NAME` failed for two devices of
  one name (the start of the ID then); a mistyped journal word read as a directory; completion could not keep the
  synced directories first (bash sorts; design corrected).
- **Slice 3, consistency**: the code named after the commands (internal/show became internal/info); `--dry-run` on
  every command that asks; `tags rename` asks before a merge. Its review found two dry runs that still wrote (journal
  remove of an ignored mark, the not-seen snooze) and three older dry runs asking side questions.
- **Slice 4, `roots remove`**: the store's removal in one transaction, a warning component, the command. One commit
  (8482cab) went in with a failing test and an unformatted file, fixed by the next; the checks are chained to the
  commit since. Its review found that ids of the rows removed came back below the journal cursors, so new decisions
  would never have been written (the cursors are lowered); that a file current in another root was forgotten; and
  that a directory inside a root was not named as such.
- **Slice 5, trust per journal**: schema 22 (each device's standing on its journal rows, copied from devices), the
  store's view of the devices in one journal, joining, vouching, importing and index pages per journal, the untrust
  line, `journal trust|untrust|retire DEVICE [DIR]`. Its review found that an untrust did not stop the untrusted
  device's later retire and untrust lines, that its lines arriving after the untrust line were lost, that trusting
  again never reached the other devices (now: a trust line from the device that untrusted it), that the upgrade lost
  a vouched device not read yet, and that a failed untrust line could not be written again.
- **Slice 6, the README**, from 898 lines to about 150. Its review found that it said a daily scan only reads, that
  its synced directory example left out adding the root, and promises worded wider than the commands.
- **Tests**: each rename's help and golden output; the flags each command defines against its help; `--dry-run`
  changing nothing for every asking command; `roots remove` (rows gone, files and journals untouched, cursors, a
  file in two roots, refusals); the schema 22 upgrade; the person's trust scenarios with three registers (their two
  devices; another person's trusted in one directory only; untrusted, then trusted again). Not tested: an untrust and
  a retire read in one run, and lines arriving after their untrust. Not run with a real sync service.

## Splitting the design: how item 31 was built

Agreed with the person on 2026-11-29 as the next item after 45, to cut what each session reads: `design.md` had grown
to 3,342 lines (280 KB), read whole before every change. Built on branch `tidy-design-docs` on the same day, in one
session:

- **The split**: `design.md` keeps its header and "1. Problem and principles", then lists the subjects; each former
  section (the twenty of "2. Settled decisions", and the data model, scan and reconcile, accepted risks) became
  `docs/design/<subject>.md`, its heading the file's title, short names where the heading was long (`sharing.md`,
  `showing-and-setting.md`, `commands.md`). The text was moved with no word changed, checked by a script: every line
  of the old file but the headings appears exactly once in the new ones.
- **The citations**: the Go comments citing `docs/design.md, <Section>` (about 280, a sub-topic kept after a comma,
  some cited without their section and mapped to it) name `docs/design/<subject>.md`, re-wrapped to 120 columns where
  a citation spanned two lines; only comments changed. Inside the design files, a reference to a section now in
  another file became a link to it (about 100; code blocks left alone). The roadmap's references followed;
  `history.md` is left as written, its references those of their time.
- **CLAUDE.md**: the design is the index and the subject files, an item's design moves into its subject's file, and
  the citations name those files. Also, agreed the same day after item 45's single long session: one slice per
  session (save the stopping point and stop), and one review per item, over the whole branch after the last slice.
  The auto-mode classifier refused Claude's edit of CLAUDE.md; the change was written as a patch, and applied once
  the person asked.
- **Review**: none, by the person's choice: documents and comments only, with the checks green on every commit.
- **Also on the branch**: item 47 (retention until an event) noted on the roadmap, not designed.

## The ignore list: how item 48 was built

Asked for by the person on 2026-11-30 from real use: `--ignore` took only names, so skipping one directory skipped
every directory of that name, and the files of a directory ignored later stayed in the register, frozen (never
checked, never marked missing). Designed with them the same day, one topic at a time: one list per root, a name
without `/` matching anywhere and an entry with `/` a path relative to the root, wildcards one part at a time
(`path.Match`, no `**`); `filo roots ignore ROOT ENTRY` removing the registered files the entry newly covers and
asking only when work would be lost; `filo roots include ROOT ENTRY` bringing the files back as new; `--ignore` gone
from `roots add` and `roots set`; overlapping entries allowed with a note; an entry over a tag index's directory
refused. Bash completion of ENTRY was added by Claude in the design commit.

Built on branch `ignore-dirs` the same day, one slice per session, reviewed once at the end (medium):

- **Slice 0, the design**, in `docs/design/roots.md` ("The ignore list") and the subjects that cited `--ignore`.
- **Slice 1, the walk**: entries parsed and checked (`walk.CheckEntry`), names and paths matched one part at a time.
- **Slice 2, the store**: `walk.Ignores` (what the list alone covers); `PreviewIgnore` and `AddIgnore` (the same
  code, the preview rolled back) counting files, retentions, file dates, tags, rules, duplicates decisions and synced
  directories; `RemoveIgnore`; an absorbed root's path entries carried over under its directory.
- **Slice 3, the output**: the warning (the shape of `roots remove`'s, marked, rather than the design sketch's
  unmarked block), the question, `Ignored` and `Included` lines and the overlap notes.
- **Slice 4, the commands**: `walk.EntryCovers` for the notes; a dry run with no work lost (not in the sketch);
  `roots ignore` and `roots include` with help, completion and a golden test; `--ignore` removed. `include` leaves
  out its `Next` line while another entry still covers the path (the design said always; changed by the review).
- **Review findings**, fixed: the names saved before became patterns, so `old[1` failed every scan and `a*` skipped
  far more (schema 23 escapes them; a stored entry with a control character is matched as a plain name); an absorbed
  root whose directory name holds a control character carried over an entry no scan accepted (the add is refused); a
  scan of an ignored or hidden directory registered files no ignore could forget (refused); the work could grow
  between the preview and the removal (refused, "run it again"); "Remove 0 files" when only rules, decisions or synced
  directories were covered; `Included` saying "scanned again" next to "still ignored by"; hints naming `roots set`
  for the ignore list; a rename refusal calling a path entry "an ignored name"; `roots add` noting the carried path
  entries as lost settings.
- **Tests**: entry checks and matching (names, paths, wildcards, escapes); the preview against the removal and every
  kind of work counted; overlaps; the tag index refusal; the schema 23 upgrade; the absorb refusal; a scan refused in
  an ignored, a name-ignored and a hidden directory; the warning and question wordings; golden output of `roots
  ignore`, `roots include` and `roots add` taking in roots. Not tested: a change between the preview and the removal
  by another process (tested in the store with a smaller "shown").

## Faster forgetting: schema 24

Noticed by the person on 2026-11-30, the day item 48 was merged: `filo roots ignore ~ dev`, removing about 800 of
6,500 files, took about 5 seconds. Measured on a test tree of the same size: 0.17 s on a fresh register, 14.3 s
after 20 whole-root exports. Three columns pointing at `files` or `paths` had no index (`export_rows.file_id`,
`export_rows.path_id`, `shared_files.file_id`); with foreign keys on, SQLite looked each deleted files or paths row
up in them by reading the whole table, and `export_rows` gains a row per file with every export. Schema 24 adds the
three indexes: the same run takes 0.16 s (0.49 s on the run that upgrades). Built on branch `performance-fix`, not a
roadmap item. Tested: `TestEveryKeyOnFilesAndPathsIsIndexed`, every column pointing at `files` or `paths` leading an
index in a new register and one upgraded from 23. Left as it was: the columns pointing at `scans` (`files`, `paths`,
`events`, `exports`) have no index either, which slows only `filo roots remove`, the one command that deletes scans.

## Version and releases: how item 22 was built

Filo had no stamped version, and a register's schema version could only be read with `sqlite3`. Designed with the
person on 2026-12-01: the version from Go's build info rather than ldflags (`(devel)` shown as `dev`); semantic
versioning on major 0, the first release `v0.1.0`, a minor version per merged item and a patch per fix; releases
made by hand in the GitHub web UI, with no guard against a documentation-only release; `filo version` and `filo
--version`, a one-word exception to the commands' rule 2; GoReleaser (approved as a pinned tool in the dev
container, not a Go dependency) for tarballs, `SHA256SUMS`, and `.deb` and `.rpm` packages, which the person wants
so other Linux users can try Filo, and perhaps a distribution's repository one day.

Built on branch `version-and-release` the same day, one slice per session, reviewed once at the end (medium):

- **Slice 0, the design**, in `docs/design/releases.md`.
- **Slice 1, `filo version`**: `store.Peek`, a read-only look at the register (never creates, upgrades or locks it,
  takes no snapshot) reporting current, will upgrade, no migration, newer, missing or not a register;
  `internal/version`; `filo version` and `--version`, reusing the view's heading and fields.
- **Slice 2, releases**: GoReleaser v2.20.3 in the dev container; `.goreleaser.yaml` (checked with `goreleaser
  check` and a snapshot release, the `.deb`'s contents inspected; the `.rpm` not inspected, no rpm tools in the
  container); `check.yml` on pull requests and called by `release.yml` on a published release; the actions pinned
  by commit; the README's Install section.
- **Review findings**, fixed: a database directory others can write to was reported as "no register yet" when the
  file did not exist (Open refuses it); a file that is not SQLite failed with an error instead of "not a filo
  register"; a `--db` starting with `~` printed its error without the build lines; completion offered commands
  after `--version`; a test expected today's date for a register made a moment before, failing across midnight;
  the check workflow's path filter left out the files the tests read (the tag index's assets, `testdata/`,
  `scripts/`; the design changed with it). Left as it was: Peek does not check the register's hash algorithm, which
  can only differ along with a schema change.
- **Tests**: each Peek state, the directory unchanged afterwards, a peek beside an open register, the default path
  never created, the refusals (a missing `--db` directory, a directory others can write to with and without a
  database, a symlink); the version from build info; `filo version`'s build lines, schema line per state and
  errors after the build lines; `--version` alone and refusing a command; completion. Not tested at the time: the
  workflows had never run on GitHub and were not linted (actionlint was not run), and the tests had never run on
  macOS.
- **On the pull request**, the first runs on GitHub:
  - macOS's staticcheck reported `inPrivate`, a test hook only the Linux removal uses, unused; it moved to
    `remove_linux.go`.
  - Asked by the person whether the build is deterministic: the binaries were, but the tarballs held `README.md` and
    `LICENSE` with their checkout times and the packages the build time. Every time in a file became the commit's
    date (`.goreleaser.yaml`), and two snapshot builds, the files touched between them, gave identical checksums for
    all twelve files. The design says a release is reproducible from its commit.
  - The tests then ran on macOS for the first time and failed: `filo update` refuses to rename or move without a
    rename that never replaces a file (only Linux's `renameat2` is wired in), bash completion needs bash 4 (macOS has
    3.2), and several tests assume Linux paths (`/var` is `/private/var`) and a case-sensitive file system. One test,
    `TestOpenCreates`, created a register in the runner's real `~/Library/Application Support`, since only Linux
    reads `XDG_DATA_HOME`; the default path's tests now point every OS's data directory into a temp directory. The
    person chose Linux only for now: macOS left the workflows and the release, and macOS support became roadmap item
    50, with what blocks it.
  - Merged with the checks passing on Linux.
- **The first release**, 2026-12-01, was tagged `0.1.0` in the web UI. GoReleaser took it, but Go stamps a build's
  version only from a tag like `v0.1.0`, so the binaries called themselves `v0.0.0-20261201234703-033c70965c8f`. The
  person deleted the release and its tag and published `v0.1.0` on the same commit; its binaries say `v0.1.0`, and
  the files were checked (`SHA256SUMS`, the build info, the `.deb`'s contents and completion file, the files' times).
  The release workflow now stops first unless the tag is `vMAJOR.MINOR.PATCH` (branch `release-followup`); its
  script was tried with bash, the workflow has not run on a release yet.

## Signed releases: how item 51 was built

Installing the `v0.1.0` `.rpm` with zypper warned "Package header is not signed", and nothing in a release could be
checked against anything but its own `SHA256SUMS`. Designed with the person on 2026-12-02 (item 51 never stood in the
roadmap as an item; it was designed and built the same day): a dedicated RSA 4096 release key, made by the person on
the host, its public half `RELEASE-KEY.asc` in the repository and its fingerprint in the README, the private half
only in two repository secrets (`RELEASE_GPG_KEY`, `RELEASE_GPG_PASSPHRASE`) and offline; each `.rpm` signed in its
header and `SHA256SUMS` with a detached `SHA256SUMS.sig`; the `.deb`s and tarballs unsigned (checked through
`SHA256SUMS`); the release workflow stops if a secret is empty; plain gpg, no third-party import action; the
reproducibility promise narrowed to the binaries, tarballs and `.deb`s, since a signature carries its time. A dnf or
apt repository was rejected for now (in the roadmap's rejected ideas). The packages already shipped bash completion.

Built on branch `release-signing` in one slice, then reviewed once (medium), the same day:

- **The design**, in `docs/design/releases.md`.
- **`RELEASE-KEY.asc`**: RSA 4096, sign and certify, expires 2029-12-01, fingerprint
  `3BC3 0ABF CAD6 ED83 4164  8AB5 0C5E DDBE C65A DE78`.
- **GoReleaser**: nfpm signs each `.rpm` with the key file in `FILO_RPM_KEY_FILE` (empty: unsigned); a `signs` entry
  writes `SHA256SUMS.sig` with gpg in loopback mode.
- **The release workflow**: stops before checkout if a secret is empty; imports the key into a keyring in the
  runner's temporary directory, stopping unless it is the private half of `RELEASE-KEY.asc` and its secret half
  reached the keyring.
- **The README**: importing the key for rpm, `gpg --verify SHA256SUMS.sig` before `sha256sum`, zypper beside dnf, and
  a new Uninstall section (each way of installing, and what Filo leaves behind).
- **Review findings**, all fixed: the signing fingerprint was typed into `.goreleaser.yaml`, where a key rotation
  could miss it; the workflow now reads it from `RELEASE-KEY.asc` and hands it over as `FILO_GPG_FPR`, which
  GoReleaser requires. The design's local snapshot command lacked `--clean`, and one of its lines was over 120
  columns. The README said rpm warns of an unsigned package before the key is imported (it warns NOKEY); its
  Uninstall section missed `GOBIN`/`GOPATH` for `go install`'s copy and `XDG_DATA_HOME` for the register, and
  assumed `~/.local/bin` comes before `/usr/bin` in `PATH` (now `command -v filo` shows which runs).
- **Tests**, by hand with goreleaser 2.20.3 and a throwaway key in its own `GNUPGHOME`: `goreleaser check`; a signed
  snapshot, whose `SHA256SUMS.sig` and each `.rpm`'s RSA header signature (extracted by a script, the container has
  no rpm) gpg accepts; a snapshot with `--skip=sign` and no key, unsigned and reproducible; signing without
  `FILO_GPG_FPR` stops with its name. The workflow's scripts tried with `bash -e`: empty and set secrets, the
  matching key, a key that is not `RELEASE-KEY.asc`'s, a garbage secret, a public key only, an agent that cannot
  start. Not tested: `rpm -K`, zypper or dnf on a signed `.rpm`, and the workflow on GitHub with the real key (the
  next release is the first check).

## Restoring a register snapshot: how item 43 was built

Snapshots were taken on every run that writes, but putting one back meant copying files by hand, and they were the
only way back from `filo roots remove` or a bad CSV. Designed with the person on 2026-12-02: `filo snapshots` lists
them and `filo snapshots restore [SNAPSHOT]` puts one back (no argument: a numbered pick, the numbers valid only
within the run; a snapshot named by its time as listed or its file name). It never opens the current register the way
a run does, so it works after a downgrade or with a damaged register; it prepares and checks the copy (upgraded if
older, `quick_check`) before asking; the question shows the counts then and now, the files filo deleted or moved
since (not brought back), and the synced decisions that will come back from the journals (a restore writes no undo
lines); the register it replaces is kept as `filo-before-restore-<time>Z.db`, outside the rotation; and a restored
mark spares the next sync the "restored or copied?" question.

Built on branch `snapshot-restore` the same day, one slice per session, reviewed once at the end (medium):

- **Slice 1, the design**, moved into `design/register-snapshots.md` ("Restoring"), the command named in
  `commands.md`, `roots.md` and `sharing.md`.
- **Slice 2, the store**: `ListSnapshots` (each file's kind and a Peek of it); the schema check split from the
  upgrade so a copy can be upgraded; `PrepareRestore` (the copy `filo-restore.db.tmp` in the snapshot directory, on
  the register's file system, cleaned like a snapshot's temporary file) giving a plan, `Commit` (keep, then rename
  over the register) and `Close`; the restored mark (`Restored`, `ClearRestored`); the sync taking a restored
  register's own lines in without asking.
- **Slice 3, the view**: the snapshot list (numbered when offered), the pick question, the restore plan and its
  outcome, with view-owned types (the view does not import the store).
- **Slice 4, the cli**: `filo snapshots` and `filo snapshots restore` (`-y` without SNAPSHOT refused; two snapshots in
  one second share a listed time, so the time is refused naming their file names), completion, the help page, and
  `filo roots remove` and `filo roots include` naming the restore as the way back.
- **Review findings**, fixed: a failed rename after the register was moved aside left no register (it is moved back
  now); the current register was read and copied immutable when it had a hot rollback journal, which was then
  removed (now read with it, and moved with it when it cannot be copied); an empty database file was not kept while
  its `-wal` or `-journal` held data the swap removed; a file moved twice since was counted twice; a fork met while
  taking a restored register's lines in left the mark set for good, so every run warned and nothing was asked (now
  warned about and left to the question). And, decided by the person, the mark became one per synced directory,
  cleared once a run has read it: before, a directory not mounted at the first run after a restore lost the mark and
  stalled a timer on the question when it came back. Left as they were: the plan's count of synced decisions coming
  back includes directories the current register left (the finding was wrong: the restored register is still joined
  there and reads their journals itself); the swap removes the `-wal` and `-shm` under a reader that takes no lock,
  such as completion (the person accepted the risk).
- **Tests**: the snapshot kinds and the listing (a directory missing, not filo, unreadable); each prepare state (an
  upgrade, a snapshot too old or newer or not filo, the current register newer, damaged, empty, with a WAL or a hot
  journal, locked) and that a prepared restore closed without committing changes nothing; the commit (a WAL's
  commits kept, a damaged register moved, a hot journal moved with it, no register, a failed rename); the marks;
  the view's list, pick, plan and outcome; end to end, listing without opening the register, restoring by time, file
  name and pick, the refusals, a damaged register, completion, and the sync after a restore (lines taken in without
  asking, a directory away at the first run, a fork). Not tested: a snapshot from before schema 14 (a new device), a
  snapshot that fails `quick_check`, and completion with `--db=PATH`.

## Tag key definitions: how item 49 was built

`filo tags` was cluttered by keys whose values differ from file to file (`invoice`, `period_from`), and the clutter
made the person hesitate over what to tag. Designed with the person on 2026-12-03: each `key:value` key has a
definition, a type (date, string, list, unknown) and once or several values per file, deduced from the key's first
values and never declared first; a value that does not fit is refused where it is typed, and kept and reported when it
arrives untyped (the journal, copies); `filo tags` shows a date or string key on one line and a list key value by
value; `filo tags info|set|add|remove KEY:` show and change a definition; the journal shares every definition, two
devices deducing a key's type apart making it unknown; a date or string key on the find page opens to a search box.
Range search was split out as item 52 (searching by period). A principle came with it (`design.md`, principle 7):
every feature is shared through the journal.

Built on branch `tag-definitions` from 2026-12-03 to 2026-12-04, one slice per session, reviewed once at the end
(medium):

- **Slice 1, the design**: the principle, item 52, and the design moved into `design/tags.md` ("Tag key
  definitions"), with its parts in `sharing.md`, `tag-index-pages.md`, `commands.md` and `bash-completion.md`.
  Settled then: mixed values in a key's first command make a string; a key renamed to a key no file has takes its
  definition; `filo tags set` on a key no file has defines it ahead; unknown is never set. The person accepted that
  after the upgrade every key browsed by value is a string until set to `list`.
- **Slice 2, the store**: `internal/tags` types and `Deduce`; schema 25 (`tag_keys`, `tag_key_values`; the upgrade
  deduces, a mix being unknown); every tag write deduces a new key's definition and drops a deduced one with the key's
  last value; a key rename moves its definition. No change-history table: the journal compares definitions by state,
  as policies.
- **Slice 3, checking**: `tags.Check` (only values a file gains are type-checked; once is refused only when a file
  would have more values than it had; an unknown key is still once-checked); `TagFiles`, `filo update`'s rows and
  `filo tags rename` refuse what does not fit, and `filo tag` lists each value's problem, then each file's.
- **Slice 4, the commands**: `filo tags` (a key on one line with its type, several, a date key's range and a count of
  what does not fit; a list key value by value), `filo tags info KEY:`, `filo tags set|add|remove`, the view's
  indented table row and range, help and completion (a list key's values not allowed yet offered to `tags add`).
- **Slice 5, the journal**: settings `tagkey:`, `tagkeyseveral:` and `tagkeyvalue:`, global as policies; a deduced
  definition taken in while no file here has the key is held until the journal removes it; type disagreement is
  unknown, once against several is several; two values of a once key given on two devices are a conflict on the
  file, ended by removing one or making the key several; `filo info` and `filo tags info` show both.
- **Slice 6, the find page**: each key's type in the tag index's data (and its hash); a date or string key opens to a
  search box offering nothing until something is typed, at most 20 values, a date key newest first. Checked with Node's
  fake DOM only, not in a real browser.
- **Review findings**, fixed: `JournalKeySeveral` and `JournalKeyValue` wrote to a stale deduced definition (its last
  file disposed of), reporting a change the next tag write dropped; a type from another device given to such a key
  made a new definition, once with no allowed value, while its several and value settings were already seen, so the
  device then published once as its own (now a definition new here gets its several and allowed values as in effect);
  `filo tags` said "2 values do not fit its key". And, decided by the person: `filo tag` registered a new file before
  checking its tags, so a refusal said "Nothing was changed" after the register had changed. It now checks first
  (what was typed, against the definitions alone); a new file's copies' tags are untyped arrivals, so a once key they
  give a value already takes the typed one too, both kept, and `filo tag` flags the file. Left as it was: a key that
  first arrives through copies is deduced from their values (as designed).
- **Tests**: deducing and checking (dates, mixes, once and several, unknown); the upgrade; definitions kept, dropped
  and moved by tag writes, dispose and rename; refusals by `filo tag`, an update's row and `filo tags rename`, and
  `CheckTags` before a file is registered; the listing, `tags info`, `set`, `add` and `remove` end to end, with
  completion; the journal (every part shared and not written back, held definitions, disagreement, the once
  conflict, a type over a stale definition); the find page's search box with `node --test`. Not tested: the upgrade's
  first publishing on its own (publishing compares state, so deductions go out at the first run), and the find page in
  a real browser.

## The design's examples as golden output: how item 30 was built

The design's output examples had drifted from the app (`filo roots`, the help overview, quotes in `filo rules`), so
"the design matches the app" was a hope, not a check. Designed with the person on 2026-12-05: every fenced block under
`docs/design/` without a language tag is output, and its lines appear in order, contiguous, in one golden file (a `…`
line stands for any number of lines, trailing spaces are ignored); every other block gets a language tag. No opt-out.
The person also chose to enforce, not only write down, that every command has golden output ("otherwise we are just
creating tech debt"): rule 7 of a new command in `design/commands.md`.

Built on branch `test-design-outputs` on 2026-12-05, one slice per session, reviewed once at the end (medium):

- **Slice 1, the design and the examples**: the rule in `design/terminal-output.md`; goldens for a duplicates export
  with no groups and the report's rules lines; the examples of terminal output and directory rules corrected; 23
  mock-ups elsewhere in the design (tags, indexes, info, file set, find, roots ignore) rewritten as excerpts of their
  golden output.
- **Slice 2, every command**: the older goldens (dispose, report, update, duplicates apply, info, indexes remove)
  show their commands as `$ filo …` lines; new goldens for retention add, file get, version, completion bash,
  snapshots and snapshots restore, device, device name and device new, the journal commands, and an index refused
  where a file that is not Filo's has its page's name; the last four design blocks rewritten from them;
  `TestDesignExamplesAreGoldenOutput`, then `TestEveryCommandHasGoldenOutput` (commands read from `help.go`; a
  non-help golden with no `$` line fails too).
- **The journal's device order**, decided by the person while writing `journal.txt`: `filo journal` listed devices by
  their random ID, so the test made new IDs until the desktop sorted after the laptop. It now lists this device first,
  then the others by name (the ID only for a tie), as the other device lists do; the loop was dropped.
- **Review findings**, all fixed: a group command (`filo snapshots`) counted as shown by a subcommand's line; the
  example parser dropped a fence never closed, read a ```` block out of step and ignored tab indentation; and
  `TestVersionGolden` failed if it ran over midnight (`TestInfoGolden`, on `main` before, has the same race and was
  left alone). Asked by the person after the review: a full run fails on a golden file that no test compared, so one
  left behind by a removed test does not count as coverage.
- **Tests**: the example matcher (excerpts, gaps, order, trailing spaces) and parser (tags, indentation, fences
  longer than three, an unclosed fence, tabs); every design example against the goldens; every command in `help.go`
  as a `$` line; no orphan golden (checked only on a whole, passing run off Windows); `journalOrder`.

## Notes on decisions

Short notes taken out of `design.md` on 2026-11-17, by the section they were in.

### Lifespan

- Decided 2026-11-12, replacing the review queue, review dates, actions and retain-until floors of 2026-11-11.

### Register snapshots

- Rotation reworked 2026-11-13 from a first draft that kept only the newest three of the day, which was fragile around
  midnight.

### Roots

- Root settings (2026-11-12): until then they were flags on each scan, and a scan without `--include-hidden` quietly
  left hidden files unchecked.

### Exports

- Every export scans first: decided and built 2026-11-16.
- An existing `-o` FILE replaced after asking: decided and built 2026-11-16; until then an existing FILE was refused.

### Retention CSV

- `filo update` used to have an "already imported" rule, which silently ignored a re-edited row; it was dropped on
  2026-11-12.
- The second shape of the retention CSV (decided and implemented 2026-11-12, schema version 5) replaced the single
  `keep_until` input of the first shape.
- Past dates accepted since 2026-11-12; the update used to refuse a date not after today.

### Named retention policies

- Settled with the person one topic at a time on 2026-11-16 (it had been a proposal in Open questions since 2026-11-13).
  Built on branch `retention-policies` in four slices (see the build log).

### Directory rules

- Settled with the person one topic at a time on 2026-11-16 (it had been in Open questions since 2026-11-13). Built on
  branch `directory-rules` in four slices, one PR for all of them (see the build log).

### Disposal

- Decided 2026-11-12, implemented 2026-11-13. It replaced the earlier plan of a quarantine, holds and several checks at
  the moment of acting.

### Duplicates

- Designed 2026-11-13/14; redesigned 2026-11-16, built 2026-11-15/16. On the real home directory the report found 297
  groups, 605 files.
- The export's backups line first said "lists the exclusions" and "always ends with"; changed on 2026-11-15: a list
  repeats `filo duplicates`, and a line on every run stops being read.
- The report's line "N copies marked for deletion" (first design) went with the redesign.
- The report line was "not counted: … 1 set of records (filo duplicates)", which did not say counted as what, and
  "records" was never explained (changed 2026-11-16).

### Commands

- `filo show`, `set` and `get` (2026-11-20/21) replaced roadmap "Later b, setting dates in place", whose open question
  (a command, the UI, or both) was answered for the command line. A bare `filo FILE` was considered and not taken: a
  file named like a command would be guessed at.
- Reshaped 2026-11-12: `review` and its subcommands `set-date`, `export` and `import` were replaced by `export lifespan`
  and `update`; "update" says that only existing files change, which "import" did not. `export lifespan` was renamed
  `export retention` the same day: the CSV's word names what is set in it, and the lifespan CSV became the retention CSV
  (package `internal/retention`). `restore` was dropped the same day.

### Terminal output

- The first design's escaping writer, `safeText` (2026-11-13), was retired when the terminal output components were
  built (2026-11-15/16).
- Designed 2026-11-15, one topic at a time from mockups. Before it, the output worked but read badly, `filo update` and
  `filo delete` most: an absolute path on every line, refusals as dense one-line messages on stderr (`filo: d.csv line
  7: /long/path: group 3 of export 4: reason`), summaries in whatever order the code reached them, no visual weight and
  no consistent next step. Built command by command: `delete`, `update`, `report`, `scan` and `roots`, then `export` and
  help.
- Before 2026-11-15 the help was hand-wrapped at about 115 columns, and one paragraph was a single 216-column line.
- An error with a newline was first designed as "split at newlines"; changed on 2026-11-15 after the code review found
  that let a name forge a line.

## Tech health: how item 53 was built

Raised in a review of the code's health on 2026-12-05, before item 47 was started: the register's `events` table had
no index for its lookups by file and by scan and SQLite had no statistics; the tests slept about 10 seconds for
snapshot names to differ; deleting a file that changed or could not be read was tested only against a fake register;
some exported code was unused; the parsers of untrusted input were not fuzzed; the tests never ran with the race
detector; and CI checked neither for known vulnerabilities nor for an untidy `go.mod`. Items 32 (history.md
append-only) and 33 (short roadmap items) were folded in. During the work the person asked for two more kinds of
cleanup, both done in the item rather than left for later: logic out of `internal/cli`, and command-line code (layout,
hints) out of the lower layers. What Filo does did not change, apart from the few wordings noted below.

Built on branch `tech-health` on 2026-12-05, one slice per session, reviewed once at the end (medium):

- **Slice 1, the docs**: the item on the roadmap, first of the next three; its design in `design/data-model.md`,
  `design/register.md` and `design/releases.md` (and `design.md`'s stale "schema version 22" fixed); `CLAUDE.md`'s
  current state shortened, with items 32 and 33 as rules.
- **Slice 2, the store**: schema 26, `ix_events_file` and `ix_events_scan`; `SeenSince` steered to the file index
  (`+e.scan_id`; on 200,000 events in one scan, 33 ms by the scan index, 0.1 ms by the file); query-plan tests and a
  large-register benchmark; closing a register opened for writing runs `PRAGMA optimize`. Benchmark, `benchstat`
  over 10 runs, `main` (f45a30f) against the slice: a file's events seen since a scan 37.8 ms to 83 µs, a scan's
  events 13.2 ms to 18 µs, allocations unchanged; `EntriesIn` 1 to 5.6% slower, most likely run-order noise (it
  reads only paths; not checked). Decided by the person: no baseline file in the repo (it is machine-specific and
  goes stale); compare by benchmarking `main` again each time.
- **Slice 3, the tests**: `store.SetClockForTest` names snapshots (on close and before an upgrade), so the CLI's
  snapshot tests step a clock and no test sleeps (they take 0.44 s); store tests for a delete run (deleted, changed,
  unreadable, `Finish`); an end-to-end `filo dispose` that catches an edit keeping size and mtime by its hash, and
  refuses a file it cannot read (exit 1, flagged until a scan, then deleted).
- **Slice 4, fuzzing**: targets for the sheet and its export cells, the tags cell (a `GuardCell` round trip), the
  combined CSV, and a journal line and its paths. Each was fuzzed by hand for 20 to 60 seconds; nothing found.
  `ReadExport` accepts `+1` and `01` as an export ID (harmless; not asserted).
- **Slice 5, dead code and tooling**: `Pending.Rel`, `DirGroup.AbsDir` and `walk.Problem.Error` removed, then five
  functions only tests called (their tests now call what the code calls), found with `deadcode`, installed as a
  one-off and never in `go.mod`; `make check`; CI runs `go mod tidy -diff` and `go mod verify`, `govulncheck` and the
  tests with `-race` (about 5.5 minutes; all passed locally, the workflow untested on GitHub until the PR). Decided by
  the person: no Dependabot.
- **Slice 6, logic out of the CLI**: the person's rule, now in `CLAUDE.md`'s Layout: if a thick client or a web
  server replaced the CLI, whatever it would have to copy belongs in an internal package. `duplicates apply`'s check
  and carrying out went to `internal/duplicates`, the check for devices not seen lately to `internal/share`.
- **Slice 7, the sweep** (the rest of the CLI, done in the item at the person's word): decisions moved to
  `internal/share` (shared decisions, rules above a synced directory, the journal after a scan and a restore,
  scanning every root, the index list), new packages `internal/export` (writing an export, checking and reading a CSV
  given back), `internal/locate` (what a typed path names) and `internal/tagging`, and smaller moves into
  `dispose`, `duplicates`, `tagindex`, `store` and `info`. Left in the CLI on purpose, as wording or argument
  parsing: the overlap notes, the journal's next steps, filters, scan-first and completion.
- **Slice 8, the reverse**: command-line code out of the lower layers. Rendering moved out of `report`, `info` and
  `find` into the CLI (`report.PolicyAttention` returns a need the CLI words); `internal/complete` moved under
  `internal/cli`. Hints: designed in `design/terminal-output.md` first; a new `internal/next` (a step as a value,
  `next.Error`, `next.Reason`), the CLI's one table of wordings, and some 70 sites in 15 packages converted, the
  store, share, file set, dispose, duplicates, reconcile, export, locate and tagging in turn; then
  `TestNoHintsOutsideTheCLI`. Wording changed on purpose: the schema 7 upgrade note became two warnings; the
  hidden-file rename refusal says "by filo" (was "by filo update"); "no copy to keep could be checked" gives its scan
  hint once, after the parentheses. Found on the way and fixed: removing a policy only rules used said "used by 0
  files".
- **Review findings**, all fixed: a move's mkdir error lost its scan step; `export.CheckDevice` named the command
  itself (`filo %s it there`); the guard missed a command named through a format verb; `tagindex.Add` no longer
  revived the last removed index that matched (fixed; untested). And, a design question put to the person: plain
  words for Filo's own actions ("export again", "it needs a new retention", "add it as its own root", "scan the root
  first", "remove the rules first", "retire it from another device") stayed text in about 20 sites. Decided: they are
  next steps too, advice about the data stays text; `design/terminal-output.md` says so, "export again" always follows
  "; ", a combined-CSV row's reasons give the step once at the end (`next.Join`), and the guard also fails on
  "export again".
- **Tests**: the indexes' query plans and the benchmark; delete runs in the store and end to end; four fuzz targets;
  the moved logic's own unit tests in its new packages (duplicates apply, devices not seen, locate, tagging, export);
  `internal/next`, the CLI's wording of every step, and the plain steps of the store; the guard. Not tested: the CI
  workflow before its first run on GitHub, and `tagindex.Add`'s revival.

## Item 26, telling a terminal from a character device: already fixed

2026-12-05. Roadmap item 26 said a question was asked whenever standard input was a character device, so `filo dispose
</dev/null` asked, and that a real check needed `golang.org/x/term`. The bug had been gone since 2026-11-15 (5ff3016,
the terminal output components): `canPrompt` asks only when stdin's window size can be read (`view.Size`, the
`TIOCGWINSZ` ioctl through the standard library's `syscall`), which fails on `/dev/null`, so it says there is no
terminal to ask in, and no dependency was added. The item, and the design's line describing the bug, had not been
updated. Branch `terminal-check`: the design now says what is built, `TestRealTerminal` pins the check (`/dev/null`, a
file, a pipe, a buffer) and `TestDisposeFromDevNull` runs it end to end (it fails against the old mode-only check), and
the item is removed. No code changed, so no review was run.

## Item 25, paths in reasons as parts: how it was built

2026-12-05, branch `note-paths`, one slice and one review. The bug: lists of refusals and skips shortened the paths in
a reason by searching its text for the heading's root, so a path holding ` ROOT/` was cut twice (a directory `a `
holding the root's own path, `ROOT/a ROOT/sub`, read `a sub` in a skip from `filo dispose`, and a symlink's target was
rewritten too). Designed in the session it was built (the person agreed to a `%p` placeholder over building each
reason from a list of parts); the design went into `design/terminal-output.md` first, with one change while writing
it: other values are `%s` and the template is split when the reason is made, so a value holding `%p` is never read
as one.

- **Built:** `next.WithPaths`, `next.Path` and a reason's parts (behind a pointer, so `== next.Reason{}` still works
  at its 30 sites; `Text` stays whole, paths in full), `next.Cat`, and neighbouring texts merged into one part (with
  a fix on the way: a `%` before a UTF-8 character was turned into a rune). The reasons holding paths in `dispose` (a
  directory on the path that changed, is a symlink or is no longer a directory; the kept copy) and `duplicates` (a
  copy moved since the export, now a root and a path rather than `OtherPath`; the kept copy that does not last as
  long; the copies to keep that could not be checked). `view.Reason`, shown through `Path` (a root itself in full,
  not `.`), rows collapsing on the whole reason; the CLI's `reasonOf`; `view.shorten` removed.
- **Review findings** (medium, one round), all fixed: select-mode results still showed their reason in full
  (`ResultWhy`); a symlink's target, passed as text, lost a trailing space (now a path in no root, escaped as a name);
  "Directories not removed" showed full paths once the text was no longer shortened (`PruneDirs` returns reasons with
  their path); `==` on reasons with paths is never true, which the comment now says; and one found from before the
  item, a refusal with no path in a CSV mixing exports lost its `export #N: `.
- **Tests:** `next` (markers, `%p` inside a value, `%%`, a lone `%`, missing values, `Cat`, `Join`, `Prefix`);
  `dispose` and `duplicates` (each reason's parts, an unremovable directory); `view` (relative, other root, the root
  itself, no root, escaping, collapsing, text never shortened, `ResultWhy`); the CLI's export prefix; and
  `TestDisposeReasonPathsNotRewritten` end to end, which fails on the code before the fix. Tested on Linux only.

## Item 9d, getting the snapshots off the machine

2026-12-05 to 2026-12-06, branch `snapshot-backups`; docs only. A section of `design/register-snapshots.md`, "Getting
them off the machine", linked from its opening: a snapshot is a finished file (written as `….db.tmp`, flushed,
renamed), so standard tools can copy it, unlike the live database, and `*.tmp` is left out; a one-way synced directory
(a Syncthing Send Only folder here, Receive Only there) or the machine's own backup; each device's snapshot directory
stays its own, since a snapshot's name holds only its time (rotations pruning each other's, collisions, a restore
picking up another device's register); and restoring from the copy through `filo snapshots restore`. The item went
from the roadmap and its contents list, its Documentation group now empty, and the Filo directory's rejection points
to the design for it. No code changed, so no review was run. The branch was parked while item 25 and the roadmap's
contents list were merged first, then took `main` in by a merge.

## Retention until a trigger: how item 47 was built

The person keeps some files until something happens rather than until a date (the car's papers until the Prius is
sold, terms and conditions until a newer version is sent), each file for its own period after it. Proposed on
2026-11-29 and designed with the person over the night of 2026-12-05 to 2026-12-06, one topic at a time: a trigger is
a named record the person confirms, never detected; it sits beside retention, not inside it (its own `trigger`
column, `NAME` or `PERIOD after NAME`, after the person rejected `RETENTION after TRIGGER` in the retention cell); a
file is a candidate at the earlier of its retention date and its trigger's fired date plus the cell's period; a
waiting trigger ends nothing, and a file kept only by one is *waiting*, a decision, not *undated*. An early design
with *happened* and *called off* states, an expected date and a pending flag was replaced the same night by two
states (*waiting*, *fired*), a review interval and a next review the person answers, and `filo triggers remove` in
place of calling off. Shared like a policy, and a conflict never makes an end sooner. C5 became C7, still one item.

Built on branch `retention-trigger` on 2026-12-06, one slice per session, reviewed once at the end (medium):

- **Slice 1, the design**: `design/triggers.md`, new, with its parts in `lifespan.md`, `retention-csv-columns.md`,
  `tags.md`, `showing-and-setting.md`, `duplicates.md`, `disposal.md`, `scan-and-reconcile.md`, `sharing.md`,
  `commands.md` and `bash-completion.md`, and the `triggers` group in CLAUDE.md. Settled then: CSV order retention,
  trigger, keep_until; `file set --trigger|--no-trigger`, `file get --trigger`; a policy with no value and a waiting
  trigger is *undated*; a future `--fired` refused; a CSV that lost its trigger column refused; how copies with
  triggers count in duplicates; each device keeps its own description and review interval in a disagreement.
- **Slice 2, the store**: schema 27 (`triggers`, `trigger_changes`, `files.trigger_id` and `trigger_after`,
  `export_rows.trigger`, `reviews.trigger`; the upgrade only adds); `workOutKeepUntil`, the one place an end is worked
  out again, used by policies too; status *waiting*; trigger records and their history (add, description, review,
  fired, next, rename, move, remove, auto-removed). Decided by the person on the way: a trigger merged into another is
  removed, unlike a policy merge.
- **Slice 3, the cell**: the trigger cell in the combined export and `filo update` (a new name creates a waiting
  trigger, listed in the question; an untouched half keeps what is stored), the CSV's trigger column, `filo file set
  --trigger|--no-trigger` and `filo file get --trigger`. The list filters (`--waiting`, `--due`, `--fired`, combined as
  or) were agreed in this session and written into the design.
- **Slice 4, the commands**: `filo triggers` (the list), `add`, `info`, `set` (`--fired`, `--next`, `--description`,
  `--review`, one change per call; a fire or a merge asks only when a file's end moves, taking a fire back always
  asks), `rename` (into an existing trigger is a merge) and `remove`; help, completion of names and of `DATE|PERIOD`,
  the golden output. No new view component.
- **Slice 5, reminders and auto-removal**: the report counts the files waiting and flags the triggers due for review;
  `filo dispose` flags them at its end; `filo dispose` and `filo duplicates apply` remove a fired trigger whose last
  file they deleted, with a line. Found missing from slice 2 and added: the report's count of waiting files.
- **Slice 6, sharing**: settings `trigger:NAME:fired|next|review|description`, written to a journal only once a file
  in that directory uses the trigger; a `trigger-move` fact; the file's trigger cell a file decision (none wins, then
  the later end, waiting latest); a publish cursor for trigger changes; every review row records the trigger cell;
  `filo triggers` says where a fire applies and `info` shows a disagreement. Found on the way and fixed: a policy move
  taken from the journal left its review rows to be published again as this device's own decisions.
- **Review findings**, fixed: the duplicates part of the design had not been built (copies now carry their trigger,
  the retention rule across copies counts a trigger, the duplicates CSV has a trigger column); `trigger_changes` had
  no index for the last change of a trigger (added, with a query-plan test); a journal's dates are stored trimmed, as
  checked; a policy with no value counted as no policy in update's preview; `filo info` did not show a file's trigger;
  the decisions in `filo triggers set`'s preview were moved from the CLI into the store. Left as they are: a future
  fired date from another device's journal (it only makes ends later), and an old CSV without the trigger column (the
  refusal already says to export again).
- **Tests**: schema 27 and the upgrade; a file's end and status with a trigger waiting, fired, taken back, merged and
  removed; the previews; the cell in export, update and `file set`; every `filo triggers` subcommand end to end, with
  the golden list; the reminders in report and dispose; auto-removal in dispose and duplicates apply; duplicates
  across copies with triggers; sharing (fields, the cell, removal, moves, each conflict's safe side) in `internal/share`
  and end to end over two registers sharing one directory. Tested on Linux only, and not on two real synced devices.

## The dates a file covers: how item 52 was built

Item 52 began as "Searching by period", a `period:` tag to find a bill by the month it is for. Designed with the
person on 2026-12-06 as a field of the file instead, `covers`, since the dates a file covers also feed its retention:
a period counts from the later of its `file_date` and the end of its cover (a policy schedule for 2026 kept 7 years
is kept 7 years after 2026 ends, not after the day it arrived). A cover with no end (`2026-12-06..`, terms and
conditions in force) makes a file *in force*: a period gives it no end until the cover is closed. Decided in the same
session: the CSV's `keep_until` cell reads `in force`; a `covers` journal line is format version 2, so an older build
stops rather than skip it and end a file too soon; in a conflict the later end wins, a cover beating none. C5 became
C7. Two items came out of the discussion: 54 (files that change) and 55 (reviewing files in force).

Built on branch `covers-dates` on 2026-12-06, one slice per session, reviewed once at the end (medium):

- **Slice 1, the design**: `design/covers.md`, new, with its parts in `lifespan.md`, `retention-csv-columns.md`,
  `showing-and-setting.md`, `finding-files.md`, `tag-index-pages.md`, `duplicates.md`, `scan-and-reconcile.md`,
  `sharing.md` and `commands.md`; `design.md` corrected to name schema 27, as built.
- **Slice 2, the parser and the store**: `internal/covers` (a WHEN read from a year, a month, a day, a range or an open
  end, written back in its shortest spelling, and overlap); schema 28 (`files.covers_from` and `covers_to` with a
  `CHECK`, `export_rows.covers`, `reviews.covers`; the upgrade only adds); every place a `keep_until` is worked out
  counts the cover; status *in force*; the retention rule across copies with a copy in force.
- **Slice 3, the cell**: `keep_until` reads `in force`; `filo file set --covers|--no-covers`, `filo file get
  --covers`; the CSV's `covers` column after `file_date` (a CSV that lost it is refused); every review records the
  cover; `filo info`'s covers line and words for *in force*; `filo dispose`'s retention question and reply; `filo
  update`'s summary. Clearing the cover a period counts from, on a file with no `file_date`, is refused.
- **Slice 4, finding**: `filo find --covers WHEN` and `--no-covers` (a file's hard links are one file: any link's
  cover overlapping finds it, `--no-covers` only if none has one); the report's line of files in force.
- **Slice 5, sharing**: journal format version 2 read, version 1 still written unless a line needs 2; a cover is a
  file decision (a v1 `covers` line, or a spelling not the shortest, is refused); the safe side of a conflict of dates,
  retentions or triggers counts the cover (before, a retention conflict on a file in force cleared it).
- **Slice 6, the find page**: each file's cover in the page's data; a Covers box under Directory, a chip, `#covers=`,
  the counts and suggestions narrowed by it, and the row's `covers 2026-10`. Then, decided by the person: `filo find`'s
  terminal rows show a file's cover too; and a gap of item 47 found in slice 5, seeding a synced directory without
  each file's trigger cell, fixed on this branch.
- **Review findings**, fixed: the index on a file's cover served no query (`filo find` selects after reading its rows),
  so it was dropped from schema 28 before release; the policy list counted files with a cover as needing a
  `file_date`, and removing a policy cleared such a missing file's retention while keeping its `keep_until`; in a
  journal conflict of dates no date won outright, which with a cover could end the file sooner; `filo roots remove`
  and `roots ignore` did not count covers among the decisions they forget; `filo dispose` decided in the CLI whether a
  new retention left a file in force (now `store.RetentionSet.InForce`).
- **Tests**: `internal/covers` (every spelling, the shortest form, overlap); schema 28 and the upgrade; `keep_until`
  and status with a cover, closed, open and closed later; copies; the cell in export, update, `file set` and dispose;
  find in the store, `internal/find` and end to end with golden output; the report's count; sharing (the version, the
  decision, each conflict's safe side, seeding) in `internal/share` and end to end over two registers sharing one
  directory; the find page's script with `node --test`. Tested on Linux only; the find page not in a real browser
  (only node's fake DOM), and its WHEN parser mirrors Go's by a parallel table of cases, not a shared test.

## The README as a tour: how item 56 was built

Proposed by the person on 2026-12-06: the README's Quick Start showed only the CSV route, so a newcomer worked in bulk
before knowing what a retention or a tag does. Designed with the person the same day: the README is read to decide
whether to download Filo, so it runs intro, a tour with real output, the promises, Install, then synced directories,
the data and scheduling, and Uninstall. Linux only, as built today (the macOS lines went out; item 50). The tour adds
`~` as a root and reads the report, gives one file a date and a retention, tags and finds, names a retention policy,
sets a trigger, does many files at once through the CSV, disposes, and adds a tag index (with screenshots), then
lists the rest (rules, covers, duplicates, synced directories, snapshots, help). No directory rules in the steps.
Decided in the same session: real names out of every example on the branch (not `history.md`): Acme Energy, ZAP,
Volta and Riverside Water for the companies, `car-sold` "when the sale of the car is confirmed" for the trigger.

Built on branch `simplify-readme` on 2026-12-06, in two slices, reviewed once at the end (medium):

- **Slice a**: Chromium and a font in the dev container, for screenshots of a page; the trigger example became
  `car-sold` (the tests' own second trigger `car-sale`); the invented company names in docs, help and tests (`*gas*`
  became `*energy*`, the gas safety certificate an energy performance certificate). Split by subject, not docs then
  tests, since the design's examples are golden excerpts and must change with the tests to stay green.
- **Slice b**: a note on item 29, at the person's request (a `=HYPERLINK` cell to investigate); `TestReadmeTour`,
  which runs the tour in order on an invented home directory into `testdata/readme-tour.txt`, with README.md read by
  `TestDesignExamplesAreGoldenOutput`; the README rewritten, with `docs/images/index-desktop.png` and
  `index-phone.png` made by replaying the tour with `bin/filo` on a scratch tree and Chromium headless (900x760 and
  390x780; no script for it).
- **Review findings**, fixed: the tour test replaced every occurrence of today's date, so it would fail on a day that
  matched a fixed date in the tour (now only the scans' dates); it did not mask scan durations, so a slow run could
  fail; it rewrote the home directory to `~` everywhere, hiding that the Next line after `filo export -o` prints the
  path in full (as the design says; the golden now shows `/home/you` there); the README told the person to copy a
  snapshot in by hand instead of `filo snapshots restore`; the design note on the README carried a date. Left as
  they are: the item 29 note on this branch and its detail (the person's request, a list of what to check, not a
  design), and the default database path not run by the tour (it comes from the process's environment, which a test
  does not change; `TestDefaultDBPath` covers it).
- **Tests**: `TestReadmeTour` and the README in `TestDesignExamplesAreGoldenOutput`. Tested on Linux only; the
  screenshots were checked by eye, and the Chromium install in the container was untested when committed.

## Links in exports: how item 29 was built

Raised as a note on 2026-12-06, during item 56, at the person's request: a cell in the export that opens the file,
to check copies and fill in rows with a click. Agreed the same day: a `link` column after `name` in every export
that lists files (the combined CSV and the duplicates CSV), always there, display only; an `.ods` export was
deferred (see the roadmap's deferred improvements). Checked in Calc on 2026-12-06, before building: the link works
only when "Evaluate formulas" is ticked in the Text Import dialog (otherwise the cell shows the formula as text);
Ctrl+click then opens the file without a question; `;` and `,` both work as the separator; a percent-encoded `"` in
the path works; and a display cell escaped by the formula guard (`'=1+1`) stays text with the option ticked.

Built on branch `export-links` on 2026-12-06, in one slice, reviewed once at the end (medium):

- **Slice**: the design in `design/retention-csv-columns.md`; `sheet.Link`, the `=HYPERLINK` cell with the path
  percent-encoded but for `/` and the unreserved bytes and a fixed label; the column in `sheet.FileCells`, so both
  exports have it, with the help, the README and the tests' expected CSVs.
- **Review findings**, fixed: the dated Calc check was in the design (now here); the separator was `;`, which
  Excel and the others reject in an English locale, so it is `,` (Calc takes both; `;` had been kept as Calc's own
  in every locale, which matters less than the other spreadsheets for the one person using Filo); a click opened any
  file through the desktop, so a program, script or `.desktop` launcher in an untrusted directory could run: a
  file with an execute bit, not a regular file, or whose permissions cannot be read now gets a link to its
  directory, labelled `directory` (decided with the person); a line in the design on absolute paths (a relative
  link breaks when the CSV moves) and on very long ones (percent-encoding makes a non-ASCII name three times longer
  or more, past what some spreadsheets open); no test checked the duplicates CSV's link cells; `setNow`'s doc comment
  had ended up on a new helper. Left: macOS's spreadsheets, a bullet on item 50.
- **Tests**: `TestHyperlink` (the encoding), `TestLink` (a plain file and a symlink to one opened; an executable,
  one executable by others only, a symlink to an executable, a directory and a missing file get the directory),
  `TestFileCells`, the duplicates `TestWriteCSV` link cells, and the link cells in the end-to-end exports (files,
  covers, triggers, duplicates). Tested on Linux only; the `,` separator and the directory link were not checked
  again in Calc after the review.

## CSV columns and a deleted copy's tags: how item 58 was built

Found in use and agreed with the person on 2026-12-07, in a design session; built at once as item 58, never on the
roadmap (it took the free third place of Next three). Four changes: the combined CSV's columns in the order they are
filled in (`conflict, link, file_date, name, retention, tags, covers, trigger, directory, modified, size, keep_until,
export, id`); the duplicates CSV's in the order a copy is chosen (`group, copies, action, link, directory, name,
keep_until, modified, size, export, id`, with `file_date`, `retention` and `trigger` dropped: `keep_until` shows
which copy lasts longest); a copy `filo duplicates apply` deletes gives its tags to every copy kept in its group (the
person's call, since the duplicates CSV shows no tags); and `filo help tags` points to `filo tag` and `filo untag`.
Two more points of the same session, on `filo triggers set`'s flags, are a separate item, not on this branch.

Built on branch `csv-columns` on 2026-12-07, in four slices, reviewed once at the end (medium):

- **Design**: `lifespan.md` ("Columns"), `retention-csv-columns.md`, `tags.md` and `duplicates.md` ("Tags of a
  deleted copy").
- **Slice 1**: the store (a candidate's heirs; the tags added in the deletion's own transaction, recorded as a
  change by `duplicates apply` so the journal publishes them, with a `took tags` event on the kept copy in the run's
  scan of its root, made inside the transaction); `internal/duplicates` (the tags each kept copy takes, from the
  check, and the heirs set when the deletion is carried out).
- **Slice 2**: the view (the `-> takes the tags ... from the copies deleted` line under a kept copy, bare tags first
  as `filo tags` orders them) and the CLI (the line in the list, `--dry-run` and select mode; the count in the
  result; the help; end-to-end tests including the journal). The took-tags event is left out of `filo report`'s
  recent events, as a scan's copy events are.
- **Slice 3**: `sheet.FileCells` returns the cells by name, so each CSV places them; the combined CSV's new order
  (its header now whole in one place); the duplicates CSV's. Telling a duplicates CSV from a combined one is
  unchanged (a duplicates CSV has `group` and `action`, and no `retention`).
- **Slice 4**: the after paragraph of `filo help tags` (help text only, not in the design).
- **Review findings**, fixed: the design's and the view comments' example of the takes line listed `type:bill`
  before `urgent`, not as printed; the tags schema comment did not name the `duplicates apply` command. Left as they
  are, with the person: a failure giving the tags after the copy is gone from disk undoes the deletion's record (as
  any failure recording it does, reported, the next scan finding the copy missing; the same transaction is the
  design, so only a copy deleted gives its tags); every copy kept takes the tags, even one of a set of records
  changed since the export (the design's "every copy kept"; a kept copy only gains tags); the preview can show tags
  a copy skipped at the last moment never gives (as the deletions it lists; the result counts what was done).
- **Tests**: `TestDeletedCopyGivesItsTags` (store), `TestTakes` (duplicates), `TestItemTakes` (view),
  `TestDuplicatesApplyGivesTags` and `TestDuplicatesApplyTagsGoThroughTheJournal` (end to end), and the expected
  CSVs, headers and cells by position of the exports changed for the new orders. Tested on Linux only; the new
  column orders were not opened in a spreadsheet.

## Several changes at once in `filo triggers set`: how item 59 was built

Found in use and agreed with the person on 2026-12-07, in the same design session as item 58 (its last two points);
built at once as item 59, never on the roadmap (it took the third place of Next three). `filo triggers set` takes
`--description`, `--frequency` and `--next-review` in any combination, `--fired` only alone; each field that
changes is shown as an `old -> new` line, none changed: Unchanged; it asks only when `--next-review` takes back a
fire, the other changes in the same question; the whole change is one transaction (one snapshot, one publish), each
field still its own trigger change and journal setting. `--review` became `--frequency` and `--next` became
`--next-review`, on `add` and `set`, with no hint for the old names. The person chose to keep the internal names
(the `review` column and change kind, the journal settings `:review` and `:next`, which another build reads too).

Built on branch `trigger-flags` on 2026-12-07, in one slice, reviewed once at the end (medium):

- **Design**: `triggers.md` (set's flags, scenario D3), and a long line of it rewrapped in a commit of its own.
- **Slice 1**: the store's `ChangeTrigger` (any of the three fields in one transaction, a next review on a fired
  trigger taking the fire back with the others; `SetTriggerNext`, `SetTriggerDescription` and `SetTriggerReview`
  go through it, `JournalTriggerNext` keeps its own write and never takes a fire back); the CLI (the flags renamed,
  the combined `set`, help, completion, the due trigger's `Next:` line and `info`'s disagreement line). An output
  choice made in the slice and confirmed by the person: the changes shown as a field list under `Done   NAME`
  (aligned `label  old -> new` lines, as `info`), for one change too, not the old one-line form.
- **Before the review**, main (item 58) was merged into the branch: no conflict, the checks green.
- **Review findings** (no bugs), fixed: the design carried a build note (the item and date on the combined-flags
  line); its frequency sentence said `info` shows a `frequency` field, which it does not (it is labelled
  `frequency` in `set`'s `old -> new` line and `info`'s disagreement line, worded `every 3m` beside the next review);
  the store tests' comments named the `--next-review` flag. Left as they are: the `Done` line after taking back a
  fire does not list the other changes again (they are listed before the question, with `-y` too); `set`'s usage
  line shows every flag in brackets though one is needed, as `roots set` does, and `set NAME` alone says what it
  needs.
- **Tests**: `TestChangeTrigger` (store), `TestTriggersSetTogether` (end to end), and the tests, golden help and
  output changed for the new flag names. Tested on Linux only.

## Package tests for the logic moved out of the CLI: how item 57 was built

Found on 2026-12-06: item 53 had moved decisions out of `internal/cli` into internal packages, but some of their tests
stayed end to end, so the packages' own tests left them uncovered. Built on branch `restructure-tests` on 2026-12-09,
tests only, no change in behaviour and no design to move (tests are not design), in one slice, reviewed once at the
end (medium):

- **Slice 1**, one commit per package: `internal/report` (`Build` on a scanned temp register, `StatusLabel`,
  `PolicyAttention`, `EventParts`), 31.8% to 83.7%; `internal/info` (`Parent`, `EntryStatus`, `Index`, `Subdirs`,
  `Summary`, `Date`, `SharedOf`'s early return; its list of decisions stays tested end to end, with synced
  directories), 50.8% to 92.3%; `internal/export` (`Files`, `Duplicates`, `FilesExport`, `LostColumn`, `LastScan`),
  56.5% to 84.1%.
- **Review findings**, fixed: the info tests expected a fixed local date for a UTC time, so they failed at UTC+12 and
  later (the expected date now follows the local time zone); the report and info tests opened the register in a plain
  `t.TempDir()`, which the store refuses under a umask of 002 (now a directory only this user can write to);
  `TestBuild` checked `NeedDateIn` and `RuleSet` only empty (`TestBuildRuleNeedsDate` added); `SharedOf`'s test claimed
  more than its early return; the test helper `dirOf` read register paths with `filepath.Base` (now `path.Base`);
  `TestLastScan`'s filters became a case table. Left as it is: `TestNothingToExport` and `TestBuildEmpty` stay
  straight checks, one state each.
- **Tests**: the three packages' new tests; run under several time zones and umask 002. Tested on Linux only.

## Go 1.27.5 (2026-12-10)

govulncheck failed the checks of the item 55 PR, and would have failed any branch: GO-2026-7038, excessive memory
use from unused JSON errors when decoding in `encoding/json`, published against Go 1.27.4 and reachable from Filo.
`9e89762` requires Go 1.27.5 in `go.mod`, the container image and the README, as `bd5a6dc` did for 1.27.4. The checks
and govulncheck were run with the 1.27.5 toolchain downloaded into the module cache; the dev container must be
rebuilt, since with `GOTOOLCHAIN=local` its 1.27.4 refuses the new `go.mod`.

## Finding covers with no end: how item 55 was built

Added to the roadmap on 2026-12-06 as a periodic review of the files *in force* (a cover with no end, kept until it
is closed). Designed with the person on 2026-12-10 as a search instead: forgetting to close an open cover only keeps
a file longer, which is safe, so a list to pull when wanted beats a review cycle. `filo find --covers` takes `today`,
`open` and `none` beside a WHEN, and find's `--no-covers` goes (no hint); the status *in force* is renamed *no end*
(the report's `N with no end` line, followed by `Next: filo find --covers open`, `info`, `file get --status`, the
combined CSV's `keep_until` cell); the find page's Covers box takes the same words. No schema or journal change. Two
details taken as agreed when the build started: the words are search words only (`file set --covers today` is
refused, a cover is set as dates), and an old CSV with `in force` in its `keep_until` cell has the row refused as a
`keep_until` that is not a date, with no special handling.

Built on branch `find-open-covers` on 2026-12-10, in four slices, reviewed once at the end (medium):

- **Slice 1, design**: moved into `covers.md`, with the related wording in `lifespan`, `finding-files`, `commands`,
  `tag-index-pages`, `bash-completion`, `retention-csv-columns`, `duplicates`, `data-model` and
  `scan-and-reconcile`.
- **Slice 2, the rename**: first the code's names (`StatusInForce`, `KeepUntilInForce` and the `InForce` methods
  became `StatusNoEnd`, `KeepUntilNoEnd` and `NoEnd`), then, in a commit of its own, the words a person sees
  (status id `no_end`, info "no end: its cover is still open", the listing's "no end yet", dispose's and
  duplicates' lines, the CSV cell, help and goldens).
- **Slice 3, the search**: `find.CoverSearch` and `find.ParseCoverSearch` (dates, or `today` with open covers
  included, `open` with open starts left out, `none` a file only if none of its links has a cover; a refusal with no
  digit names the words); the CLI words, the heading naming the search (covering today, covering dates with no end,
  covering no dates), help, and completion (the usage parser takes literal words among a value's placeholders); then
  the report's `Next` line.
- **Slice 4, the find page**: `parseCoverSearch` and the matching in `find.js` (today the phone's local date, through
  a `state.now` tests can set), a chip kept in the address (`#covers=open`), the placeholder and the "not a cover"
  line naming the words; the page's data unchanged.
- **Review findings**: none; the review over `main..HEAD` found nothing, so there are no fix commits.
- **Tests**: `TestParseCoverSearch` and the search cases (find), `TestRetentionConflictOnAFileWithNoEnd` (retention),
  the node tests of the page's parser and matching, and the tests, goldens and end-to-end output changed for the
  rename and the words. Tested on Linux only.

## Scheduled checks, one Go version, the dispose question: how item 62 was built

Three small development points grouped into one item, picked first of the next three on 2026-12-10 as it was small.
Designed with the person on 2026-12-11. The open topic was how a question shows its keys: with the keys only in the
list at the end, matching each key to its option was the person's concern, so every question with more choices than
yes and no names each in the sentence, its key (the word's first letter) underlined by the Renderer (dropped with
`NO_COLOR`), from a `%c` template (like reasons' `%p`), never text searched; the `[d/r/N]` list stays at the end,
the default capitalised. Yes/no questions keep only the list. Every call site moved to it inside the item, which
made it about C4 rather than C3.

Built on branch `checks-and-prompts` on 2026-12-11, in one build session, reviewed once at the end (medium):

- **Design**: moved into `releases.md` (the weekly govulncheck, one Go version), `terminal-output.md`, Prompts,
  `disposal.md` and `duplicates.md`.
- **govulncheck weekly**: `vulncheck.yml` runs on Mondays and by `workflow_dispatch`, with `check.yml`'s pinned
  actions and Go from `go.mod`; govulncheck went to v1.11.0 in both workflows. Untested until it runs on GitHub.
- **One Go version**: `TestGoVersionAgrees` compares `go.mod`, the Containerfile's `GO_IMAGE` and the README's "Go X
  or later"; `check.yml` also runs for a change to the README or the Containerfile.
- **Questions**: `view.Ask` takes the `%c` template and panics on markers that do not match its choices or a word
  that does not start with its key; `view.Confirm` shows a yes/no question as plain text. Dispose, duplicates apply,
  a rule above a synced directory and the journal's "restored or copied" question moved over.
- **Dispose**: `l` is offered only when the list was cut ("list every file"), and asked again without it once all is
  listed; one file asks "Delete it, give it a new retention, or neither? [d/r/N]", `r` asking for its retention at
  once as select mode does.
- **Duplicates apply**: the same rule for `l` (not in the plan, added during the build as the same rule; the person
  was told).
- **Review findings**: none; the review over `main..HEAD` found nothing, so there are no fix commits.
- **Tests**: `TestAsk` (view), `TestDisposeOneFile`, `TestDuplicatesApplyCutList` (twelve groups),
  `TestGoVersionAgrees`, and the goldens changed for the wordings (dispose and duplicates select, help, the README
  tour). Tested on Linux only.

## File rules: how item 17b was built

A rule that files what arrives in an inbox directory: a name template it matches (`{date} Acme {issuer} Bill.pdf`),
and what to do with a match (rename to, move to, the file's date from the name, a cover, a retention, tags), learned
from files the person has already filed by hand and offered as a rule to accept. Designed with the person in two
sessions on 2026-12-11 and 2026-12-12; it absorbed 34 (received documents), and 17a (suggested directory rules) was
rejected in the same design, as file rules carry the retention. Directory rules and file rules became two kinds of
one `filo rules`, each rule with a shared ID shown short (`c27`).

Built on branch `file-rules` on 2026-12-12, in six slices (the fifth and sixth split as they grew), reviewed once at
the end, at level high (at the person's request, for this large item only):

- **Slice 1, the store**: `internal/ruleid` (a rule's ID, its short form, resolving a prefix); schema 29 (rule IDs
  and `disabled` on directory rules, filing rules and their tags, questions, declines); `filo rules` lists both kinds.
  Agreed: `disable` and `enable` apply to directory rules too, and a disabled directory rule counts as absent.
- **Slice 2, templates**: `internal/filetemplate` (shapes, matching, the name and directory templates, filling,
  quoting); the date format kept in the rule (`{date:DD.MM.YYYY|MM.DD.YYYY}`), shown `{date}`. Decided alone: `YY`
  reads as 2000-2099, English month names only, a reading invalid under one of an ambiguous pair of formats is read by
  the other.
- **Slice 3, learning**: `internal/filing` learns shapes and fields from examples and makes offers; `internal/opener`
  opens a file to look at; `filo rules apply` offers rules (accept, open, decline). Agreed: an undated name is offered
  only from two examples; fields the examples disagree on are `?`.
- **Slice 4, filing**: the store's inbox files and filing move (the new-path check shared with `update`), a `filed`
  event (no schema change); planning, filing one file at a time ("File it? y/o/N", agreed), `-y`, questions for `?`
  fields; the waiting line in `scan` and `report`. Decided alone: filing never replaces a date, retention or cover and
  only adds tags; two rules matching one file means it is not filed, and is reported.
- **Slice 5a, rules by ID**: `disable`, `enable` (an ID or `--all [DIR]`), `remove ID`, `set ID` by flags, filing
  rules' `add` and `copy ID`; an inbox's `matches` unique. After the slice, the person replaced `--inbox` with
  `--directory`; "inbox" stays the word in output and docs.
- **Slice 5b, the edit walk**: named parts (`{issuer}`, `{issuer...}`), tag values as templates (`sender:{issuer}`),
  the walk through a rule's fields (from an offer's `e` and `set ID` without flags), and the "Similar rule" offer
  that widens a rule or makes one for the new name. A part with its separators as spaces went to Deferred
  improvements. The design's untagged sketches failed `TestDesignExamples` at first: the checks now run before a
  docs-only commit too.
- **Slice 6a, inside stays inside**: a rule whose inbox is in a synced directory files only inside it (refused at
  `add` and `set`, and for an answer); `this device` marks a rule filing from outside into a synced directory; the
  moved-destination offer when files a rule filed were moved by hand.
- **Slice 6b, rules in the journal**: a filing rule's settings, its `disabled` and the declines shared by rule ID;
  a disagreement is a conflict that keeps this device's value, blocks the rule and is settled by `set ID` or
  `remove ID`.
- **Slice 6c, questions in the journal**: a shared rule's questions written as file decisions (`question:FIELD`, the
  rule's ID, blank once answered or dropped), with a history of question changes and its publish cursor (in schema
  29, not yet released); an answer wins a disagreement.
- **Review findings** (five, fixed in their own commits next to what they fix): `--dry-run -y` filed files; quotes
  before a `move to` were not absorbed into it; a waiting file of a rule blocked from filing (outside its synced
  directory, or in conflict) was taken as settled instead of reported; where a file was filed was its first `filed`
  event, not its last; a move settled by an answer was not recorded as filed, so it was taken for a move by hand. One
  nit, settled with the person: a file that could run is never handed to `xdg-open`; text opens in the text editor
  through `gio launch` (its directory if there is none), anything else opens its directory.
- **Tests**: `FuzzMatch` and the template tests (`TestParseShape`, `TestMatch`, `TestFill`, `TestWiden`,
  `TestWords`, ...); the IDs (`TestNew`, `TestShort`, `TestResolve`); the store's (`TestFilingRulesSchema`,
  `TestFilingMove`, `TestFilingQuestions`, `TestFilingConflicts`, `TestQuestionHistory`, ...); filing's
  (`TestPlanFiling`, `TestFile`, `TestFileNeverReplaces`, `TestAnswer`, `TestOffers`, `TestSimilar`, `TestMovedTo`,
  `TestSettledMoveIsFiled`, ...); the opener's `TestWayOf`; the journal's (`TestRuleSettingLines`,
  `TestQuestionConflict`, `TestSeedingWritesQuestions`, ...); the end-to-end tests (rules shared and questions
  answered across two devices, `--dry-run` winning over `-y`, the moved destination); and the goldens
  `rules-apply.txt`, `rules-apply-filing.txt`, `rules-filing.txt`, `rules-manage.txt`, `rules-walk.txt`,
  `rules-similar.txt` and the help. Tested on Linux only. Untested: `o` at "File it?" and inside the walk, Ctrl-C
  during filing and the walk, `e` on a similar offer, the real `gio`/`xdg-open` launch (no desktop in the container),
  and the Syncthing check between two devices, which stays manual (the design's "To check once built").
