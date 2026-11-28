package metrics

import (
	"encoding/csv"
	"fmt"
	"os"
	"strconv"
	"time"
)

type SummaryRow struct {
	Timestamp       string
	Label           string
	Workload        string
	Workers         int
	WorkSize        int64
	SleepMs         int64
	MixedRatio      float64
	UnevenHeavyFrac float64
	UnevenHeavyMult float64
	GOMAXPROCS      int
	NumCPU          int
	DurationMs      float64
	Completed       int64
	CompletedCPU    int64
	CompletedIO     int64
	ThroughputPerS  float64
	CPUTaskMeanMs   float64
	CPUTaskP95Ms    float64
	IOTaskMeanMs    float64
	IOTaskP50Ms     float64
	IOTaskP95Ms     float64
	IOTaskMaxMs     float64
	Repeat          int
}

var summaryHeader = []string{
	"timestamp", "label", "workload", "workers", "work_size", "sleep_ms",
	"mixed_ratio", "uneven_heavy_frac", "uneven_heavy_mult",
	"gomaxprocs", "numcpu", "duration_ms", "completed", "completed_cpu", "completed_io",
	"throughput_per_s", "cpu_task_mean_ms", "cpu_task_p95_ms",
	"io_task_mean_ms", "io_task_p50_ms", "io_task_p95_ms", "io_task_max_ms", "repeat",
}

func (r SummaryRow) toRecord() []string {
	return []string{
		r.Timestamp, r.Label, r.Workload,
		strconv.Itoa(r.Workers), strconv.FormatInt(r.WorkSize, 10), strconv.FormatInt(r.SleepMs, 10),
		strconv.FormatFloat(r.MixedRatio, 'f', 4, 64),
		strconv.FormatFloat(r.UnevenHeavyFrac, 'f', 4, 64),
		strconv.FormatFloat(r.UnevenHeavyMult, 'f', 4, 64),
		strconv.Itoa(r.GOMAXPROCS), strconv.Itoa(r.NumCPU),
		f3(r.DurationMs), strconv.FormatInt(r.Completed, 10),
		strconv.FormatInt(r.CompletedCPU, 10), strconv.FormatInt(r.CompletedIO, 10),
		strconv.FormatFloat(r.ThroughputPerS, 'f', 4, 64),
		f3(r.CPUTaskMeanMs), f3(r.CPUTaskP95Ms),
		f3(r.IOTaskMeanMs), f3(r.IOTaskP50Ms), f3(r.IOTaskP95Ms), f3(r.IOTaskMaxMs),
		strconv.Itoa(r.Repeat),
	}
}

func f3(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }

func AppendSummaryCSV(path string, row SummaryRow) error {
	row.Timestamp = time.Now().Format(time.RFC3339)
	_, err := os.Stat(path)
	needsHeader := os.IsNotExist(err)

	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	w := csv.NewWriter(f)
	defer w.Flush()

	if needsHeader {
		if err := w.Write(summaryHeader); err != nil {
			return err
		}
	}
	return w.Write(row.toRecord())
}

type GoroutineSample struct {
	TimeMs float64
	Count  int64
}

func WriteGoroutineCSV(path string, samples []GoroutineSample) error {
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	defer f.Close()

	w := csv.NewWriter(f)
	defer w.Flush()

	if err := w.Write([]string{"time_ms", "num_goroutines"}); err != nil {
		return err
	}
	for _, s := range samples {
		if err := w.Write([]string{f3(s.TimeMs), strconv.FormatInt(s.Count, 10)}); err != nil {
			return err
		}
	}
	return nil
}
