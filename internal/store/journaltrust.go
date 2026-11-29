package store

import (
	"context"
	"fmt"
)

// JournalTrust is a device's standing in one synced directory's journal (schema 22; docs/design.md, Sharing
// decisions between devices, "Trust, per journal"): trusted there (and who vouched for it), untrusted there on purpose
// (by whom, and its last line accepted before), or retired there.
type JournalTrust struct {
	SyncedID     int64
	Dev          string
	TrustedUTC   string // "" = not trusted in this journal
	VouchedBy    string // the device whose trust line made it trusted here; "" = at a join or by hand
	UntrustedUTC string // "" = not untrusted on purpose: a device neither trusted nor untrusted waits for a decision
	UntrustedBy  string
	UntrustedSeq int64 // its last line accepted before the untrust
	RetiredUTC   string
	RetiredBy    string
}

// Trusted reports whether the device's lines are accepted in this journal.
func (j JournalTrust) Trusted() bool {
	return j.TrustedUTC != "" && j.UntrustedUTC == "" && j.RetiredUTC == ""
}

// JournalTrusts returns every device's standing in every journal, by synced directory and device.
func (s *Store) JournalTrusts(ctx context.Context) (map[int64]map[string]JournalTrust, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT synced_id, dev, coalesce(trusted_utc, ''), coalesce(vouched_by, ''),
		coalesce(untrusted_utc, ''), coalesce(untrusted_by, ''), coalesce(untrusted_seq, 0), coalesce(retired_utc, ''),
		coalesce(retired_by, '') FROM journals`)
	if err != nil {
		return nil, fmt.Errorf("read journal trust: %w", err)
	}
	defer rows.Close()
	out := map[int64]map[string]JournalTrust{}
	for rows.Next() {
		var j JournalTrust
		if err := rows.Scan(&j.SyncedID, &j.Dev, &j.TrustedUTC, &j.VouchedBy, &j.UntrustedUTC, &j.UntrustedBy,
			&j.UntrustedSeq, &j.RetiredUTC, &j.RetiredBy); err != nil {
			return nil, err
		}
		if out[j.SyncedID] == nil {
			out[j.SyncedID] = map[string]JournalTrust{}
		}
		out[j.SyncedID][j.Dev] = j
	}
	return out, rows.Err()
}

// SetJournalTrust records devices' standing in their journals, each row as given (a journal row is made for a device
// vouched for there before any of its lines is read), in one transaction.
func (s *Store) SetJournalTrust(ctx context.Context, js []JournalTrust) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, j := range js {
		if _, err := tx.ExecContext(ctx, `INSERT INTO journals (synced_id, dev, trusted_utc, vouched_by, untrusted_utc,
			untrusted_by, untrusted_seq, retired_utc, retired_by) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (synced_id, dev) DO UPDATE SET trusted_utc = excluded.trusted_utc,
			vouched_by = excluded.vouched_by, untrusted_utc = excluded.untrusted_utc, untrusted_by = excluded.untrusted_by,
			untrusted_seq = excluded.untrusted_seq, retired_utc = excluded.retired_utc, retired_by = excluded.retired_by`,
			j.SyncedID, j.Dev, nullString(j.TrustedUTC), nullString(j.VouchedBy), nullString(j.UntrustedUTC),
			nullString(j.UntrustedBy), nullInt(j.UntrustedSeq), nullString(j.RetiredUTC), nullString(j.RetiredBy)); err != nil {
			return fmt.Errorf("record journal trust: %w", err)
		}
	}
	return s.commit(tx)
}
