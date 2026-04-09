package usage_log

import "fmt"

// MultiWriter fans out Store calls to multiple writers.
// Close closes all writers; the first error is returned.
type MultiWriter struct {
	writers []Storage
}

func NewMultiWriter(writers ...Storage) *MultiWriter {
	return &MultiWriter{writers: writers}
}

func (mw *MultiWriter) Store(record Record) error {
	var firstErr error
	for _, w := range mw.writers {
		if err := w.Store(record); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("%w: %w", ErrStoringLog, err)
		}
	}
	return firstErr
}

func (mw *MultiWriter) Close() error {
	var firstErr error
	for _, w := range mw.writers {
		if err := w.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
