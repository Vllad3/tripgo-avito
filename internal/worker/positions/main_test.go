package positions_test

import (
	"errors"
	"testing"

	"go.uber.org/goleak"
)

var errPush = errors.New("push service is unavailable")

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}
