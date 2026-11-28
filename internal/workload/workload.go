package workload

import "time"

type Kind string

const (
	CPU    Kind = "cpu"
	IO     Kind = "io"
	Mixed  Kind = "mixed"
	Uneven Kind = "uneven"
)

var sink uint64

func CPUWork(iterations int64) uint64 {
	var x uint64 = 0x2545F4914F6CDD1D
	for i := int64(0); i < iterations; i++ {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
	}
	sink += x
	return x
}

func IOWork(d time.Duration) {
	time.Sleep(d)
}

type TaskPlan struct {
	Kind     Kind
	WorkSize int64
	Sleep    time.Duration
}

func PlanFor(i, n int, kind Kind, workSize int64, sleep time.Duration, mixedRatio, unevenHeavyFrac, unevenHeavyMult float64) TaskPlan {
	switch kind {
	case CPU:
		return TaskPlan{Kind: CPU, WorkSize: workSize}
	case IO:
		return TaskPlan{Kind: IO, Sleep: sleep}
	case Mixed:
		if isSelected(i, n, mixedRatio) {
			return TaskPlan{Kind: CPU, WorkSize: workSize}
		}
		return TaskPlan{Kind: IO, Sleep: sleep}
	case Uneven:
		if isSelected(i, n, unevenHeavyFrac) {
			return TaskPlan{Kind: CPU, WorkSize: int64(float64(workSize) * unevenHeavyMult)}
		}
		return TaskPlan{Kind: CPU, WorkSize: workSize}
	default:
		return TaskPlan{Kind: CPU, WorkSize: workSize}
	}
}

func isSelected(i, n int, frac float64) bool {
	if frac <= 0 {
		return false
	}
	if frac >= 1 {
		return true
	}
	cur := int(float64(i+1) * frac)
	prev := int(float64(i) * frac)
	return cur > prev
}

func RunTask(p TaskPlan) {
	switch p.Kind {
	case IO:
		IOWork(p.Sleep)
	default:
		CPUWork(p.WorkSize)
	}
}
