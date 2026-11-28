package bench

import (
	"sort"
	"sync"
	"time"

	"scheduler-study/internal/workload"
)

type Config struct {
	Workers         int
	Kind            workload.Kind
	WorkSize        int64
	Sleep           time.Duration
	MixedRatio      float64
	UnevenHeavyFrac float64
	UnevenHeavyMult float64
	Duration        time.Duration
}

type Sample struct {
	TimeMs     float64
	Goroutines int
}

type TaskStats struct {
	Count  int64
	MeanMs float64
	P50Ms  float64
	P95Ms  float64
	MaxMs  float64
}

type Result struct {
	DurationMs     float64
	Completed      int64
	CompletedCPU   int64
	CompletedIO    int64
	ThroughputPerS float64
	CPUTask        TaskStats
	IOTask         TaskStats
}

func Run(cfg Config, sampleEvery time.Duration, numGoroutine func() int, onSample func(Sample)) Result {
	start := time.Now()

	stopSampler := make(chan struct{})
	samplerDone := make(chan struct{})
	if onSample != nil {
		go func() {
			defer close(samplerDone)
			ticker := time.NewTicker(sampleEvery)
			defer ticker.Stop()
			for {
				select {
				case <-stopSampler:
					return
				case <-ticker.C:
					n := numGoroutine()
					onSample(Sample{
						TimeMs:     float64(time.Since(start).Microseconds()) / 1000,
						Goroutines: n,
					})
				}
			}
		}()
	} else {
		close(samplerDone)
	}

	var rec recorder
	if cfg.Duration > 0 {
		rec = runSustained(cfg)
	} else {
		rec = runBatch(cfg)
	}
	elapsed := time.Since(start)

	close(stopSampler)
	<-samplerDone

	cpu, io := rec.split()
	return Result{
		DurationMs:     float64(elapsed.Microseconds()) / 1000,
		Completed:      int64(len(cpu) + len(io)),
		CompletedCPU:   int64(len(cpu)),
		CompletedIO:    int64(len(io)),
		ThroughputPerS: float64(len(cpu)+len(io)) / elapsed.Seconds(),
		CPUTask:        stats(cpu),
		IOTask:         stats(io),
	}
}

type taskRecord struct {
	io  bool
	dur time.Duration
}

type recorder [][]taskRecord

func (r recorder) split() (cpu, io []time.Duration) {
	for _, per := range r {
		for _, t := range per {
			if t.io {
				io = append(io, t.dur)
			} else {
				cpu = append(cpu, t.dur)
			}
		}
	}
	return cpu, io
}

func stats(d []time.Duration) TaskStats {
	if len(d) == 0 {
		return TaskStats{}
	}
	sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
	var sum time.Duration
	for _, x := range d {
		sum += x
	}
	ms := func(x time.Duration) float64 { return float64(x.Microseconds()) / 1000 }
	pct := func(p float64) time.Duration {
		idx := int(p*float64(len(d)-1) + 0.5)
		return d[idx]
	}
	return TaskStats{
		Count:  int64(len(d)),
		MeanMs: ms(sum) / float64(len(d)),
		P50Ms:  ms(pct(0.50)),
		P95Ms:  ms(pct(0.95)),
		MaxMs:  ms(d[len(d)-1]),
	}
}

func timedTask(p workload.TaskPlan) taskRecord {
	t0 := time.Now()
	workload.RunTask(p)
	return taskRecord{io: p.Kind == workload.IO, dur: time.Since(t0)}
}

func runBatch(cfg Config) recorder {
	var wg sync.WaitGroup
	rec := make(recorder, cfg.Workers)
	wg.Add(cfg.Workers)
	for i := 0; i < cfg.Workers; i++ {
		plan := workload.PlanFor(i, cfg.Workers, cfg.Kind, cfg.WorkSize, cfg.Sleep, cfg.MixedRatio, cfg.UnevenHeavyFrac, cfg.UnevenHeavyMult)
		go func(i int, p workload.TaskPlan) {
			defer wg.Done()
			rec[i] = []taskRecord{timedTask(p)}
		}(i, plan)
	}
	wg.Wait()
	return rec
}

func runSustained(cfg Config) recorder {
	var wg sync.WaitGroup
	rec := make(recorder, cfg.Workers)
	deadline := time.Now().Add(cfg.Duration)
	wg.Add(cfg.Workers)
	for w := 0; w < cfg.Workers; w++ {
		plan := workload.PlanFor(w, cfg.Workers, cfg.Kind, cfg.WorkSize, cfg.Sleep, cfg.MixedRatio, cfg.UnevenHeavyFrac, cfg.UnevenHeavyMult)
		go func(w int, p workload.TaskPlan) {
			defer wg.Done()
			var mine []taskRecord
			for time.Now().Before(deadline) {
				mine = append(mine, timedTask(p))
			}
			rec[w] = mine
		}(w, plan)
	}
	wg.Wait()
	return rec
}
