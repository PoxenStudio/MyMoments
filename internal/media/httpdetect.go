package media

import "net/http"

func httpDetect(head []byte) string {
	return http.DetectContentType(head)
}
