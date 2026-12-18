package trap_flag

import (
	"sync/atomic"
	"testing"

	"github.com/xhd2015/xgo/runtime/functab"
	"github.com/xhd2015/xgo/runtime/mock"
)

// trapOnFlag returns the per-function trap-on flag stored in FuncInfo.Var.
func trapOnFlag(t *testing.T, fn interface{}, name string) *uint32 {
	t.Helper()
	info := functab.InfoFunc(fn)
	if info == nil {
		t.Fatalf("%s: no FuncInfo registered", name)
	}
	flag, ok := info.Var.(*uint32)
	if !ok || flag == nil {
		t.Fatalf("%s: FuncInfo.Var = %T (%v), want *uint32 trap-on flag", name, info.Var, info.Var)
	}
	return flag
}

func TestTrapOnFlagOnlySetForTargetFunction(t *testing.T) {
	priceFlag := trapOnFlag(t, Price, "Price")
	taxFlag := trapOnFlag(t, Tax, "Tax")

	if got := atomic.LoadUint32(priceFlag); got != 0 {
		t.Fatalf("Price flag = %d before any registration, want 0", got)
	}
	if got := atomic.LoadUint32(taxFlag); got != 0 {
		t.Fatalf("Tax flag = %d before any registration, want 0", got)
	}

	mock.Patch(Price, func(cents int64) (int64, error) {
		return 1, nil
	})
	if got, _ := Price(5); got != 1 {
		t.Fatalf("Price not mocked: %d", got)
	}
	if got := atomic.LoadUint32(priceFlag); got != 1 {
		t.Fatalf("Price flag = %d after patching Price, want 1", got)
	}
	if got := atomic.LoadUint32(taxFlag); got != 0 {
		t.Fatalf("Tax flag = %d after patching only Price, want 0", got)
	}

	mock.Patch(Tax, func(cents int64) (int64, error) {
		return 2, nil
	})
	if got, _ := Tax(5); got != 2 {
		t.Fatalf("Tax not mocked: %d", got)
	}
	if got := atomic.LoadUint32(taxFlag); got != 1 {
		t.Fatalf("Tax flag = %d after patching Tax, want 1", got)
	}
}
