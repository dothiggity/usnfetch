package app

import "testing"

// Retry failed puts only the failed jobs back in the queue; Clear completed takes only the
// completed ones out, and leaves the rest (and the queue's order) alone.
func TestRetryFailedAndClearCompleted(t *testing.T) {
	m, err := NewManager(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Store.Close)
	for _, j := range []*Job{
		{ID: "a", Name: "A", State: "completed"},
		{ID: "b", Name: "B", State: "failed", Detail: "no answer from the server"},
		{ID: "c", Name: "C", State: "stopped", Detail: "stopped (resumable)"},
		{ID: "d", Name: "D", State: "queued"},
		{ID: "e", Name: "E", State: "failed", Detail: "missing articles"},
		{ID: "f", Name: "F", State: "completed"},
	} {
		m.jobs[j.ID] = j
		m.order = append(m.order, j.ID)
	}

	if n := m.RetryFailed(); n != 2 {
		t.Fatalf("RetryFailed = %d, want 2", n)
	}
	for id, want := range map[string]string{"a": "completed", "b": "queued", "c": "stopped", "d": "queued", "e": "queued", "f": "completed"} {
		if got := m.Get(id).State; got != want {
			t.Errorf("after RetryFailed, %s is %q, want %q", id, got, want)
		}
	}
	if d := m.Get("b").Detail; d != "" {
		t.Errorf("a retried job keeps its old detail %q", d)
	}
	if n := m.RetryFailed(); n != 0 {
		t.Errorf("a second RetryFailed = %d, want 0", n)
	}

	if n := m.ClearCompleted(); n != 2 {
		t.Fatalf("ClearCompleted = %d, want 2", n)
	}
	if m.Get("a") != nil || m.Get("f") != nil {
		t.Error("a completed job is still there")
	}
	want := []string{"b", "c", "d", "e"}
	if len(m.order) != len(want) {
		t.Fatalf("order = %v, want %v", m.order, want)
	}
	for i := range want {
		if m.order[i] != want[i] {
			t.Fatalf("order = %v, want %v", m.order, want)
		}
	}
	if n := m.ClearCompleted(); n != 0 {
		t.Errorf("a second ClearCompleted = %d, want 0", n)
	}
}
