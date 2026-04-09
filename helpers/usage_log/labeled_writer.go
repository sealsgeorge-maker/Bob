package usage_log

// LabeledWriter wraps a Storage and merges extra labels into every record.
type LabeledWriter struct {
	inner  Storage
	labels map[string]string
}

func NewLabeledWriter(inner Storage, labels map[string]string) *LabeledWriter {
	return &LabeledWriter{inner: inner, labels: labels}
}

func (w *LabeledWriter) Store(record Record) error {
	if len(w.labels) > 0 {
		if record.Labels == nil {
			record.Labels = make(map[string]string, len(w.labels))
		}
		for k, v := range w.labels {
			record.Labels[k] = v
		}
	}
	return w.inner.Store(record)
}

func (w *LabeledWriter) Close() error {
	return w.inner.Close()
}
