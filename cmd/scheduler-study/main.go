package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"runtime/trace"
	"time"

	"scheduler-study/internal/bench"
	"scheduler-study/internal/metrics"
	"scheduler-study/internal/workload"
)

func main() {
	var (
		workers  = flag.Int("workers", 100, "number of concurrently spawned tasks/goroutines")
		kindFlag = flag.String("workload", "cpu", "workload type: cpu|io|mixed|uneven")
		workSize = flag.Int64("work-size", 20_000_000, "iterations of CPU work per cpu task")
		sleepFor = flag.Duration("sleep", 50*time.Millisecond, "sleep duration per io task")

		mixedRatio      = flag.Float64("mixed-ratio", 0.5, "fraction of tasks that are CPU-bound in mixed workload")
		unevenHeavyFrac = flag.Float64("uneven-heavy-frac", 0.1, "fraction of tasks that are 'heavy' in uneven workload")
		unevenHeavyMult = flag.Float64("uneven-heavy-mult", 20, "how many times heavier a 'heavy' task is vs a normal one")

		gomaxprocs = flag.Int("gomaxprocs", 0, "override GOMAXPROCS for this run (0 = leave the runtime default)")
		duration   = flag.Duration("duration", 0, "if > 0, run in sustained mode for this long instead of a one-shot batch of --workers tasks")

		tracePath    = flag.String("trace", "", "if set, record a runtime/trace to this file for the duration of the run")
		outCSV       = flag.String("out", "", "if set, append a one-line summary of this run to this CSV file")
		goroutineCSV = flag.String("goroutine-csv", "", "if set, write a goroutine-count time series for this run to this CSV file")
		sampleEvery  = flag.Duration("sample-every", 20*time.Millisecond, "sampling interval for the goroutine-count time series")

		label  = flag.String("label", "", "free-text experiment label, stored in the summary CSV")
		repeat = flag.Int("repeat", 1, "repeat index of this run, stored in the summary CSV")
	)
	flag.Parse()

	if *gomaxprocs > 0 {
		runtime.GOMAXPROCS(*gomaxprocs)
	}

	if *tracePath != "" {
		f, err := os.Create(*tracePath)
		if err != nil {
			fmt.Fprintln(os.Stderr, "scheduler-study: create trace file:", err)
			os.Exit(1)
		}
		defer f.Close()
		if err := trace.Start(f); err != nil {
			fmt.Fprintln(os.Stderr, "scheduler-study: start trace:", err)
			os.Exit(1)
		}
		defer trace.Stop()
	}

	cfg := bench.Config{
		Workers:         *workers,
		Kind:            workload.Kind(*kindFlag),
		WorkSize:        *workSize,
		Sleep:           *sleepFor,
		MixedRatio:      *mixedRatio,
		UnevenHeavyFrac: *unevenHeavyFrac,
		UnevenHeavyMult: *unevenHeavyMult,
		Duration:        *duration,
	}

	var samples []metrics.GoroutineSample
	var onSample func(bench.Sample)
	if *goroutineCSV != "" {
		onSample = func(s bench.Sample) {
			samples = append(samples, metrics.GoroutineSample{TimeMs: s.TimeMs, Count: int64(s.Goroutines)})
		}
	}

	result := bench.Run(cfg, *sampleEvery, runtime.NumGoroutine, onSample)

	fmt.Printf(
		"workload=%s workers=%d work_size=%d sleep=%s gomaxprocs=%d numcpu=%d duration_ms=%.3f completed=%d (cpu=%d io=%d) throughput_per_s=%.2f io_task_mean_ms=%.3f\n",
		*kindFlag, *workers, *workSize, *sleepFor, runtime.GOMAXPROCS(0), runtime.NumCPU(),
		result.DurationMs, result.Completed, result.CompletedCPU, result.CompletedIO,
		result.ThroughputPerS, result.IOTask.MeanMs,
	)

	if *outCSV != "" {
		row := metrics.SummaryRow{
			Label:           *label,
			Workload:        *kindFlag,
			Workers:         *workers,
			WorkSize:        *workSize,
			SleepMs:         sleepFor.Milliseconds(),
			MixedRatio:      *mixedRatio,
			UnevenHeavyFrac: *unevenHeavyFrac,
			UnevenHeavyMult: *unevenHeavyMult,
			GOMAXPROCS:      runtime.GOMAXPROCS(0),
			NumCPU:          runtime.NumCPU(),
			DurationMs:      result.DurationMs,
			Completed:       result.Completed,
			CompletedCPU:    result.CompletedCPU,
			CompletedIO:     result.CompletedIO,
			ThroughputPerS:  result.ThroughputPerS,
			CPUTaskMeanMs:   result.CPUTask.MeanMs,
			CPUTaskP95Ms:    result.CPUTask.P95Ms,
			IOTaskMeanMs:    result.IOTask.MeanMs,
			IOTaskP50Ms:     result.IOTask.P50Ms,
			IOTaskP95Ms:     result.IOTask.P95Ms,
			IOTaskMaxMs:     result.IOTask.MaxMs,
			Repeat:          *repeat,
		}
		if err := metrics.AppendSummaryCSV(*outCSV, row); err != nil {
			fmt.Fprintln(os.Stderr, "scheduler-study: append summary csv:", err)
			os.Exit(1)
		}
	}

	if *goroutineCSV != "" {
		if err := metrics.WriteGoroutineCSV(*goroutineCSV, samples); err != nil {
			fmt.Fprintln(os.Stderr, "scheduler-study: write goroutine csv:", err)
			os.Exit(1)
		}
	}
}
