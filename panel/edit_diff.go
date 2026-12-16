package panel

import "strings"

// Word-level diff for the edit-history sheet. Matrix does not carry a patch,
// only complete replacement bodies, so the UI derives a compact "+/-" summary
// with an LCS over whitespace-separated words. Keeping it here (not in the
// protocol package) makes it a pure layout helper that is easy to test.

func splitWords(s string) []string {
	return strings.Fields(s)
}

func diffWords(prev, next string) (added, removed []string) {
	a, b := splitWords(prev), splitWords(next)
	n, m := len(a), len(b)
	// dp[i][j] is the LCS length of a[:i], b[:j]. A transcript is short, so
	// a full table is cheaper and clearer than a Myers implementation.
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := 1; i <= n; i++ {
		for j := 1; j <= m; j++ {
			if a[i-1] == b[j-1] {
				dp[i][j] = dp[i-1][j-1] + 1
			} else if dp[i-1][j] >= dp[i][j-1] {
				dp[i][j] = dp[i-1][j]
			} else {
				dp[i][j] = dp[i][j-1]
			}
		}
	}
	i, j := n, m
	for i > 0 || j > 0 {
		switch {
		case i > 0 && j > 0 && a[i-1] == b[j-1]:
			i, j = i-1, j-1
		case j > 0 && (i == 0 || dp[i][j-1] >= dp[i-1][j]):
			added = append(added, b[j-1])
			j--
		default:
			removed = append(removed, a[i-1])
			i--
		}
	}
	reverse(added)
	reverse(removed)
	return added, removed
}

func reverse(s []string) {
	for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
		s[i], s[j] = s[j], s[i]
	}
}

func diffSummary(prev, next string) string {
	added, removed := diffWords(prev, next)
	if len(added) == 0 && len(removed) == 0 {
		return "无文字变化"
	}
	parts := make([]string, 0, 2)
	if len(added) > 0 {
		parts = append(parts, "+"+strings.Join(truncateWords(added, 6), " "))
	}
	if len(removed) > 0 {
		parts = append(parts, "-"+strings.Join(truncateWords(removed, 6), " "))
	}
	return strings.Join(parts, " · ")
}

func truncateWords(words []string, max int) []string {
	if len(words) <= max {
		return words
	}
	out := append([]string(nil), words[:max]...)
	out = append(out, "…")
	return out
}
