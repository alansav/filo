package share

import (
	"context"
	"slices"
	"testing"
	"time"
)

// TestNotSeen: a trusted device unseen for NotSeenAfter is one, until the question is put off or it is retired; one
// seen lately, or this device, never is.
func TestNotSeen(t *testing.T) {
	ctx := context.Background()
	a, b, c := trio(t)
	rep, err := Import(ctx, a.s, t0)
	if err != nil {
		t.Fatal(err)
	}
	names := func(at time.Time) []string {
		t.Helper()
		us, err := NotSeen(ctx, a.s, rep, at)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, u := range us {
			out = append(out, u.Device.Name)
			if at.Sub(u.Seen) < NotSeenAfter {
				t.Errorf("%s seen %v, within NotSeenAfter of %v", u.Device.Name, u.Seen, at)
			}
		}
		slices.Sort(out)
		return out
	}
	if got := names(t0.Add(NotSeenAfter - time.Hour)); got != nil {
		t.Errorf("not seen just before NotSeenAfter = %v, want none", got)
	}
	later := t0.Add(NotSeenAfter + time.Hour)
	if got := names(later); !slices.Equal(got, []string{"desktop", "tablet"}) {
		t.Errorf("not seen after NotSeenAfter = %v, want desktop and tablet", got)
	}
	if err := PutOff(ctx, a.s, a.known(b.dev().ID), later); err != nil {
		t.Fatal(err)
	}
	if got := names(later); !slices.Equal(got, []string{"tablet"}) {
		t.Errorf("after putting desktop off = %v, want tablet", got)
	}
	if got := names(later.Add(NotSeenAfter + time.Hour)); !slices.Equal(got, []string{"desktop", "tablet"}) {
		t.Errorf("once put off for NotSeenAfter = %v, want desktop and tablet again", got)
	}
	if err := RetireEverywhere(ctx, a.s, a.known(c.dev().ID), later); err != nil {
		t.Fatal(err)
	}
	if !a.known(c.dev().ID).Retired() {
		t.Error("tablet not retired")
	}
	if got := names(later); got != nil {
		t.Errorf("after retiring tablet = %v, want none (desktop put off)", got)
	}
}
