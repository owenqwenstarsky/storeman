package hunt

import "strings"

func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

func containsAnyFold(xs []string, sub string) bool {
	for _, x := range xs {
		if containsFold(x, sub) {
			return true
		}
	}
	return false
}
