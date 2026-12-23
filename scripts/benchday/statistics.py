"""Batch-level statistics; frames and repeated UI events are not independent trials."""
import math
import random
import statistics


def describe(values):
    data = sorted(v for v in values if isinstance(v, (int, float)) and math.isfinite(v))
    if not data:
        return {"n": 0, "mean": None, "median": None, "p95": None, "p99": None, "max": None}
    return {"n": len(data), "mean": statistics.mean(data), "median": statistics.median(data),
            "p95": data[math.ceil(.95 * len(data)) - 1], "p99": data[math.ceil(.99 * len(data)) - 1],
            "max": data[-1]}


def paired_interval(differences, seed=1729, draws=2000):
    """Percentile bootstrap of paired *batch* differences, not individual events."""
    data = list(differences)
    if len(data) < 3:
        return {"pairs": len(data), "mean_difference": statistics.mean(data) if data else None,
                "ci95": None, "note": "Fewer than three paired batches: no confidence interval."}
    rng = random.Random(seed)
    means = sorted(statistics.mean(rng.choices(data, k=len(data))) for _ in range(draws))
    return {"pairs": len(data), "mean_difference": statistics.mean(data),
            "ci95": [means[math.floor(.025 * draws)], means[min(draws - 1, math.ceil(.975 * draws) - 1)]],
            "note": "Exploratory batch bootstrap; small samples and changing background activity limit certainty."}


def quality(phase, baseline):
    """Comfort thresholds, not hardware safety limits or universal UX standards."""
    checks = {
        "navigation_p95_ms": (1500, 2),
        "scroll_p95_ms": (150, 2),
        "document_open_median_ms": (3000, 2),
    }
    failures = []
    for name, (floor, multiplier) in checks.items():
        value, reference = phase.get(name), baseline.get(name)
        if value is None or reference is None:
            failures.append(f"{name}: missing measurement")
        elif value > max(floor, reference * multiplier):
            failures.append(f"{name}: exceeded comfort threshold")
    if phase.get("video_drop_percent") is None:
        failures.append("video: missing measurement")
    elif phase["video_drop_percent"] > max(1, baseline.get("video_drop_percent", 0) + 1):
        failures.append("video: dropped frames exceeded comfort threshold")
    return failures


def summarize(pairs, requested, repeats, minimum=3):
    levels = []
    for budget in requested:
        rows = [p for p in pairs if p["budget"] == budget]
        complete = len(rows) == repeats if repeats is not None else len(rows) >= minimum
        required = repeats if repeats is not None else minimum
        passed = complete and all(not row["failures"] for row in rows)
        intervals = {}
        for key in ("navigation_p95_ms", "scroll_p95_ms", "document_open_median_ms", "video_drop_percent"):
            intervals[key] = paired_interval([p["loaded"][key] - p["baseline"][key] for p in rows])
        trends = {}
        if len(rows) >= 6:
            count = len(rows) // 3
            for key in ("scroll_p95_ms", "document_open_median_ms", "video_drop_percent"):
                trends[key] = {"first_third_mean": statistics.mean(p["loaded"][key] for p in rows[:count]),
                               "last_third_mean": statistics.mean(p["loaded"][key] for p in rows[-count:])}
        levels.append({"budget": budget, "completed_pairs": len(rows), "required_pairs": required,
                       "status": ("comfortable_in_test" if required >= 3 else "preliminary") if passed else
                                 ("not_comfortable_in_test" if complete else "not_fully_tested"),
                       "passing_pairs": sum(not p["failures"] for p in rows), "paired_differences": intervals,
                       "descriptive_time_trends": trends})
    good = [r["budget"] for r in levels if r["status"] == "comfortable_in_test"]
    return {"highest_tested_comfortable_budget": max(good, default=None), "levels": levels,
            "scope": "These are tested job budgets with fixed daily-use activities, not an absolute laptop maximum."}
