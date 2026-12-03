package share

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// A file whose segments are all the same size gets its plan without a write to the index:
// a write per file held every other file's plan up, and unpacked a compressed index.
func TestPlanUniformWritesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f00-0123456789abcdef.usnindex")
	buildTestIndex(t, path)
	ix, err := OpenIndex(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	for _, p := range []string{"A/even.bin", "B/odd.bin", "B/range.bin"} {
		f, err := ix.FileByPath(p)
		if err != nil || f == nil {
			t.Fatalf("%s: %v", p, err)
		}
		for range 2 { // worked out, then remembered
			pl, err := ix.Plan(*f)
			if err != nil {
				t.Fatal(err)
			}
			if pl.Layout != LayoutUniform || pl.Count != f.SegCount {
				t.Fatalf("%s: layout %d, %d segments", p, pl.Layout, pl.Count)
			}
		}
		var layout sql.NullInt64
		if err := ix.db.QueryRow("SELECT layout FROM files WHERE fid = ?", f.FID).Scan(&layout); err != nil || layout.Valid {
			t.Fatalf("%s: layout %v written to the index (%v)", p, layout, err)
		}
	}
	if ix.w != nil {
		t.Fatal("planning opened the index for writing")
	}
}
