package tool

import "strings"

const maxDiffBytes = 100 << 10

func truncated(out string) Result {
	if len(out) <= maxDiffBytes {
		return Result{Content: out}
	}
	return Result{Content: strings.ToValidUTF8(out[:maxDiffBytes], ""), Truncated: true}
}
