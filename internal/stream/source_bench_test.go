package stream

import (
	"sync"
	"testing"
)

// BenchmarkSourceBuffer writes a long track in the proxy's usual chunks
// and reports the data retained in the Go heap once it has arrived.
func BenchmarkSourceBuffer(b *testing.B) {
	const size = 32 << 20
	chunk := make([]byte, 32<<10)
	proxy := &Proxy{Cache: NewCache(b.TempDir(), 1<<30)}
	b.SetBytes(size)
	b.ReportAllocs()
	var retained int
	for b.Loop() {
		s := &Source{p: proxy, size: size, cancel: func() {}}
		s.cond = sync.NewCond(&s.mu)
		w := &sourceWriter{s: s, d: &download{}, ready: make(chan struct{})}
		s.dl = w.d
		for range size / len(chunk) {
			if _, err := w.Write(chunk); err != nil {
				b.Fatal(err)
			}
		}
		retained = 0
		for _, span := range s.spans {
			retained += cap(span.data)
		}
		if err := s.Close(); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(retained)/(1<<20), "MiB-held")
}
