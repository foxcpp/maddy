package tests

import "strings"

func CRLF(in string) string {
	return strings.ReplaceAll(in, "\n", "\r\n")
}
