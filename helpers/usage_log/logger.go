package usage_log

// Logger holds one or more writers, selected by config.
type Logger struct {
	storage Storage
}

func NewLogger(writers ...Storage) *Logger {
	var storage Storage
	switch len(writers) {
	case 0:
		return nil
	case 1:
		storage = writers[0]
	default:
		storage = NewMultiWriter(writers...)
	}

	return &Logger{storage: storage}
}

func (l *Logger) Store(record Record) error {
	return l.storage.Store(record)
}

func (l *Logger) Close() error {
	return l.storage.Close()
}
