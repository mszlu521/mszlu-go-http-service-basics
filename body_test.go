package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequestBodyByteBoundary(t *testing.T) {
	base := `{"title":"valid"}`
	for _, size := range []int{1023, 1024, 1025} {
		body := base + strings.Repeat(" ", size-len(base))
		response := httptest.NewRecorder()
		newServer().ServeHTTP(response,
			httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(body)))
		want := http.StatusCreated
		if size > maxRequestBytes {
			want = http.StatusBadRequest
		}
		if response.Code != want {
			t.Fatalf("bytes=%d status=%d want=%d body=%s",
				size, response.Code, want, response.Body.String())
		}
	}
}
