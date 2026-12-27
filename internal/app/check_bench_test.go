package app

import (
	"fmt"
	"testing"
)

// BenchmarkCheckSizes is the entry-line check (partials, N+1, log
// partials, dupe and mults, call colours) for calls as they are typed,
// in logs of contest sizes.
func BenchmarkCheckSizes(b *testing.B) {
	for _, n := range []int{3000, 10000} {
		s := bigLog(b, n)
		for _, call := range []string{"DL", "DL1", "DL1AB", "SM7IUN", "Z9ZZZ"} {
			b.Run(fmt.Sprintf("%d/%s", n, call), func(b *testing.B) {
				for i := 0; i < b.N; i++ {
					s.Check(Entry{Call: call, FreqKHz: 14025, Mode: "CW"})
				}
			})
		}
		e := Entry{Call: "DL1AB", FreqKHz: 14025, Mode: "CW"}
		b.Run(fmt.Sprintf("%d/CheckCall", n), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				s.CheckCall(e)
			}
		})
		b.Run(fmt.Sprintf("%d/CheckMults", n), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				s.CheckMults(e)
			}
		})
		b.Run(fmt.Sprintf("%d/Preview", n), func(b *testing.B) {
			q := s.toQSO(e)
			for i := 0; i < b.N; i++ {
				s.mu.Lock()
				s.engine().Preview(q)
				s.mu.Unlock()
			}
		})
	}
}
