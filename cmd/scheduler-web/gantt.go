package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"time"
)

const (
	ganttMaxWorkers    = 2000
	ganttMaxDurationMs = 5000
	ganttMaxSegments   = 6000
)

func ganttEligible(p runParams) (bool, string) {
	if p.Workers > ganttMaxWorkers {
		return false, fmt.Sprintf("слишком много задач (%d > %d) — диаграмма по P была бы нечитаемой", p.Workers, ganttMaxWorkers)
	}
	if p.DurationMs > ganttMaxDurationMs {
		return false, fmt.Sprintf("устойчивый режим длиннее %d мс — трасса была бы слишком большой", ganttMaxDurationMs)
	}
	return true, ""
}

type GanttSegment struct {
	P       int     `json:"p"`
	G       int     `json:"g"`
	StartMs float64 `json:"startMs"`
	EndMs   float64 `json:"endMs"`
}

type GanttResult struct {
	Procs     int            `json:"procs"`
	TotalMs   float64        `json:"totalMs"`
	Segments  []GanttSegment `json:"segments"`
	Truncated bool           `json:"truncated"`
}

var stateTransitionRe = regexp.MustCompile(`^M=\S+ P=(-?\d+) G=(-?\d+) StateTransition Time=(\d+) Resource=Goroutine\((\d+)\).*\s(\S+)->(\S+)\s*$`)

type runningStart struct {
	p int
	t int64
}

func buildGantt(ctx context.Context, tracePath string, procs int) (GanttResult, error) {
	cmd := exec.CommandContext(ctx, "go", "tool", "trace", "-d=parsed", tracePath)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return GanttResult{}, err
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return GanttResult{}, err
	}

	starts := make(map[int]runningStart)
	var segments []GanttSegment
	var minTime, maxTime int64 = -1, -1
	truncated := false

	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		m := stateTransitionRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		p, _ := strconv.Atoi(m[1])
		t, _ := strconv.ParseInt(m[3], 10, 64)
		g, _ := strconv.Atoi(m[4])
		oldState, newState := m[5], m[6]

		if minTime == -1 || t < minTime {
			minTime = t
		}
		if t > maxTime {
			maxTime = t
		}

		if newState == "Running" {
			starts[g] = runningStart{p: p, t: t}
			continue
		}
		if oldState == "Running" {
			if s, ok := starts[g]; ok {
				segments = append(segments, GanttSegment{P: s.p, G: g, StartMs: float64(s.t), EndMs: float64(t)})
				delete(starts, g)
				if len(segments) >= ganttMaxSegments {
					truncated = true
					break
				}
			}
		}
	}
	_ = sc.Err()
	_ = cmd.Wait()

	if minTime == -1 {
		return GanttResult{Procs: procs}, nil
	}
	for i := range segments {
		segments[i].StartMs = (segments[i].StartMs - float64(minTime)) / 1e6
		segments[i].EndMs = (segments[i].EndMs - float64(minTime)) / 1e6
	}
	sort.Slice(segments, func(i, j int) bool { return segments[i].StartMs < segments[j].StartMs })

	return GanttResult{
		Procs:     procs,
		TotalMs:   float64(maxTime-minTime) / 1e6,
		Segments:  segments,
		Truncated: truncated,
	}, nil
}

const ganttTraceTimeout = 20 * time.Second
