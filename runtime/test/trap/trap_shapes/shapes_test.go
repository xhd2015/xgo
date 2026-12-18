package trap_shapes

import (
	"testing"

	_ "github.com/xhd2015/xgo/runtime/trap"
)

func TestGuardedShapesSkipTrapWithoutAlloc(t *testing.T) {
	c := &Counter{}
	p := 7
	cases := []struct {
		name string
		call func()
	}{
		{"plain function", func() { Plain(1) }},
		{"pointer receiver method", func() { c.Add(1) }},
		{"value receiver method", func() { c.Value() }},
		{"variadic function without args", func() { JoinCount(",") }},
		{"named results", func() { SplitLen("abc") }},
		{"interface and pointer parameters", func() { Describe("x", &p) }},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if allocs := testing.AllocsPerRun(100, tt.call); allocs != 0 {
				t.Fatalf("unregistered call allocates %v times, want 0", allocs)
			}
		})
	}
}

func TestGuardedShapesKeepBehavior(t *testing.T) {
	c := &Counter{}
	if got := Plain(1); got != 2 {
		t.Errorf("Plain: %d", got)
	}
	if got := c.Add(2); got != 2 {
		t.Errorf("Add: %d", got)
	}
	if got := c.Value(); got != 2 {
		t.Errorf("Value: %d", got)
	}
	if got := JoinCount(",", "a", "b"); got != 3 {
		t.Errorf("JoinCount: %d", got)
	}
	if left, right, ok := SplitLen("abc"); left != 3 || right != 1 || !ok {
		t.Errorf("SplitLen: %d %d %v", left, right, ok)
	}
	p := 9
	if got := Describe("x", &p); got != 9 {
		t.Errorf("Describe: %d", got)
	}
}
