package trap_init_gate

import (
	"testing"

	"github.com/xhd2015/xgo/runtime/mock"
)

func init() {
	mock.Patch(Charge, func(customer string, cents int) string {
		return "init mocked " + customer
	})
}

func skipsTrap(f func()) bool {
	return testing.AllocsPerRun(100, f) == 0
}

func TestInitRegisteredFunctionPatchGatesOnlyThatFunction(t *testing.T) {
	if got := Charge("x", 1); got != "init mocked x" {
		t.Fatalf("Charge not mocked from init: %q", got)
	}
	if got := Tax(50); got != 5 {
		t.Fatalf("Tax: %d", got)
	}
	if !skipsTrap(func() { Tax(50) }) {
		t.Errorf("Tax calls the trap although init patched only Charge")
	}
}
