package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealthReturnsJSON(t *testing.T) {
	r := httptest.NewRecorder()
	newServer().ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/health", nil))
	if r.Code != 200 || r.Header().Get("Content-Type") != "application/json; charset=utf-8" || strings.TrimSpace(r.Body.String()) != `{"status":"ok"}` {
		t.Fatalf("response=%d %s", r.Code, r.Body.String())
	}
}
func TestHealthRejectsPostWithoutSuccessBody(t *testing.T) {
	r := httptest.NewRecorder()
	newServer().ServeHTTP(r, httptest.NewRequest(http.MethodPost, "/health", nil))
	var p map[string]string
	if err := json.Unmarshal(r.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if r.Code != 405 || r.Header().Get("Allow") != "GET" || p["error"] != "method not allowed" || strings.Contains(r.Body.String(), "status") {
		t.Fatalf("bad method response=%d %s", r.Code, r.Body.String())
	}
}
