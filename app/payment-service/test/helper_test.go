package test

import (
	"os"

	"github.com/go-kratos/kratos/v2/log"
)

func newTestLogger() log.Logger {
	return log.NewStdLogger(os.Stderr)
}
