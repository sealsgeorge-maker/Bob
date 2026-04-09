package usage_log

// Logger holds one or more writers and optional extra labels that are
// merged into every record before it reaches the writers.
type Logger struct {
	storage Storage
	labels  map[string]string
}

func NewLogger(labels map[string]string, writers ...Storage) *Logger {
	var storage Storage
	switch len(writers) {
	case 0:
		return nil
	case 1:
		storage = writers[0]
	default:
		storage = NewMultiWriter(writers...)
	}

	return &Logger{storage: storage, labels: labels}
}

func (l *Logger) Labels() map[string]string {
	return l.labels
}

func (l *Logger) Store(record Record) error {
	return l.storage.Store(record)
}

func (l *Logger) Close() error {
	return l.storage.Close()
}
