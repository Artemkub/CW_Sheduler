#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
BIN=./scheduler-study.exe
RESULTS=results
TRACES=traces
REPEATS=5

rm -rf "$RESULTS" "$TRACES"
mkdir -p "$RESULTS" "$TRACES"

{
  echo "date: $(date -Iseconds)"
  go version
  powershell -NoProfile -Command "(Get-CimInstance Win32_Processor).Name; (Get-CimInstance Win32_OperatingSystem).Caption + ' ' + (Get-CimInstance Win32_OperatingSystem).Version; powercfg /getactivescheme" 2>/dev/null || true
} > "$RESULTS/environment.txt"

echo "== warm-up (not recorded) =="
$BIN --workers 1000 --workload cpu --work-size 5000000 >/dev/null

echo "== Experiment 1: number of concurrently spawned tasks =="
for r in $(seq 1 $REPEATS); do
  for workers in 10 100 1000 10000; do
    gcsv=""
    if [ "$r" = "1" ]; then gcsv="--goroutine-csv $RESULTS/exp1_goroutines_w${workers}.csv"; fi
    $BIN --workers "$workers" --workload cpu --work-size 10000000 \
         --out "$RESULTS/exp1_task_count.csv" --label "exp1_workers_${workers}" --repeat "$r" $gcsv
  done
done
$BIN --workers 10000 --workload cpu --work-size 10000000 \
     --goroutine-csv "$RESULTS/exp1_traced_goroutines_w10000.csv" \
     --trace "$TRACES/exp1_w10000.trace" >/dev/null
GODEBUG=schedtrace=20 $BIN --workers 10000 --workload cpu --work-size 10000000 \
     --goroutine-csv "$RESULTS/exp1_schedtrace_goroutines_w10000.csv" \
     2>"$TRACES/schedtrace_exp1_w10000.txt" >/dev/null

echo "== Experiment 2: CPU workload intensity =="
for r in $(seq 1 $REPEATS); do
  for size in 1000000 10000000 50000000 150000000; do
    $BIN --workers 100 --workload cpu --work-size "$size" \
         --out "$RESULTS/exp2_intensity.csv" --label "exp2_size_${size}" --repeat "$r"
  done
done

echo "== Experiment 3: GOMAXPROCS variation =="
for r in $(seq 1 $REPEATS); do
  for g in 1 2 4 6 8 10 12; do
    GOMAXPROCS=$g $BIN --workers 1000 --workload cpu --work-size 5000000 \
         --out "$RESULTS/exp3_gomaxprocs.csv" --label "exp3_gomaxprocs_${g}" --repeat "$r"
  done
done
for g in 1 6 12; do
  GOMAXPROCS=$g GODEBUG=schedtrace=50 $BIN --workers 1000 --workload cpu --work-size 5000000 \
       2>"$TRACES/schedtrace_exp3_gomaxprocs${g}.txt" >/dev/null
done

echo "== Experiment 4: uneven load / work stealing =="
for r in $(seq 1 $REPEATS); do
  $BIN --workers 200 --workload uneven --uneven-heavy-frac 0.1 --uneven-heavy-mult 20 --work-size 5000000 \
       --out "$RESULTS/exp4_uneven.csv" --label "exp4_uneven" --repeat "$r"
  $BIN --workers 200 --workload cpu --work-size 5000000 \
       --out "$RESULTS/exp4_uneven.csv" --label "exp4_uniform_baseline" --repeat "$r"
done
$BIN --workers 200 --workload uneven --uneven-heavy-frac 0.1 --uneven-heavy-mult 20 --work-size 5000000 \
     --trace "$TRACES/exp4_uneven.trace" >/dev/null
$BIN --workers 200 --workload cpu --work-size 5000000 \
     --trace "$TRACES/exp4_uniform.trace" >/dev/null

echo "== Experiment 5: workload type comparison (sustained load) =="
for r in $(seq 1 $REPEATS); do
  for wl in cpu io mixed; do
    gcsv=""
    if [ "$r" = "1" ]; then gcsv="--goroutine-csv $RESULTS/exp5_goroutines_${wl}.csv"; fi
    $BIN --workers 100 --workload "$wl" --work-size 5000000 --sleep 20ms --mixed-ratio 0.5 \
         --duration 3s --out "$RESULTS/exp5_workload_types.csv" --label "exp5_${wl}" --repeat "$r" $gcsv
  done
done
for wl in cpu io mixed; do
  $BIN --workers 100 --workload "$wl" --work-size 5000000 --sleep 20ms --mixed-ratio 0.5 \
       --duration 2s --trace "$TRACES/exp5_${wl}.trace" >/dev/null
done

echo "== Experiment 6: mixed load vs GOMAXPROCS (two-level scheduling) =="
for r in $(seq 1 $REPEATS); do
  for g in 6 8 10 11 12; do
    GOMAXPROCS=$g $BIN --workers 100 --workload mixed --work-size 5000000 --sleep 20ms --mixed-ratio 0.5 \
         --duration 3s --out "$RESULTS/exp6_mixed_gomaxprocs.csv" --label "exp6_gomaxprocs_${g}" --repeat "$r"
  done
done
for g in 6 8 10 11 12; do
  GOMAXPROCS=$g $BIN --workers 100 --workload mixed --work-size 5000000 --sleep 20ms --mixed-ratio 0.5 \
       --duration 2s --trace "$TRACES/exp6_mixed_g${g}.trace" >/dev/null
  GOMAXPROCS=$g $BIN --workers 100 --workload cpu --work-size 5000000 \
       --duration 2s --trace "$TRACES/exp6_cpu_g${g}.trace" >/dev/null
done

echo "== Experiment 6b: control -- GOMAXPROCS=10 plus an external process that keeps the remaining 2 logical CPUs busy =="
exp6b_with_hog() {
  GOMAXPROCS=2 $BIN --workers 2 --workload cpu --work-size 5000000 --duration "$1" >/dev/null &
  HOG=$!
  sleep 0.3
  shift
  "$@"
  wait $HOG
}
for r in $(seq 1 $REPEATS); do
  exp6b_with_hog 4s env GOMAXPROCS=10 $BIN --workers 100 --workload mixed --work-size 5000000 --sleep 20ms        --mixed-ratio 0.5 --duration 3s --out "$RESULTS/exp6b_control.csv" --label "exp6b_g10_plus_external_2" --repeat "$r"
done
exp6b_with_hog 3s env GOMAXPROCS=10 $BIN --workers 100 --workload mixed --work-size 5000000 --sleep 20ms      --mixed-ratio 0.5 --duration 2s --trace "$TRACES/exp6b_mixed_g10_external.trace" >/dev/null
exp6b_with_hog 3s env GOMAXPROCS=10 $BIN --workers 100 --workload cpu --work-size 5000000      --duration 2s --trace "$TRACES/exp6b_cpu_g10_external.trace" >/dev/null

echo "All experiments complete. Raw results in $RESULTS/, traces in $TRACES/."
