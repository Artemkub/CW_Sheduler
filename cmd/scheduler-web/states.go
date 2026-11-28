package main

import (
	"regexp"
	"runtime"
)

var goroutineStateRe = regexp.MustCompile(`^goroutine \d+ \[([^,\]]+)`)

func sampleGoroutineStates() map[string]int {
	buf := make([]byte, 64*1024)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			buf = buf[:n]
			break
		}
		if len(buf) >= 64*1024*1024 {
			buf = buf[:n]
			break
		}
		buf = make([]byte, len(buf)*2)
	}

	counts := make(map[string]int)
	for _, line := range splitLines(buf) {
		m := goroutineStateRe.FindSubmatch(line)
		if m == nil {
			continue
		}
		counts[string(m[1])]++
	}
	return counts
}

func splitLines(buf []byte) [][]byte {
	var lines [][]byte
	start := 0
	for i, b := range buf {
		if b == '\n' {
			lines = append(lines, buf[start:i])
			start = i + 1
		}
	}
	if start < len(buf) {
		lines = append(lines, buf[start:])
	}
	return lines
}
