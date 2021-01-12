package meter

import (
	"fmt"
	"io"
	"math"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

var meterUpdateFrequency time.Duration

func init() {
	meterUpdateFrequency, _ = time.ParseDuration(os.Getenv("RUNNER_METER_FREQ"))
}

type meter struct {
	r     io.ReadCloser
	count uint64

	done, notify chan struct{}
	close        sync.Once
}

func New(r io.ReadCloser, fn func(written uint64, done bool, since time.Duration)) io.ReadCloser {
	if meterUpdateFrequency == 0 {
		return r
	}
	if meterUpdateFrequency < time.Second {
		meterUpdateFrequency = time.Second
	}

	m := &meter{
		r:      r,
		done:   make(chan struct{}),
		notify: make(chan struct{}),
	}

	started := time.Now()

	go func() {
		defer close(m.done)

		ticker := time.NewTicker(meterUpdateFrequency)
		defer ticker.Stop()

		for {
			fn(atomic.LoadUint64(&m.count), false, time.Since(started))

			select {
			case <-ticker.C:
			case <-m.notify:
				fn(atomic.LoadUint64(&m.count), true, time.Since(started))
				return
			}
		}
	}()

	return m
}

func (m *meter) Read(p []byte) (n int, err error) {
	n, err = m.r.Read(p)
	atomic.AddUint64(&m.count, uint64(n))
	return
}

func (m *meter) Close() error {
	m.close.Do(func() {
		// notify we're done
		m.notify <- struct{}{}
		// wait for close
		<-m.done
	})

	return m.r.Close()
}

func FormatByteRate(b uint64, d time.Duration) string {
	b = uint64(float64(b) / math.Max(time.Nanosecond.Seconds(), d.Seconds()))
	rate, suffix := formatByte(b)
	if suffix == 0 {
		return fmt.Sprintf("%d B/s", int(rate))
	}

	return fmt.Sprintf("%.1f %cB/s", rate, suffix)
}

func FormatBytes(b uint64) string {
	rate, suffix := formatByte(b)
	if suffix == 0 {
		return fmt.Sprintf("%d B", int(rate))
	}

	return fmt.Sprintf("%.2f %cB", rate, suffix)
}

func formatByte(b uint64) (float64, byte) {
	const (
		unit   = 1000
		suffix = "KMGTPE"
	)

	if b < unit {
		return float64(b), 0
	}

	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}

	return float64(b) / float64(div), suffix[exp]
}
