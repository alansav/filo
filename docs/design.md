# Filo: design

**The present.** Of three documents, this is the present: `design.md` (what Filo is), `roadmap.md` (the future:
what it is not yet) and `history.md` (the past: how it got here).

Filo as built: schema version 28. Last updated: 2026-12-09.

This file and the subject files under `design/` (listed below) record what Filo does and why, as built. Work not done
yet, ideas, open questions and ideas rejected are in `roadmap.md`, where designs are worked out; a design moves into
its subject's file (or a new one, listed below), in its own commit, when work on it starts (see `CLAUDE.md`, "After
writing code").

## 1. Problem and principles

Files go into storage and never leave. Notes, documents and received PDFs pile up, which makes backups bigger and
finding things harder, feeds a hoarding habit ("keep it in case someone asks"), and creates demand for the person
who can find any old file. Filo also helps with files under a retention rule: records that must be kept for a set
period (financial documents), and records that should be disposed of after one (personal data held for a fixed time).
It tracks each file's date and lists it when the date comes; it never deletes on its own, so it supports a retention
policy, it does not enforce one. Filo is a register and review workflow that makes disposal a normal, safe, routine
step.

Principles. These are not negotiable:

1. **A keep-until date is not a trigger.** Reaching it makes a file a deletion candidate; nothing is ever deleted
   because a date passed. Deleting is a command the person runs (`filo dispose`), after seeing the list and confirming
   it, or by passing `-y`. Filo never schedules deletion itself. (Until 2026-11-12 there were two dates, a review date
   and a retain-until floor; since every deletion goes through a person anyway, they became one.)
2. **Deletion is permanent; backups make it recoverable** (decided 2026-11-12, replacing "disposal is staged and
   reversible": review, quarantine, then deletion). Filo deletes files outright, without a quarantine or the recycle
   bin. What stays: the person sees and confirms the list, and each file is re-read and re-hashed at the moment of
   deleting and deleted only if it is still exactly what its retention was set on. Holds were dropped the same day: a
   file that must be kept gets a later retention or `forever`.
3. **Fail safe.** A file that loses its metadata, or whose state is ambiguous, becomes "new, needs a decision", never
   "eligible for deletion". A file that cannot be read is never deleted.
4. **Record only what is known.** At creation that is at most a keep-until date and a link to an asset or project.
   Never invent one: a file without a date needs a decision.
5. **Nothing destructive before its iteration.** A destructive command shows what it will do and asks first, or needs
   `-y`.
6. **Never guess.** Duplicates and ambiguous moves are reported, not resolved.
7. **Every feature is shared through the journal** (the person, 2026-12-03, with item 49). A synced directory ends up
   the same on every device that shares it: whatever a feature records about the files in it travels through the
   journal (see [Sharing decisions between devices](design/sharing.md)), what Filo works out for itself (a deduced
   setting) as well as what the person set, since a system that only partly syncs is a poor experience. Each
   feature's design says from the start what the journal carries, how two devices that disagree are settled, and
   what the upgrade writes for what existed before.
8. **Filo manages files, not only their retention** (the person, 2026-11-27). Retention was the first problem it was
   built for; renaming, moving, dating, tagging, finding and indexing files are in its scope too, always inside the
   safety model above. Triage of the inbox through the combined CSV (export, fill in, `filo update`) is a primary
   way of working.

## 2. Subjects

Each subject's design is in its own file under `docs/design/`:

- [Language and environment](design/language-and-environment.md)
- [Register](design/register.md)
- [Register snapshots](design/register-snapshots.md)
- [Roots](design/roots.md)
- [Scan](design/scan.md)
- [Move detection](design/move-detection.md)
- [Lifespan](design/lifespan.md)
- [Retention CSV columns](design/retention-csv-columns.md)
- [Named retention policies](design/named-retention-policies.md)
- [Triggers](design/triggers.md)
- [The dates a file covers](design/covers.md)
- [Directory rules](design/directory-rules.md)
- [File rules](design/file-rules.md)
- [Disposal](design/disposal.md)
- [Duplicates](design/duplicates.md)
- [Showing and setting a file's details](design/showing-and-setting.md)
- [Finding files](design/finding-files.md)
- [Tags](design/tags.md)
- [Tag index pages](design/tag-index-pages.md)
- [Sharing decisions between devices](design/sharing.md)
- [Commands and scheduling](design/commands.md)
- [Bash completion](design/bash-completion.md)
- [Version and releases](design/releases.md)
- [Terminal output](design/terminal-output.md)
- [Data model (schema version 28)](design/data-model.md)
- [Scan and reconcile](design/scan-and-reconcile.md)
- [Accepted risks](design/accepted-risks.md)
