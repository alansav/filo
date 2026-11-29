package share

import (
	"context"
	"errors"
	"time"

	"github.com/alansav/filo/internal/store"
)

// trustEach trusts kd in each synced directory of in, as filo journal trust does in one (trust is per journal).
func trustEach(ctx context.Context, s *store.Store, kd store.KnownDevice, in []store.SyncedDir, now time.Time) error {
	var errs []error
	for _, sd := range in {
		d, err := DeviceIn(ctx, s, kd, sd)
		if err == nil {
			err = Trust(ctx, s, d, sd, now)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// retireEach retires kd in each synced directory of in.
func retireEach(ctx context.Context, s *store.Store, kd store.KnownDevice, in []store.SyncedDir, now time.Time) error {
	var errs []error
	for _, sd := range in {
		d, err := DeviceIn(ctx, s, kd, sd)
		if err == nil {
			err = Retire(ctx, s, d, sd, now)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}
