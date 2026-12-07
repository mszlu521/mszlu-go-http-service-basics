package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInvalidRequestKeepsNextID(t *testing.T) {
	handler := newServer()
	rejected := httptest.NewRecorder()
	handler.ServeHTTP(rejected, httptest.NewRequest(http.MethodPost,
		"/tasks", strings.NewReader(`{"title":"bad","extra":true}`)))
	if rejected.Code != http.StatusBadRequest {
		t.Fatalf("invalid status=%d body=%s", rejected.Code, rejected.Body.String())
	}

	empty := httptest.NewRecorder()
	handler.ServeHTTP(empty, httptest.NewRequest(http.MethodGet, "/tasks", nil))
	if empty.Code != http.StatusOK || strings.TrimSpace(empty.Body.String()) != "[]" {
		t.Fatalf("rejected input changed state: %s", empty.Body.String())
	}

	accepted := httptest.NewRecorder()
	handler.ServeHTTP(accepted, httptest.NewRequest(http.MethodPost,
		"/tasks", strings.NewReader(`{"title":"valid"}`)))
	var created task
	if err := json.Unmarshal(accepted.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if accepted.Code != http.StatusCreated || created.ID != 1 || created.Title != "valid" {
		t.Fatalf("next creation status=%d task=%#v", accepted.Code, created)
	}
}
