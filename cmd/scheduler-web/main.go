package main

import (
	"context"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/trace"
	"sync"
	"time"

	"scheduler-study/internal/bench"
	"scheduler-study/internal/workload"
)

//go:embed static
var staticFS embed.FS

const (
	maxWorkers    = 200_000
	maxWorkSize   = 2_000_000_000
	maxSleepMs    = 5_000
	maxDurationMs = 60_000
	minSampleMs   = 10

	stateSampleInterval = 300 * time.Millisecond
)

var runMu sync.Mutex

func main() {
	addr := flag.String("addr", "127.0.0.1:8787", "address to listen on")
	flag.Parse()

	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.FS(sub)))
	mux.HandleFunc("/api/system", handleSystem)
	mux.HandleFunc("/api/run", handleRun)

	log.Printf("scheduler-web: http://%s (Ctrl+C to stop)", *addr)
	log.Fatal(http.ListenAndServe(*addr, mux))
}

func handleSystem(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"numCPU":     runtime.NumCPU(),
		"gomaxprocs": runtime.GOMAXPROCS(0),
		"goVersion":  runtime.Version(),
	})
}

type runParams struct {
	Workers         int
	Kind            workload.Kind
	WorkSizeM       float64
	SleepMs         int
	MixedRatio      float64
	UnevenHeavyFrac float64
	UnevenHeavyMult float64
	GOMAXPROCS      int
	DurationMs      int
	SampleMs        int
}

func parseRunParams(q map[string][]string) (runParams, error) {
	get := func(key, def string) string {
		if v, ok := q[key]; ok && len(v) > 0 && v[0] != "" {
			return v[0]
		}
		return def
	}
	getInt := func(key string, def int) (int, error) {
		var v int
		_, err := fmt.Sscanf(get(key, fmt.Sprint(def)), "%d", &v)
		return v, err
	}
	getFloat := func(key string, def float64) (float64, error) {
		var v float64
		_, err := fmt.Sscanf(get(key, fmt.Sprint(def)), "%g", &v)
		return v, err
	}

	p := runParams{}
	var err error
	if p.Workers, err = getInt("workers", 100); err != nil {
		return p, fmt.Errorf("workers: %w", err)
	}
	p.Kind = workload.Kind(get("workload", "cpu"))
	if p.WorkSizeM, err = getFloat("workSizeM", 20); err != nil {
		return p, fmt.Errorf("workSizeM: %w", err)
	}
	if p.SleepMs, err = getInt("sleepMs", 50); err != nil {
		return p, fmt.Errorf("sleepMs: %w", err)
	}
	if p.MixedRatio, err = getFloat("mixedRatio", 0.5); err != nil {
		return p, fmt.Errorf("mixedRatio: %w", err)
	}
	if p.UnevenHeavyFrac, err = getFloat("unevenHeavyFrac", 0.1); err != nil {
		return p, fmt.Errorf("unevenHeavyFrac: %w", err)
	}
	if p.UnevenHeavyMult, err = getFloat("unevenHeavyMult", 20); err != nil {
		return p, fmt.Errorf("unevenHeavyMult: %w", err)
	}
	if p.GOMAXPROCS, err = getInt("gomaxprocs", 0); err != nil {
		return p, fmt.Errorf("gomaxprocs: %w", err)
	}
	if p.DurationMs, err = getInt("durationMs", 0); err != nil {
		return p, fmt.Errorf("durationMs: %w", err)
	}
	if p.SampleMs, err = getInt("sampleMs", 50); err != nil {
		return p, fmt.Errorf("sampleMs: %w", err)
	}

	switch p.Kind {
	case workload.CPU, workload.IO, workload.Mixed, workload.Uneven:
	default:
		return p, fmt.Errorf("unknown workload kind %q", p.Kind)
	}
	if p.Workers < 1 || p.Workers > maxWorkers {
		return p, fmt.Errorf("workers must be in [1, %d]", maxWorkers)
	}
	if p.WorkSizeM < 0 || p.WorkSizeM*1_000_000 > maxWorkSize {
		return p, fmt.Errorf("workSizeM too large")
	}
	if p.SleepMs < 0 || p.SleepMs > maxSleepMs {
		return p, fmt.Errorf("sleepMs must be in [0, %d]", maxSleepMs)
	}
	if p.DurationMs < 0 || p.DurationMs > maxDurationMs {
		return p, fmt.Errorf("durationMs must be in [0, %d]", maxDurationMs)
	}
	if p.SampleMs < minSampleMs {
		p.SampleMs = minSampleMs
	}
	return p, nil
}

