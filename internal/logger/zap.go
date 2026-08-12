package logger

import "go.uber.org/zap"

var _ Logger = (*zapLogger)(nil)

type zapLogger struct {
	sugar *zap.SugaredLogger
}

// NewZapLogger constructs a Logger backed by a development-mode zap logger.
func NewZapLogger() (Logger, error) {
	zl, err := zap.NewDevelopment()
	if err != nil {
		return nil, err
	}

	return &zapLogger{sugar: zl.Sugar()}, nil
}

func (z *zapLogger) Debug(msg string, args ...any) {
	z.sugar.Debugw(msg, args...)
}

func (z *zapLogger) Info(msg string, args ...any) {
	z.sugar.Infow(msg, args...)
}

func (z *zapLogger) Warn(msg string, args ...any) {
	z.sugar.Warnw(msg, args...)
}

func (z *zapLogger) Error(msg string, args ...any) {
	z.sugar.Errorw(msg, args...)
}

func (z *zapLogger) Sync() error {
	return z.sugar.Sync()
}
