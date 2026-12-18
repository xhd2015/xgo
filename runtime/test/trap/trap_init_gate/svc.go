package trap_init_gate

func Charge(customer string, cents int) string {
	if cents <= 0 {
		return "invalid " + customer
	}
	return "charged " + customer
}

func Tax(cents int) int {
	return cents / 10
}
