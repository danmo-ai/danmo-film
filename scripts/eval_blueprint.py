#!/usr/bin/env python3
"""Run the blueprint pipeline on the golden scripts and report quality and cost.

Needs a running API (`make backend`) with a real chat model configured in
Settings; it spends real tokens, so it is not part of `make test` or CI.

For every fixture in rust-server/tests/fixtures/scripts/<name>.txt (+ <name>.json)
it creates a throwaway series and episode, runs the full blueprint, and reports:
  - gate first-pass rate per stage (the first gate call of the stage had no blockers)
  - final story/direction blocking state and craft lint score
  - tokens, cache reads, LLM calls and wall time per stage
  - stages that needed a gate repair turn, and what each review turn changed

To judge a change (a cheaper review model in Settings, say), pass an earlier
report to --compare and read the deltas.
"""

import argparse
import datetime as dt
import json
import pathlib
import sys
import time
import urllib.error
import urllib.request

ROOT = pathlib.Path(__file__).resolve().parent.parent
FIXTURES = ROOT / "rust-server" / "tests" / "fixtures" / "scripts"
STAGES = ["story", "story_review", "direction_intent", "direction_execution", "direction_review"]


def call(base, method, path, body=None, timeout=60):
    data = None if body is None else json.dumps(body).encode()
    request = urllib.request.Request(
        base + path, data=data, method=method, headers={"Content-Type": "application/json"}
    )
    try:
        with urllib.request.urlopen(request, timeout=timeout) as response:
            return json.loads(response.read() or b"{}")
    except urllib.error.HTTPError as error:
        raise RuntimeError(f"{method} {path} -> {error.code}: {error.read().decode(errors='replace')}")


def load_fixtures(names):
    fixtures = []
    for script in sorted(FIXTURES.glob("*.txt")):
        if names and script.stem not in names:
            continue
        meta_path = script.with_suffix(".json")
        meta = json.loads(meta_path.read_text()) if meta_path.exists() else {}
        fixtures.append((script.stem, script.read_text(), meta))
    if not fixtures:
        sys.exit(f"no fixtures matched under {FIXTURES}")
    return fixtures


