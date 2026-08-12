package logger

// Logger is the structured logging interface used throughout the
// application. It is implemented by zapLogger and can be swapped for a
// no-op or mock implementation in tests.
type Logger interface {
	Debug(msg string, args ...any)
	Info(msg string, args ...any)
	Warn(msg string, args ...any)
	Error(msg string, args ...any)
	Sync() error
}
