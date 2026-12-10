package fixture

// Documented explains why this exists.
func Documented() {}

func Process(a, b, c, d int) int {
	total := 0
	if a > 0 {
		total += a
	}
	if b > 0 {
		total += b
	}
	if c > 0 {
		total += c
	}
	if d > 0 {
		total += d
	}
	return total
}

func Nested(m [][]int) int {
	sum := 0
	for _, row := range m {
		for _, v := range row {
			if v > 0 {
				if v%2 == 0 {
					sum += v
				}
			}
		}
	}
	return sum
}

// TODO: drop this helper once callers move to SumB.
func SumA(xs []int) int {
	total := 0
	for _, x := range xs {
		if x%2 == 0 {
			total += x
		} else {
			total -= x
		}
	}
	total *= 2
	if total < 0 {
		total = 0
	}
	return total
}