def run_fixture(base, name, script, meta, model, timeout, switches):
    stamp = dt.datetime.now().strftime("%m%d-%H%M%S")
    series = call(base, "POST", "/api/long-video/series", {"title": f"eval {name} {stamp}"})
    episode = call(
        base,
        "POST",
        f"/api/long-video/series/{series['id']}/episodes",
        {"title": meta.get("title", name), "season_number": 1},
    )
    episode_id = episode["episode"]["id"]
    body = {
        "script_text": script,
        "target_duration_sec": meta.get("target_duration_sec", 60),
        "director_profile_id": meta.get("director_profile_id", "default"),
    }
    if model:
        body["model"] = model
    body.update(switches)
    started = time.time()
    job = call(base, "POST", f"/api/productions/episode/{episode_id}/blueprint/run", body)
    job_id = job["job_id"]
    status = "running"
    error = ""
    report = {}
    while time.time() - started < timeout:
        time.sleep(5)
        current = call(base, "GET", f"/api/jobs/{job_id}")
        status = current.get("status", "")
        if status not in ("running", "queued", "pending"):
            error = current.get("error", "")
            report = current.get("result") or {}
            break
    wall = time.time() - started

    result = {
        "fixture": name,
        "episode_id": episode_id,
        "series_id": series["id"],
        "profile": body["director_profile_id"],
        "target_sec": body["target_duration_sec"],
        "job_status": status,
        "error": error,
        "wall_sec": round(wall, 1),
        "repair_turns": report.get("repair_turns", []),
        "reviews": report.get("reviews", {}),
    }
    try:
        gates = call(base, "POST", f"/api/productions/episode/{episode_id}/revalidate", {}).get("gates", {})
        result["story_blocking"] = gates.get("story", {}).get("blocking")
        result["direction_blocking"] = gates.get("direction", {}).get("blocking")
        result["craft_score"] = gates.get("craft", {}).get("score")
        result["craft_findings"] = [
            f"{row.get('rule')}: {row.get('problem')}" for row in gates.get("craft", {}).get("findings", [])
        ]
    except RuntimeError as exc:
        result["gate_error"] = str(exc)
    try:
        pipeline = call(base, "GET", f"/api/script-parse/pipeline?episode_id={episode_id}")["script_pipeline"]
        shots = pipeline.get("shot_list") or []
        result["scenes"] = len(pipeline.get("scene_index") or [])
        result["shots"] = len(shots)
        result["planned_sec"] = round(sum(float(shot.get("duration_sec") or 0) for shot in shots), 1)
        expect = meta.get("expect", {})
        result["meets_min_scenes"] = result["scenes"] >= expect.get("min_scenes", 1)
    except (RuntimeError, KeyError) as exc:
        result["pipeline_error"] = str(exc)

    runs = call(base, "GET", "/api/model-logs/runs?limit=500").get("runs", [])
    runs = [run for run in runs if run.get("episode_id") == episode_id and run.get("operation") == "blueprint"]
    stages = {}
    for run in runs:
        for step in run.get("steps", []):
            row = stages.setdefault(
                step.get("name", ""),
                {"calls": 0, "input_tokens": 0, "output_tokens": 0, "cache_read_tokens": 0, "duration_ms": 0,
                 "gate_checks": 0, "gate_first_pass": None},
            )
            for key in ("calls", "input_tokens", "output_tokens", "cache_read_tokens", "duration_ms", "gate_checks"):
                row[key] += int(step.get(key) or 0)
            if row["gate_first_pass"] is None and "gate_first_pass" in step:
                row["gate_first_pass"] = bool(step["gate_first_pass"])
    result["stages"] = stages
    return result


def summarize(results):
    first_pass = [
        stage["gate_first_pass"]
        for result in results
        for stage in result.get("stages", {}).values()
        if stage.get("gate_first_pass") is not None
    ]
    scores = [result["craft_score"] for result in results if isinstance(result.get("craft_score"), (int, float))]
    totals = {key: 0 for key in ("input_tokens", "output_tokens", "cache_read_tokens", "calls")}
    for result in results:
        for stage in result.get("stages", {}).values():
            for key in totals:
                totals[key] += stage.get(key, 0)
    approvable = [
        result.get("job_status") == "completed"
        and result.get("story_blocking") is False
        and result.get("direction_blocking") is False
        for result in results
    ]
    reviews = [review for result in results for review in result.get("reviews", {}).values()]
    return {
        "fixtures": len(results),
        "repair_turns": sum(len(result.get("repair_turns", [])) for result in results),
        "review_turns": len(reviews),
        "review_turns_that_changed_nothing": sum(1 for review in reviews if not review.get("changed")),
        "approvable_rate": round(sum(approvable) / len(results), 2) if results else 0,
        "gate_first_pass_rate": round(sum(first_pass) / len(first_pass), 2) if first_pass else None,
        "craft_score_mean": round(sum(scores) / len(scores), 1) if scores else None,
        "wall_sec_total": round(sum(result.get("wall_sec", 0) for result in results), 1),
        **totals,
    }


