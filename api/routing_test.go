package api

import (
	"slices"
	"testing"
)

func testSnapshot() *Snapshot {
	proc := func(pid int, cpu float64) ProcInfo {
		return ProcInfo{PID: pid, Consumption: map[ResourceType]float64{CPU: cpu}}
	}
	return &Snapshot{Processes: []ProcInfo{proc(30, 5), proc(10, 5), proc(20, 9), proc(40, 1)}}
}

func pids(procs []ProcInfo) []int {
	var out []int
	for _, p := range procs {
		out = append(out, p.PID)
	}
	return out
}

func TestSortedDirectionAndTieBreak(t *testing.T) {
	s := testSnapshot()

	// equal usage (pid 10 and 30) is ordered by PID in both directions
	if got, want := pids(s.Sorted(CPU, true)), []int{20, 10, 30, 40}; !slices.Equal(got, want) {
		t.Errorf("descending = %v, want %v", got, want)
	}
	if got, want := pids(s.Sorted(CPU, false)), []int{40, 10, 30, 20}; !slices.Equal(got, want) {
		t.Errorf("ascending = %v, want %v", got, want)
	}
}

func TestSortedDoesNotModifySnapshot(t *testing.T) {
	s := testSnapshot()
	before := pids(s.Processes)
	s.Sorted(CPU, true)
	if after := pids(s.Processes); !slices.Equal(before, after) {
		t.Errorf("snapshot order changed: %v -> %v", before, after)
	}
}

func TestTopClamps(t *testing.T) {
	s := testSnapshot()
	for n, want := range map[int]int{-1: 0, 0: 0, 2: 2, 4: 4, 100: 4} {
		if got := len(s.Top(n, CPU)); got != want {
			t.Errorf("Top(%d) returned %d processes, want %d", n, got, want)
		}
	}
}
