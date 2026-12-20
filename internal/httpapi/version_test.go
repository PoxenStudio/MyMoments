package httpapi

import "testing"

func TestReadVersionFromEnv(t *testing.T) {
	t.Setenv("MYMOMENTS_VERSION", " v1.2.3 ")
	if got := readVersion(); got != "v1.2.3" {
		t.Fatalf("readVersion() = %q, want v1.2.3", got)
	}
}
