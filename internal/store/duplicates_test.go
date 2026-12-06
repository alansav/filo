package store

import (
	"testing"

	"github.com/alansav/filo/internal/covers"
)

func TestLastsAtLeast(t *testing.T) {
	tests := []struct {
		kept, other string
		want        bool
	}{
		{"", "", true},                      // neither has a retention: nothing is lost
		{"2027-01-01", "", true},            // the deleted copy had none
		{Forever, "", true},                 //
		{Forever, Forever, true},            //
		{Forever, "2030-01-01", true},       //
		{"2030-01-01", "2030-01-01", true},  // the same date
		{"2031-01-01", "2030-01-01", true},  // later
		{"2027-01-01", "2030-01-01", false}, // three years would be lost
		{"", "2030-01-01", false},           // the decision would be lost
		{"", Forever, false},                //
		{"2099-12-31", Forever, false},      // a date never outlasts forever
	}
	for _, tt := range tests {
		if got := LastsAtLeast(tt.kept, tt.other); got != tt.want {
			t.Errorf("LastsAtLeast(%q, %q) = %v, want %v", tt.kept, tt.other, got, tt.want)
		}
	}
}

func TestCopyLastsAtLeast(t *testing.T) {
	waits := func(keep, trigger, after string) FileItem {
		return FileItem{KeepUntil: keep, Trigger: trigger, TriggerAfter: after}
	}
	dated := func(keep string) FileItem { return FileItem{KeepUntil: keep} }
	fired := FileItem{KeepUntil: "2026-03-01", Trigger: "prius-sold", TriggerFired: "2026-03-01"}
	// In force from 2026-12-01, kept 1y: it ends no sooner than 2027-12-01.
	inForceDated := func(fileDate string) FileItem {
		return FileItem{FileDate: fileDate, Retention: "1y", CoversFrom: "2026-12-01", CoversTo: covers.OpenEnd}
	}
	inForce := inForceDated("")
	inForcePolicy := FileItem{Retention: "bills", Policy: "bills", PolicyValue: "2y", CoversFrom: "2026-12-01",
		CoversTo: covers.OpenEnd}
	firedInForce := inForce
	firedInForce.KeepUntil, firedInForce.Trigger, firedInForce.TriggerFired = "2026-03-01", "prius-sold", "2026-03-01"
	tests := []struct {
		name        string
		kept, other FileItem
		want        bool
	}{
		{"G1: delete a waiting copy, keep a dated one", dated("2030-01-01"), waits("", "prius-sold", ""), false},
		{"a waiting copy lasts as forever", dated(Forever), waits("", "prius-sold", ""), true},
		{"a waiting copy with a date lasts until it", dated("2030-01-01"), waits("2029-01-01", "prius-sold", ""), true},
		{"... not past a kept copy's date", dated("2028-01-01"), waits("2029-01-01", "prius-sold", ""), false},
		{"a kept waiting copy lasts by its retention", waits("", "prius-sold", ""), dated("2027-01-01"), false},
		{"... a date of its own", waits("2028-01-01", "prius-sold", ""), dated("2027-01-01"), true},
		{"G1: keep one with the same trigger", waits("", "prius-sold", ""), waits("", "prius-sold", ""), true},
		{"the same trigger, a shorter period", waits("", "prius-sold", "1y"), waits("", "prius-sold", "6m"), true},
		{"the same trigger, a longer period", waits("", "prius-sold", "6m"), waits("", "prius-sold", "1y"), false},
		{"the same trigger, retentions compared", waits("2027-01-01", "prius-sold", ""), waits("2028-01-01", "prius-sold", ""), false},
		{"the same trigger, a blank retention lasts until it", waits("", "prius-sold", ""), waits("2028-01-01", "prius-sold", ""), true},
		{"another trigger", waits("", "lease-ends", ""), waits("", "prius-sold", ""), false},
		{"a fired copy compares by its date", dated("2027-01-01"), fired, true},
		{"no trigger", dated("2027-01-01"), dated("2028-01-01"), false},
		{"delete a copy in force, keep a dated one", dated("2099-01-01"), inForce, false},
		{"a copy in force lasts as forever", dated(Forever), inForce, true},
		{"a kept copy in force lasts from its cover's start", inForce, dated("2027-12-01"), true},
		{"... no further", inForce, dated("2027-12-02"), false},
		{"... nor from a file_date before it", inForceDated("2026-06-01"), dated("2027-12-02"), false},
		{"... from a file_date after it", inForceDated("2027-01-01"), dated("2028-01-01"), true},
		{"... its policy's period", inForcePolicy, dated("2028-12-01"), true},
		{"keep one in force, delete another", inForce, inForce, false},
		{"a copy in force with a fired trigger compares by its date", dated("2027-01-01"), firedInForce, true},
	}
	for _, tt := range tests {
		if got := CopyLastsAtLeast(tt.kept, tt.other); got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestPeriodNoLonger(t *testing.T) {
	tests := []struct {
		a, b string
		want bool
	}{
		{"", "", true}, {"", "1d", true}, {"1d", "", false},
		{"6m", "1y", true}, {"12m", "1y", true}, {"13m", "1y", false},
		{"2w", "14d", true}, {"15d", "2w", false},
		{"28d", "1m", true}, {"29d", "1m", false}, // February
		{"1m", "31d", true}, {"1m", "30d", false},
		{"365d", "1y", true}, {"366d", "1y", false}, {"1y", "366d", true}, {"1y", "365d", false},
		{"x", "1y", false}, {"1d", "x", false},
	}
	for _, tt := range tests {
		if got := periodNoLonger(tt.a, tt.b); got != tt.want {
			t.Errorf("periodNoLonger(%q, %q) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
	}
}
