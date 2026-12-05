package filecsv

import (
	"testing"
)

// FuzzParseCSV reads any bytes as an edited combined CSV: ParseCSV and LostColumn return without a panic, every
// export is named once, and a file read from it is a file ID from 1, on one row only (a file listed twice is
// refused). `go test` runs the seeds; `go test -fuzz FuzzParseCSV ./internal/filecsv` fuzzes by hand.
func FuzzParseCSV(f *testing.F) {
	for _, s := range []string{
		"id,export,file_date,retention,keep_until,tags,notes\n1,D.3,,7y,,urgent,x\n2,D.3,06/07/2027,,,urgent,\n" +
			"4,D.3,,,,type:bill; Type:Bill,\n5,D.3,,,,,\n5,D.4,,,,,\nx,D.3,,,,,\n",
		"id;export;retention;tags;name;directory\r\n1;D.3;2030-01-01;'=x;\" a.txt \";docs\r\n",
		"id,export,retention\n1,D.3,7y\n",
		"id,export,tags\n1,D.3,a*b\n",
		"id,export,retention,tags\n1,D.3,\"7y\n",
	} {
		f.Add([]byte(d(s)))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		_, lost := LostColumn(data)
		once(t, "LostColumn", lost)
		p, err := ParseCSV(data)
		if err != nil {
			return
		}
		once(t, "ParseCSV", p.Exports)
		files := map[int64]bool{}
		for _, r := range p.Rows {
			if r.FileID < 1 || files[r.FileID] {
				t.Fatalf("ParseCSV read file %d, below 1 or twice", r.FileID)
			}
			files[r.FileID] = true
		}
	})
}

func once(t *testing.T, what string, exports []int64) {
	t.Helper()
	seen := map[int64]bool{}
	for _, e := range exports {
		if seen[e] {
			t.Fatalf("%s names export %d twice: %v", what, e, exports)
		}
		seen[e] = true
	}
}
