package app

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

// Somebody who reads an older state must neither hold up a deletion nor keep its text in the files.
func TestDeletionWhileSomebodyReads(t *testing.T) {
	s, dir := start(t)
	u := person(t, s, "Ada", "UTC", at("2026-05-10T12:00:00Z"))
	put(t, s, u, "2026-05-04", "09:00", strings.Repeat("Fed the zebrafinch. ", 300))
	c, err := s.a.DB.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, q := range []string{"PRAGMA query_only=1", "BEGIN DEFERRED"} {
		if _, err := c.ExecContext(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := c.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM entries").Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	was := time.Now()
	if k, err := s.drop(u, "day=?2", "2026-05-04"); err != nil || k != 1 {
		t.Fatal(k, err)
	}
	if d := time.Since(was); d > 3*time.Second {
		t.Errorf("the deletion took %s", d)
	}
	s.settleLater()
	if !readable(t, dir, "zebrafinch") {
		t.Error("nothing to clean up: this test proves nothing")
	}
	if _, err := c.ExecContext(context.Background(), "COMMIT"); err != nil {
		t.Fatal(err)
	}
	s.settleLater()
	if readable(t, dir, "zebrafinch") || s.wipe.Load() {
		t.Error("the text is still in the files")
	}
}

func TestManyDeletionsAtOnce(t *testing.T) {
	s, dir := start(t)
	u := person(t, s, "Ada", "UTC", at("2026-05-10T12:00:00Z"))
	var w sync.WaitGroup
	for i := range 24 {
		id := put(t, s, u, "2026-05-04", "09:00", strings.Repeat("Fed the zebrafinch. ", 40+i))
		w.Go(func() {
			if n, err := s.drop(u, "id=?2", id); err != nil || n != 1 {
				t.Error(n, err)
			}
		})
	}
	w.Wait()
	s.settleLater()
	if readable(t, dir, "zebrafinch") {
		t.Error("the text is still in the files")
	}
}
