package memwatch

import (
	"strconv"
	"strings"
	"time"
)

// SwapSample contains cumulative kernel counters, not an estimate from
// process RSS. An occupied swap slot alone is not evidence of pressure.
type SwapSample struct {
	Total, Used int64
	In, Out     uint64
}

func counters(text string) map[string]uint64 {
	out := map[string]uint64{}
	for line := range strings.SplitSeq(text, "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 {
			if n, err := strconv.ParseUint(f[1], 10, 64); err == nil {
				out[strings.TrimSuffix(f[0], ":")] = n
			}
		}
	}
	return out
}

func ParseSwap(meminfo, vmstat string) (SwapSample, bool) {
	m, v := counters(meminfo), counters(vmstat)
	total, a := m["SwapTotal"]
	free, b := m["SwapFree"]
	in, c := v["pswpin"]
	out, d := v["pswpout"]
	if !a || !b || !c || !d || free > total || total > (1<<63-1)/1024 {
		return SwapSample{}, false
	}
	return SwapSample{Total: int64(total) * 1024, Used: int64(total-free) * 1024, In: in, Out: out}, true
}

type SwapStatus struct {
	Total     int64 `json:"total"`
	Used      int64 `json:"used"`
	ReadRate  int64 `json:"read_rate"`
	WriteRate int64 `json:"write_rate"`
	Stalling  bool  `json:"stalling"`
}

type SwapTracker struct {
	previous SwapSample
	at       time.Time
}

func (t *SwapTracker) Observe(now time.Time, sample SwapSample, pageSize int, memory, io PSI) SwapStatus {
	s := SwapStatus{Total: sample.Total, Used: sample.Used}
	if !t.at.IsZero() && now.After(t.at) && pageSize > 0 &&
		sample.In >= t.previous.In && sample.Out >= t.previous.Out {
		seconds := now.Sub(t.at).Seconds()
		rate := func(delta uint64) int64 {
			return int64(min(float64(delta)*float64(pageSize)/seconds, float64(1<<62)))
		}
		s.ReadRate, s.WriteRate = rate(sample.In-t.previous.In), rate(sample.Out-t.previous.Out)
		// Don't turn a few cold pages faulting back in into a pressure event.
		active := max(s.ReadRate, s.WriteRate) >= 1<<20
		s.Stalling = sample.Used > 0 && active && (memory.Some10 >= 10 || io.Some10 >= 20)
	}
	t.previous, t.at = sample, now
	return s
}

// DisposableCache is a small bounded target for cgroup memory.reclaim.
// Skip dirty/writeback pages entirely: reclaim must not add disk writes
// while we're trying to make an interactive desktop responsive.
func DisposableCache(stat string) int64 {
	v := counters(stat)
	inactive, a := v["inactive_file"]
	dirty, b := v["file_dirty"]
	writeback, c := v["file_writeback"]
	shmem, d := v["shmem"]
	if !a || !b || !c || !d || dirty != 0 || writeback != 0 || inactive <= shmem {
		return 0
	}
	n := min(inactive-shmem, 32<<20)
	if n < 8<<20 {
		return 0
	}
	return int64(n)
}
