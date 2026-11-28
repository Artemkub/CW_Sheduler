import json
import re
import statistics
import subprocess
import sys
from collections import defaultdict

LINE = re.compile(
    r'^M=(-?\d+) P=(-?\d+) G=(-?\d+) StateTransition Time=(\d+) '
    r'Resource=(Goroutine|Proc)\((\d+)\) Reason="([^"]*)" .*? (\w+)->(\w+)$')


def parse(trace_path):
    out = subprocess.run(["go", "tool", "trace", "-d=parsed", trace_path],
                         capture_output=True, text=True, encoding="utf-8",
                         errors="replace", check=True).stdout
    gev, pev = [], []
    for line in out.splitlines():
        m = LINE.match(line)
        if not m:
            continue
        _, p, g, t, kind, rid, reason, frm, to = m.groups()
        ev = dict(P=int(p), G=int(g), t=int(t), id=int(rid),
                  reason=reason, frm=frm, to=to)
        (gev if kind == "Goroutine" else pev).append(ev)
    gev.sort(key=lambda e: e["t"])
    pev.sort(key=lambda e: e["t"])
    return gev, pev


def dstats(xs_ns):
    if not xs_ns:
        return dict(n=0)
    xs = sorted(x / 1e6 for x in xs_ns)
    def pct(q):
        return xs[min(len(xs) - 1, int(q * (len(xs) - 1) + 0.5))]
    return dict(n=len(xs), mean_ms=round(statistics.mean(xs), 3),
                p50_ms=round(pct(0.5), 3), p95_ms=round(pct(0.95), 3),
                max_ms=round(xs[-1], 3), sum_ms=round(sum(xs), 3))


def analyze(trace_path):
    gev, pev = parse(trace_path)
    t0 = min(e["t"] for e in gev)
    t1 = max(e["t"] for e in gev)

    created_by_main = {}
    first_run_p = {}
    runnable_since = {}
    park = {}
    waits = defaultdict(list)
    sleep_actual = []
    wake_same_p = [0, 0]
    main_preempt = []
    first_create = None
    total_runnable_ns = 0

    for e in gev:
        gid, frm, to = e["id"], e["frm"], e["to"]
        if frm == "NotExist" and to == "Runnable":
            if e["G"] == 1:
                created_by_main[gid] = e["P"]
                if first_create is None:
                    first_create = e["t"]
            runnable_since[gid] = (e["t"], "created", e["P"])
        elif to == "Runnable" and frm == "Running":
            cause = "preempted" if e["reason"] == "preempted" else (e["reason"] or "yield")
            runnable_since[gid] = (e["t"], cause, e["P"])
        elif frm == "Running" and to == "Waiting":
            park[gid] = (e["t"], e["reason"])
        elif frm == "Waiting" and to == "Runnable":
            cause = "woken"
            if gid in park:
                pt, preason = park.pop(gid)
                if preason == "sleep":
                    cause = "woken_sleep"
                    sleep_actual.append(e["t"] - pt)
            runnable_since[gid] = (e["t"], cause, e["P"])
        elif frm == "Runnable" and to == "Running":
            if gid not in first_run_p:
                first_run_p[gid] = e["P"]
            if gid in runnable_since:
                rt, cause, rp = runnable_since.pop(gid)
                w = e["t"] - rt
                waits[cause].append(w)
                total_runnable_ns += w
                if cause == "woken_sleep":
                    wake_same_p[0 if rp == e["P"] else 1] += 1
                if gid == 1 and cause == "preempted":
                    main_preempt.append((round((rt - t0) / 1e6, 3), round(w / 1e6, 3)))

    moved = [g for g, p in created_by_main.items()
             if g in first_run_p and first_run_p[g] != p]
    p_idle = sum(1 for e in pev if e["frm"] == "Running" and e["to"] == "Idle")
    exits = [e["t"] for e in gev if e["to"] == "NotExist"]
    lo = first_create if first_create is not None else t0
    hi = max(exits) if exits else t1
    idle_since, idle_ns = {}, 0
    for e in pev:
        if e["to"] == "Idle":
            idle_since[e["id"]] = max(e["t"], lo)
        elif e["frm"] == "Idle" and e["id"] in idle_since:
            st_ = idle_since.pop(e["id"])
            idle_ns += max(0, min(e["t"], hi) - st_)
    for pid, st_ in idle_since.items():
        idle_ns += max(0, hi - st_)
    span_ms = (t1 - t0) / 1e6
    return dict(
        trace=trace_path,
        span_ms=round(span_ms, 3),
        goroutines_created_by_main=len(created_by_main),
        first_ran_on_other_p=len(moved),
        first_ran_on_other_p_frac=round(len(moved) / max(1, len(created_by_main)), 4),
        creation_ps=sorted(set(created_by_main.values())),
        runnable_wait={k: dstats(v) for k, v in sorted(waits.items())},
        total_runnable_ms=round(total_runnable_ns / 1e6, 3),
        runnable_ms_per_s=round(total_runnable_ns / 1e6 / (span_ms / 1000), 3) if span_ms else 0,
        sleep_actual=dstats(sleep_actual),
        woken_sleepers_ran_on_same_p=wake_same_p[0],
        woken_sleepers_ran_on_other_p=wake_same_p[1],
        main_goroutine_preemptions=main_preempt,
        first_create_ms=round(((first_create or t0) - t0) / 1e6, 3),
        p_running_to_idle=p_idle,
        p_idle_ms_in_batch=round(idle_ns / 1e6, 3),
        batch_span_ms=round((hi - lo) / 1e6, 3),
    )


if __name__ == "__main__":
    res = analyze(sys.argv[1])
    if "--json" in sys.argv:
        with open(sys.argv[sys.argv.index("--json") + 1], "w", encoding="utf-8") as f:
            json.dump(res, f, ensure_ascii=False, indent=1)
    print(json.dumps(res, ensure_ascii=False, indent=1))