type eventSender struct {
	mu sync.Mutex
	w  http.ResponseWriter
	f  http.Flusher
}

func (s *eventSender) send(event string, payload any) {
	b, err := json.Marshal(payload)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", event, b)
	s.f.Flush()
}

func handleRun(w http.ResponseWriter, r *http.Request) {
	p, err := parseRunParams(r.URL.Query())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	if !runMu.TryLock() {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "another run is already in progress on this server"})
		return
	}
	defer runMu.Unlock()

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	if p.GOMAXPROCS > 0 {
		runtime.GOMAXPROCS(p.GOMAXPROCS)
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	sender := &eventSender{w: w, f: flusher}

	sender.send("start", map[string]any{
		"workers":    p.Workers,
		"workload":   string(p.Kind),
		"gomaxprocs": runtime.GOMAXPROCS(0),
		"numCPU":     runtime.NumCPU(),
	})

	eligible, skipReason := ganttEligible(p)
	tracePath := filepath.Join(os.TempDir(), "scheduler-web-run.trace")
	var traceFile *os.File
	if eligible {
		traceFile, err = os.Create(tracePath)
		if err == nil {
			if err := trace.Start(traceFile); err != nil {
				traceFile.Close()
				traceFile = nil
				eligible = false
				skipReason = "не удалось запустить runtime/trace: " + err.Error()
			}
		} else {
			traceFile = nil
			eligible = false
			skipReason = "не удалось создать файл трассировки: " + err.Error()
		}
	}

	stopStates := make(chan struct{})
	statesDone := make(chan struct{})
	go func() {
		defer close(statesDone)
		ticker := time.NewTicker(stateSampleInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stopStates:
				return
			case <-ticker.C:
				sender.send("states", sampleGoroutineStates())
			}
		}
	}()

	cfg := bench.Config{
		Workers:         p.Workers,
		Kind:            p.Kind,
		WorkSize:        int64(p.WorkSizeM * 1_000_000),
		Sleep:           time.Duration(p.SleepMs) * time.Millisecond,
		MixedRatio:      p.MixedRatio,
		UnevenHeavyFrac: p.UnevenHeavyFrac,
		UnevenHeavyMult: p.UnevenHeavyMult,
		Duration:        time.Duration(p.DurationMs) * time.Millisecond,
	}

	ctx := r.Context()
	result := bench.Run(cfg, time.Duration(p.SampleMs)*time.Millisecond, runtime.NumGoroutine, func(s bench.Sample) {
		select {
		case <-ctx.Done():
			return
		default:
		}
		sender.send("sample", map[string]any{
			"tMs":        s.TimeMs,
			"goroutines": s.Goroutines,
		})
	})

	close(stopStates)
	<-statesDone

	if traceFile != nil {
		trace.Stop()
		traceFile.Close()
	}

	sender.send("done", map[string]any{
		"durationMs":     result.DurationMs,
		"completed":      result.Completed,
		"throughputPerS": result.ThroughputPerS,
		"gomaxprocs":     runtime.GOMAXPROCS(0),
		"numCPU":         runtime.NumCPU(),
	})

	if !eligible {
		sender.send("ganttSkipped", map[string]string{"reason": skipReason})
		return
	}

	gctx, cancel := context.WithTimeout(context.Background(), ganttTraceTimeout)
	defer cancel()
	gantt, err := buildGantt(gctx, tracePath, runtime.GOMAXPROCS(0))
	if err != nil {
		sender.send("ganttSkipped", map[string]string{"reason": "не удалось разобрать трассировку: " + err.Error()})
		return
	}
	sender.send("gantt", gantt)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
