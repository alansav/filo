package share

import (
	"context"
	"time"

	"github.com/alansav/filo/internal/reconcile"
	"github.com/alansav/filo/internal/store"
)

// ScanFunc scans one target: reconcile.Scan, or a test's stand-in.
type ScanFunc func(context.Context, *store.Store, reconcile.Options) (reconcile.Summary, error)

// RootScan is one root's scan, as ScanRoots hands it on.
type RootScan struct {
	Index   int // the root's place in the roots given
	Root    store.Root
	Summary reconcile.Summary
	Err     error // the root could not be scanned
	Took    time.Duration
}

// ScannedOf is what AfterScan needs of a scan.
func ScannedOf(sum reconcile.Summary) Scanned {
	return Scanned{Root: sum.Root, Scope: sum.Scope, FiloDirs: sum.FiloDirs}
}

// ScanRoots scans every root in turn, each in its own transaction (docs/design/terminal-output.md, Scan and roots),
// calling before ahead of each scan and done with each result. A root that fails is handed to done with its error,
// and the others are still scanned; only cancellation stops it early, with ctx's error. It returns the roots that
// failed and what AfterScan needs of those scanned.
func ScanRoots(ctx context.Context, s *store.Store, opt reconcile.Options, roots []store.Root, scan ScanFunc,
	before func(i int, r store.Root), done func(RootScan)) (failed []store.Root, scanned []Scanned, err error) {
	for i, r := range roots {
		o := opt
		o.Target = r.Path
		before(i, r)
		start := time.Now()
		sum, err := scan(ctx, s, o)
		if err != nil && ctx.Err() != nil {
			return failed, scanned, ctx.Err()
		}
		done(RootScan{Index: i, Root: r, Summary: sum, Err: err, Took: time.Since(start)})
		if err != nil {
			failed = append(failed, r)
			continue
		}
		scanned = append(scanned, ScannedOf(sum))
	}
	return failed, scanned, nil
}

// Synced is what scans found of sharing: AfterScan's report, the marks that could not be noted, the journals'
// error (Err: none were read), and the marks found (FoundErr: they could not be listed).
type Synced struct {
	Report   Report
	NoteErrs []error
	Err      error
	Found    []Found
	FoundErr error
}

// SyncAfterScan runs AfterScan on the scans, then lists the marks found. Nothing here fails the scans.
func SyncAfterScan(ctx context.Context, s *store.Store, scans []Scanned, now time.Time) Synced {
	var y Synced
	y.Report, y.NoteErrs, y.Err = AfterScan(ctx, s, scans, now)
	if y.Err == nil {
		y.Found, y.FoundErr = FoundMarks(ctx, s)
	}
	return y
}
