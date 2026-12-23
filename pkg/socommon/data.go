package socommon

import "net/http"

func DetectContentType(b []byte) string {
	typ := http.DetectContentType(b)
	if typ == "application/octet-stream" {
		typ = ""
	}
	return typ
}
