package log

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
)

type contextKey string

type logLevel uint8

const (
	debugLevel logLevel = iota
	infoLevel
	warnLevel
	errorLevel
)

var levelColor = map[logLevel]string{
	debugLevel: ANSI_GREY,
	infoLevel:  "",
	warnLevel:  ANSI_BOLD_YELLOW,
	errorLevel: ANSI_BOLD_RED,
}

var levelPrefix = map[logLevel]string{
	debugLevel: "",
	infoLevel:  "",
	warnLevel:  "WARNING: ",
	errorLevel: "ERROR: ",
}

type logMsgOverrides struct {
	color string
}

var noOverrides *logMsgOverrides = nil
var noticeMsgOverrides = &logMsgOverrides{color: ANSI_BOLD_GREEN}

type logger struct {
	out   io.Writer
	level logLevel
	mu    sync.Mutex
}

func (l *logger) write(buf *bytes.Buffer) {
	l.mu.Lock()
	_, _ = buf.WriteTo(l.out)
	l.mu.Unlock()
	putBuffer(buf)
}

const contextLoggerKey contextKey = "CTX_LOGGER"

var (
	warnNotConfigured = sync.Once{}
	bufPool           = sync.Pool{
		New: func() any { return new(bytes.Buffer) },
	}
)

func getBuffer() *bytes.Buffer {
	buf := bufPool.Get().(*bytes.Buffer)
	buf.Reset()
	return buf
}

func putBuffer(buf *bytes.Buffer) {
	bufPool.Put(buf)
}

func NewContext(ctx context.Context, out io.Writer, rawLevel string) context.Context {
	level, err := parseLogLevel(rawLevel)
	if err != nil {
		level = infoLevel
	}

	l := &logger{level: level, out: out}

	if err != nil {
		writeLogMessage(l, warnLevel, noOverrides, err.Error())
	}

	return context.WithValue(ctx, contextLoggerKey, l)
}

func Debug(ctx context.Context, msg string, args ...any) {
	writeLogMessage(fetchLogger(ctx), debugLevel, noOverrides, msg, args...)
}

func Info(ctx context.Context, msg string, args ...any) {
	writeLogMessage(fetchLogger(ctx), infoLevel, noOverrides, msg, args...)
}

func Warn(ctx context.Context, msg string, args ...any) {
	writeLogMessage(fetchLogger(ctx), warnLevel, noOverrides, msg, args...)
}

func Error(ctx context.Context, msg string, args ...any) {
	writeLogMessage(fetchLogger(ctx), errorLevel, noOverrides, msg, args...)
}

func DebugNotice(ctx context.Context, msg string, args ...any) {
	writeLogMessage(fetchLogger(ctx), debugLevel, noticeMsgOverrides, msg, args...)
}

func Notice(ctx context.Context, msg string, args ...any) {
	writeLogMessage(fetchLogger(ctx), infoLevel, noticeMsgOverrides, msg, args...)
}

func IsDebugMode(ctx context.Context) bool {
	l := fetchLogger(ctx)
	return l.level == debugLevel
}

func fetchLogger(ctx context.Context) *logger {
	l, ok := ctx.Value(contextLoggerKey).(*logger)
	if !ok {
		l = &logger{level: infoLevel, out: os.Stdout}
		warnNotConfigured.Do(func() {
			writeLogMessage(l, warnLevel, noOverrides, "context logger not found in context, logging info to stdout")
		})
	}
	return l
}

func writeLogMessage(l *logger, level logLevel, overrides *logMsgOverrides, msg string, args ...any) {
	if l.level > level {
		return
	}

	color := levelColor[level]
	if overrides != noOverrides {
		color = overrides.color
	}

	buf := getBuffer()
	buf.WriteString(color)
	buf.WriteString(levelPrefix[level])
	buf.WriteString(msg)
	writeArgs(buf, args)

	if color != "" {
		buf.WriteString(ANSI_RESET)
	}

	buf.WriteByte('\n')
	l.write(buf)
}

func writeArgs(buf *bytes.Buffer, args []any) {
	for i := 0; i < len(args); i += 2 {
		buf.WriteString(" ")
		_, _ = fmt.Fprint(buf, args[i])

		buf.WriteString("=")

		if i+1 < len(args) {
			_, _ = fmt.Fprint(buf, args[i+1])
		} else {
			buf.WriteString("!MISSING")
		}
	}
}

func parseLogLevel(level string) (logLevel, error) {
	switch strings.ToLower(level) {
	case "debug":
		return debugLevel, nil
	case "", "info":
		return infoLevel, nil
	case "warn":
		return warnLevel, nil
	case "error":
		return errorLevel, nil
	default:
		return infoLevel, fmt.Errorf("failed to parse log level %s, must be debug, info, warn or error", level)
	}
}
