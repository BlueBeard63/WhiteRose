package memwatch

import (
	"testing"
	"time"
)

func TestSwapParsingAndColdFullSwapDoesNotTriggerRelief(t *testing.T) {
	s, ok := ParseSwap("SwapTotal: 4194304 kB\nSwapFree: 1024 kB\n", "pswpin 100\npswpout 200\n")
	if !ok || s.Total != 4<<30 || s.Used != (4<<30)-(1<<20) {
		t.Fatalf("bad swap sample: %+v %v", s, ok)
	}
	var tracker SwapTracker
	now := time.Unix(1000, 0)
	tracker.Observe(now, s, 4096, PSI{}, PSI{})
	got := tracker.Observe(now.Add(30*time.Second), s, 4096, PSI{Some10: 99}, PSI{Some10: 99})
	if got.Stalling || got.ReadRate != 0 || got.WriteRate != 0 {
		t.Fatalf("cold swap was treated as active pressure: %+v", got)
	}
	for _, input := range []struct{ mem, vm string }{
		{"", ""}, {"SwapTotal: 1 kB\nSwapFree: 2 kB", "pswpin 1\npswpout 1"},
		{"SwapTotal: -1 kB\nSwapFree: 0 kB", "pswpin 1\npswpout 1"},
		{"SwapTotal: 4194304 kB\nSwapFree: 1 kB", "pswpin nope\npswpout 1"},
	} {
		if _, ok := ParseSwap(input.mem, input.vm); ok {
			t.Fatal("accepted malformed counters")
		}
	}
}

func TestActiveSwappingNeedsRealStallsAndHandlesCounterReset(t *testing.T) {
	now := time.Unix(1000, 0)
	base := SwapSample{Total: 4 << 30, Used: 3 << 30, In: 100, Out: 200}
	for _, io := range []bool{false, true} {
		var tracker SwapTracker
		tracker.Observe(now, base, 4096, PSI{}, PSI{})
		next := base
		next.In += 8192 // 32 MB over two seconds
		memory, disk := PSI{Some10: 15}, PSI{}
		if io {
			memory, disk = PSI{}, PSI{Some10: 25}
		}
		got := tracker.Observe(now.Add(2*time.Second), next, 4096, memory, disk)
		if !got.Stalling || got.ReadRate != 16<<20 {
			t.Fatalf("active stall was missed: %+v", got)
		}
		reset := tracker.Observe(now.Add(3*time.Second), base, 4096, memory, disk)
		if reset.Stalling || reset.ReadRate != 0 {
			t.Fatal("counter reset underflowed")
		}
	}
	var tracker SwapTracker
	tracker.Observe(now, base, 4096, PSI{}, PSI{})
	next := base
	next.Out += 8192
	if tracker.Observe(now.Add(time.Second), next, 4096, PSI{}, PSI{}).Stalling {
		t.Fatal("swap throughput without stalls was treated as pressure")
	}
}

func TestReclaimOnlyTargetsBoundedDisposableCache(t *testing.T) {
	stat := "inactive_file 1073741824\nfile_dirty 0\nfile_writeback 0\nshmem 0\n"
	if got := DisposableCache(stat); got != 32<<20 {
		t.Fatalf("not bounded: %d", got)
	}
	for _, s := range []string{
		"", "inactive_file 1073741824\n",
		"inactive_file 1073741824\nfile_dirty 1\nfile_writeback 0\nshmem 0\n",
		"inactive_file 1073741824\nfile_dirty 0\nfile_writeback 1\nshmem 0\n",
		"inactive_file 1073741824\nfile_dirty 0\nfile_writeback 0\nshmem 1073741824\n",
		"inactive_file 1024\nfile_dirty 0\nfile_writeback 0\nshmem 0\n",
	} {
		if DisposableCache(s) != 0 {
			t.Fatal("unsafe or uneconomic reclaim target")
		}
	}
}