def print_report(results, summary):
    print()
    print(f"{'fixture':<20} {'status':<10} {'ok':<4} {'craft':>5} {'shots':>5} {'sec':>6} {'wall':>7}  first-pass by stage")
    for result in results:
        ok = result.get("story_blocking") is False and result.get("direction_blocking") is False
        passes = " ".join(
            f"{name}={'Y' if stage['gate_first_pass'] else 'N'}"
            for name, stage in result.get("stages", {}).items()
            if stage.get("gate_first_pass") is not None
        )
        print(
            f"{result['fixture']:<20} {result['job_status']:<10} {'Y' if ok else 'N':<4} "
            f"{result.get('craft_score', '-')!s:>5} {result.get('shots', '-')!s:>5} "
            f"{result.get('planned_sec', '-')!s:>6} {result['wall_sec']:>6}s  {passes}"
        )
        if result.get("repair_turns"):
            print(f"  repaired: {', '.join(result['repair_turns'])}")
        for name, review in result.get("reviews", {}).items():
            craft = ""
            if "craft_before" in review:
                craft = f", craft {review['craft_before']} -> {review['craft_after']}"
            print(f"  {name} review changed {review.get('changed')} records{craft}")
        if result.get("error"):
            print(f"  error: {result['error'][:300]}")
    print()
    print(f"{'stage':<22} {'calls':>6} {'input':>10} {'cached':>10} {'output':>9} {'time':>8}")
    by_stage = {}
    for result in results:
        for name, stage in result.get("stages", {}).items():
            row = by_stage.setdefault(name, {"calls": 0, "input_tokens": 0, "cache_read_tokens": 0, "output_tokens": 0, "duration_ms": 0})
            for key in row:
                row[key] += stage.get(key, 0)
    for name in sorted(by_stage, key=lambda key: STAGES.index(key) if key in STAGES else len(STAGES)):
        row = by_stage[name]
        print(
            f"{name:<22} {row['calls']:>6} {row['input_tokens']:>10} {row['cache_read_tokens']:>10} "
            f"{row['output_tokens']:>9} {row['duration_ms'] / 1000:>7.1f}s"
        )
    print()
    print(json.dumps(summary, ensure_ascii=False, indent=2))


def print_comparison(summary, path):
    before = json.loads(pathlib.Path(path).read_text())["summary"]
    print(f"\n{'metric':<36} {'before':>12} {'now':>12} {'delta':>12}")
    for key, value in summary.items():
        old = before.get(key)
        delta = ""
        if isinstance(value, (int, float)) and isinstance(old, (int, float)):
            delta = f"{round(value - old, 2):+}"
        print(f"{key:<36} {old!s:>12} {value!s:>12} {delta:>12}")


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--base", default="http://127.0.0.1:7803")
    parser.add_argument("--model", default="", help="provider_id/model_id for this run; defaults to Settings")
    parser.add_argument("--review", action="store_true", help="run the review calls")
    parser.add_argument("--thinking", action="store_true", help="let the model think before answering")
    parser.add_argument("--only", nargs="*", default=[], help="fixture names to run")
    parser.add_argument("--timeout", type=int, default=1800, help="seconds per fixture")
    parser.add_argument("--compare", default="", help="earlier report to print deltas against")
    parser.add_argument("--out", default=str(ROOT / "rust-server" / "target" / "eval-blueprint"))
    args = parser.parse_args()

    call(args.base, "GET", "/api/system/health", timeout=10)
    results = []
    for name, script, meta in load_fixtures(set(args.only)):
        print(f"running {name} ({meta.get('director_profile_id', 'default')}, {meta.get('target_duration_sec', 60)}s)...", flush=True)
        try:
            results.append(run_fixture(args.base, name, script, meta, args.model, args.timeout, {"review": args.review, "thinking": args.thinking}))
        except RuntimeError as exc:
            results.append({"fixture": name, "job_status": "error", "error": str(exc), "wall_sec": 0})
    summary = summarize(results)
    print_report(results, summary)
    if args.compare:
        print_comparison(summary, args.compare)
    out = pathlib.Path(args.out)
    out.mkdir(parents=True, exist_ok=True)
    path = out / f"{dt.datetime.now().strftime('%Y%m%d-%H%M%S')}.json"
    path.write_text(json.dumps({"summary": summary, "results": results}, ensure_ascii=False, indent=2))
    print(f"\nreport: {path}")


if __name__ == "__main__":
    main()
