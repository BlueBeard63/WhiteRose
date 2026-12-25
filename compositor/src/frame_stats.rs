//! Opt-in, bounded frame timing. No scheduling, rendering or client policy.
//!
//! All stamps use CLOCK_MONOTONIC, including DRM's hardware flip timestamps.
//! Histograms are cumulative, so benchmark phases can subtract snapshots
//! without resetting another observer's measurements.

use std::{cell::Cell, time::Duration};

use serde::{Deserialize, Serialize};
use smithay::utils::{Clock, Monotonic};

const BUCKET_US: u64 = 250;
const BUCKETS: usize = 4097; // 0.25 ms bins; the final bin overflows at 1024 ms.
const LOG_INTERVAL: Duration = Duration::from_secs(5);

pub fn now() -> Duration {
    Clock::<Monotonic>::new().now().into()
}

/// Only set by the real-hardware backend when explicitly enabled at startup.
#[derive(Default)]
pub struct Requests(Cell<Option<Duration>>);

impl Requests {
    pub fn request(&self) {
        if self.0.get().is_none() {
            self.0.set(Some(now()));
        }
    }

    pub fn take(&self) -> Option<Duration> {
        self.0.take()
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct Histogram {
    pub count: u64,
    pub total_us: u64,
    pub max_us: u64,
    pub bucket_us: u64,
    pub buckets: Vec<u64>,
}

impl Default for Histogram {
    fn default() -> Self {
        Self { count: 0, total_us: 0, max_us: 0, bucket_us: BUCKET_US, buckets: vec![0; BUCKETS] }
    }
}

impl Histogram {
    fn add(&mut self, value: Duration) {
        let us = value.as_micros().min(u64::MAX as u128) as u64;
        let bin = (us / BUCKET_US).min((BUCKETS - 1) as u64) as usize;
        self.buckets[bin] = self.buckets[bin].saturating_add(1);
        self.count = self.count.saturating_add(1);
        self.total_us = self.total_us.saturating_add(us);
        self.max_us = self.max_us.max(us);
    }

    /// Upper bound of the percentile's bin, or the measured maximum for overflow.
    pub fn percentile_ms(&self, percentile: u64) -> Option<f64> {
        if self.count == 0 {
            return None;
        }
        let rank = self.count.saturating_mul(percentile.min(100)).div_ceil(100).max(1);
        let mut seen = 0;
        for (i, count) in self.buckets.iter().enumerate() {
            seen += count;
            if seen >= rank {
                let upper = if i == BUCKETS - 1 { self.max_us } else { ((i + 1) as u64 * BUCKET_US).min(self.max_us) };
                return Some(upper as f64 / 1000.0);
            }
        }
        None
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize, Default)]
pub struct Report {
    pub output: String,
    pub epoch_us: u64,
    pub sampled_at_us: u64,
    pub refresh_millihz: i32,
    pub variable_refresh: bool,
    pub presented: u64,
    pub late_frames: u64,
    pub missed_refresh_intervals: u64,
    pub missing_flip_timestamps: u64,
    pub render_failures: u64,
    pub empty_attempts: u64,
    /// Fixed-refresh work-eligible -> flip time, excluding idle and queued predecessors.
    #[serde(default)]
    pub deadline_observed_us: u64,
    /// Excess time after our request-budget rule, per second of pending work.
    /// This is NOT Apple's animation hitch ratio or optical/input latency.
    pub pending_lateness_ms_per_s: Option<f64>,
    pub request_to_render: Histogram,
    pub render_to_queue: Histogram,
    pub queue_to_flip: Histogram,
    pub request_to_flip: Histogram,
    pub flip_dispatch: Histogram,
    #[serde(default)]
    pub eligible_to_flip: Histogram,
    #[serde(default)]
    pub deadline_lateness: Histogram,
}

#[derive(Clone, Copy)]
pub struct Started {
    requested: Duration,
    rendering: Duration,
    eligible: Duration,
}

struct Pending {
    started: Started,
    queued: Duration,
}

pub struct Frames {
    report: Report,
    requested: Option<Duration>,
    pending: Option<Pending>,
    available_after: Option<Duration>,
    last_log: Duration,
}

impl Frames {
    pub fn new(at: Duration) -> Self {
        Self {
            report: Report { epoch_us: at.as_micros() as u64, ..Default::default() },
            requested: None,
            pending: None,
            available_after: None,
            last_log: at,
        }
    }

    pub fn restart(&mut self, at: Duration) {
        *self = Self::new(at);
    }

    pub fn request(&mut self, at: Duration) {
        if self.requested.is_none() {
            self.requested = Some(at);
        }
    }

    pub fn start(&mut self, at: Duration) -> Started {
        let requested = self.requested.take().unwrap_or(at);
        // A request arriving behind an already queued frame cannot use that
        // frame's flip. Its first full refresh budget starts after that flip.
        Started { requested, rendering: at, eligible: requested.max(self.available_after.unwrap_or(requested)) }
    }

    pub fn queued(&mut self, started: Started, at: Duration, refresh: i32, variable_refresh: bool) {
        if self.report.refresh_millihz != 0
            && (self.report.refresh_millihz != refresh || self.report.variable_refresh != variable_refresh)
        {
            self.restart(at);
        }
        self.report.refresh_millihz = refresh;
        self.report.variable_refresh = variable_refresh;
        self.pending = Some(Pending { started, queued: at });
    }

    pub fn empty(&mut self) {
        self.report.empty_attempts += 1;
    }

    pub fn failed(&mut self) {
        self.report.render_failures += 1;
    }

    pub fn presented(&mut self, flip: Option<Duration>, handled: Duration) {
        let Some(frame) = self.pending.take() else { return };
        self.report.presented += 1;
        self.report.request_to_render.add(frame.started.rendering.saturating_sub(frame.started.requested));
        self.report.render_to_queue.add(frame.queued.saturating_sub(frame.started.rendering));
        // Realtime/missing timestamps are not mixed with CLOCK_MONOTONIC.
        // Never mislabel event-loop dispatch latency as hardware flip latency.
        let flip = flip.filter(|f| *f >= frame.queued && *f <= handled);
        // Without valid metadata, dispatch is only a conservative bound for
        // when later work became eligible, never a reported hardware sample.
        self.available_after = Some(flip.unwrap_or(handled));
        let Some(flip) = flip else {
            self.report.missing_flip_timestamps += 1;
            return;
        };
        let latency = flip.saturating_sub(frame.started.requested);
        self.report.queue_to_flip.add(flip - frame.queued);
        self.report.request_to_flip.add(latency);
        self.report.flip_dispatch.add(handled - flip);
        let eligible_latency = flip.saturating_sub(frame.started.eligible);
        self.report.eligible_to_flip.add(eligible_latency);
        if !self.report.variable_refresh && self.report.refresh_millihz > 0 {
            let interval = Duration::from_nanos(1_000_000_000_000 / self.report.refresh_millihz as u64);
            // One full refresh after the work becomes eligible, plus 1 ms
            // timestamp/submission tolerance. Never count idle gaps.
            let late = flip.saturating_sub(frame.started.eligible + interval + Duration::from_millis(1));
            self.report.deadline_observed_us = self
                .report
                .deadline_observed_us
                .saturating_add(eligible_latency.as_micros().min(u64::MAX as u128) as u64);
            self.report.deadline_lateness.add(late);
            if !late.is_zero() {
                self.report.late_frames += 1;
                self.report.missed_refresh_intervals += late.as_nanos().div_ceil(interval.as_nanos()) as u64;
            }
        }
    }

    pub fn snapshot(&self, output: &str, at: Duration) -> Report {
        let mut report = self.report.clone();
        report.output = output.to_owned();
        report.sampled_at_us = at.as_micros() as u64;
        report.pending_lateness_ms_per_s = if report.deadline_observed_us > 0 {
            Some(report.deadline_lateness.total_us as f64 * 1000.0 / report.deadline_observed_us as f64)
        } else {
            None
        };
        report
    }

    pub fn maybe_log(&mut self, output: &str, at: Duration) {
        if at.saturating_sub(self.last_log) < LOG_INTERVAL {
            return;
        }
        self.last_log = at;
        let r = &self.report;
        tracing::info!(
            target: "whiterose_wm::frame_stats",
            output, presented = r.presented, late_frames = r.late_frames,
            missed_refresh_intervals = r.missed_refresh_intervals,
            request_to_flip_p95_ms = ?r.request_to_flip.percentile_ms(95),
            request_to_flip_p99_ms = ?r.request_to_flip.percentile_ms(99),
            request_to_render_p99_ms = ?r.request_to_render.percentile_ms(99),
            render_to_queue_p99_ms = ?r.render_to_queue.percentile_ms(99),
            flip_dispatch_p99_ms = ?r.flip_dispatch.percentile_ms(99),
            missing_flip_timestamps = r.missing_flip_timestamps,
            deadline_lateness_us = r.deadline_lateness.total_us,
            deadline_observed_us = r.deadline_observed_us,
            "frame timing (cumulative; enable detailed snapshots with cmd=frame_stats)"
        );
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    fn ms(value: u64) -> Duration {
        Duration::from_millis(value)
    }
    fn frame(f: &mut Frames, request: u64, start: u64, queue: u64, flip: u64) {
        f.request(ms(request));
        let begun = f.start(ms(start));
        f.queued(begun, ms(queue), 60_000, false);
        f.presented(Some(ms(flip)), ms(flip + 2));
    }

    #[test]
    fn oldest_coalesced_request_and_kernel_flip_not_dispatch_are_measured() {
        let mut f = Frames::new(ms(0));
        f.request(ms(10));
        frame(&mut f, 12, 14, 16, 26);
        let r = f.snapshot("DP-1", ms(30));
        assert_eq!(r.request_to_render.max_us, 4000);
        assert_eq!(r.render_to_queue.max_us, 2000);
        assert_eq!(r.request_to_flip.max_us, 16000);
        assert_eq!(r.flip_dispatch.max_us, 2000);
        assert_eq!(r.missed_refresh_intervals, 0);
    }

    #[test]
    fn idle_and_empty_frames_are_not_missed_deadlines() {
        let mut f = Frames::new(ms(0));
        frame(&mut f, 1, 2, 3, 10);
        f.start(ms(5000));
        f.empty();
        frame(&mut f, 30_000, 30_001, 30_002, 30_010);
        assert_eq!(f.report.presented, 2);
        assert_eq!(f.report.request_to_flip.count, 2);
        assert_eq!(f.report.missed_refresh_intervals, 0);
    }

    #[test]
    fn a_request_behind_an_existing_flip_gets_its_own_refresh_budget() {
        let mut f = Frames::new(ms(0));
        let first = f.start(ms(1));
        f.queued(first, ms(2), 60_000, false);
        f.request(ms(11)); // The first frame is already queued.
        f.presented(Some(ms(16)), ms(17));
        let second = f.start(ms(17));
        f.queued(second, ms(18), 60_000, false);
        f.presented(Some(ms(33)), ms(34));
        assert_eq!(f.report.request_to_flip.max_us, 22_000);
        assert_eq!(f.report.late_frames, 0);
        assert_eq!(f.report.missed_refresh_intervals, 0);
    }

    #[test]
    fn only_pending_work_counts_and_vrr_starts_a_new_epoch_without_fixed_deadlines() {
        let mut f = Frames::new(ms(0));
        frame(&mut f, 0, 40, 41, 50);
        assert_eq!(f.report.missed_refresh_intervals, 2);
        f.request(ms(60));
        let begun = f.start(ms(70));
        f.queued(begun, ms(80), 60_000, true);
        f.presented(Some(ms(200)), ms(201));
        assert_eq!(f.report.epoch_us, 80_000);
        assert_eq!(f.report.missed_refresh_intervals, 0);
        assert_eq!(f.report.presented, 1);
    }

    #[test]
    fn missing_metadata_and_reset_do_not_invent_hardware_times() {
        let mut f = Frames::new(ms(0));
        let begun = f.start(ms(1));
        f.queued(begun, ms(2), 60_000, false);
        f.presented(None, ms(50));
        assert_eq!(f.report.missing_flip_timestamps, 1);
        assert_eq!(f.report.request_to_flip.count, 0);
        f.restart(ms(100));
        assert_eq!(f.report.presented, 0);
        assert_eq!(f.report.epoch_us, 100_000);
        f.presented(Some(ms(150)), ms(151));
        assert_eq!(f.report.presented, 0);
    }

    #[test]
    fn histograms_stay_bounded_and_include_large_stalls() {
        let mut histogram = Histogram::default();
        for _ in 0..10_000 {
            histogram.add(ms(2));
        }
        assert_eq!(histogram.percentile_ms(99), Some(2.0));
        histogram.add(ms(2000));
        assert_eq!(histogram.buckets.len(), BUCKETS);
        assert_eq!(histogram.max_us, 2_000_000);
        assert_eq!(histogram.buckets[BUCKETS - 1], 1);
        assert_eq!(histogram.percentile_ms(100), Some(2000.0));
    }

    #[test]
    fn outputs_have_independent_pending_requests_and_histograms() {
        let mut first = Frames::new(ms(0));
        let mut second = Frames::new(ms(1));
        first.request(ms(10));
        second.request(ms(20));
        frame(&mut first, 12, 11, 12, 25);
        assert_eq!(first.report.presented, 1);
        assert_eq!(second.report.presented, 0);
        frame(&mut second, 22, 60, 61, 70);
        assert_eq!(first.report.request_to_flip.max_us, 15_000);
        assert_eq!(second.report.request_to_flip.max_us, 50_000);
        assert_eq!(first.report.missed_refresh_intervals, 0);
        assert_eq!(second.report.missed_refresh_intervals, 2);
    }

    #[test]
    fn pending_lateness_has_an_explicit_denominator_and_is_not_diluted_by_idle() {
        let mut f = Frames::new(ms(0));
        frame(&mut f, 0, 1, 2, 50);
        let first = f.snapshot("DP-1", ms(51));
        assert_eq!(first.deadline_observed_us, 50_000);
        assert_eq!(first.deadline_lateness.count, 1);
        assert_eq!(first.deadline_lateness.total_us, 32_333);
        assert_eq!(first.pending_lateness_ms_per_s, Some(646.66));
        let idle = f.snapshot("DP-1", ms(600_000));
        assert_eq!(first.pending_lateness_ms_per_s, idle.pending_lateness_ms_per_s);
        frame(&mut f, 600_000, 600_001, 600_002, 600_010);
        let next = f.snapshot("DP-1", ms(600_011));
        assert_eq!(next.deadline_observed_us, 60_000);
        assert_eq!(next.deadline_lateness.count, 2);
        assert_eq!(next.deadline_lateness.total_us, first.deadline_lateness.total_us);
    }

    #[test]
    fn unobserved_deadline_ratio_serializes_as_unavailable() {
        let f = Frames::new(ms(0));
        let report = f.snapshot("DP-1", ms(1));
        assert_eq!(report.deadline_observed_us, 0);
        assert_eq!(report.pending_lateness_ms_per_s, None);
        assert_eq!(serde_json::to_value(report).unwrap()["pending_lateness_ms_per_s"], serde_json::Value::Null);
    }

    #[test]
    fn vrr_missing_metadata_and_reset_do_not_invent_deadline_ratios() {
        let mut f = Frames::new(ms(0));
        assert_eq!(f.snapshot("DP-1", ms(1)).pending_lateness_ms_per_s, None);
        let start = f.start(ms(2));
        f.queued(start, ms(3), 60_000, false);
        f.presented(None, ms(50));
        assert_eq!(f.report.deadline_lateness.count, 0);
        assert_eq!(f.snapshot("DP-1", ms(51)).pending_lateness_ms_per_s, None);
        let start = f.start(ms(60));
        f.queued(start, ms(61), 60_000, true);
        f.presented(Some(ms(150)), ms(151));
        assert_eq!(f.report.eligible_to_flip.count, 1);
        assert_eq!(f.snapshot("DP-1", ms(152)).pending_lateness_ms_per_s, None);
        f.restart(ms(200));
        assert_eq!(f.report.deadline_lateness.count, 0);
        assert_eq!(f.report.deadline_observed_us, 0);
    }
}
