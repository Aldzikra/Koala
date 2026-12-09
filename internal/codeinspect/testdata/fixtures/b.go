package fixture

func SumB(xs []int) int {
	total := 0
	for _, x := range xs {
		if x%2 == 0 {
			total += x
		} else {
			total -= x
		}
	}
	total *= 3
	if total < 0 {
		total = 0
	}
	return total
}
