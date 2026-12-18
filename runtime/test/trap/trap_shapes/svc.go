package trap_shapes

type Counter struct{ n int }

func Plain(n int) int {
	return n + 1
}

func (c *Counter) Add(delta int) int {
	c.n += delta
	return c.n
}

func (c Counter) Value() int {
	return c.n
}

func JoinCount(sep string, parts ...string) int {
	return len(parts) + len(sep)
}

func SplitLen(s string) (left int, right int, ok bool) {
	if len(s) > 0 {
		return len(s), len(s) / 2, true
	}
	return 0, 0, false
}

func Describe(v interface{}, p *int) int {
	if p == nil {
		return 0
	}
	if v == nil {
		return -1
	}
	return *p
}
