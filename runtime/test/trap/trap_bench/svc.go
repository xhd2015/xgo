package trap_bench

import "time"

type Counter struct{ n int }

func (c *Counter) Inc(delta int) int {
	c.n += delta
	return c.n
}

func Simple(n int) int {
	return n + 1
}

func Price(cents int64) (int64, error) {
	return cents * 2, nil
}

func Tax(cents int64) (int64, error) {
	return cents / 10, nil
}

// TimeCalls exercises non-whitelisted time methods.
func TimeCalls(now, then time.Time) (int64, time.Duration) {
	return then.Unix(), now.Sub(then)
}
