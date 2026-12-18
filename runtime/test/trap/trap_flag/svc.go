package trap_flag

// Price and Tax are ordinary functions: nothing in this package mocks them
// except the tests, so their trap-on flags must start at 0.

func Price(cents int64) (int64, error) {
	return cents * 2, nil
}

func Tax(cents int64) (int64, error) {
	return cents / 10, nil
}
