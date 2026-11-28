package canvas

import "strings"

// tmux's q: modifier backslash-quotes shell metacharacters, keeping spaces and
// punctuation literal instead of allowing them to split or trim format rows.
func unquoteFormat(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
