package socommon

func Shorten(s string, n int) string {
	l := len(s)
	if n > 3 && l > n {
		s = s[:n-3] + "..."
	}
	return s
}
