package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCheckpoint02RetainsStageZeroTitleRules(t *testing.T) {
	for _, test := range []struct {
		name       string
		title      string
		wantStatus int
	}{
		{name: "80 Unicode code points", title: strings.Repeat("😀", maxTitleRunes), wantStatus: http.StatusCreated},
		{name: "81 Unicode code points", title: strings.Repeat("😀", maxTitleRunes+1), wantStatus: http.StatusBadRequest},
		{name: "control character", title: "line\nbreak", wantStatus: http.StatusBadRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			body, err := json.Marshal(taskRequest{Title: test.title})
			if err != nil {
				t.Fatal(err)
			}
			response := httptest.NewRecorder()
			newServer().ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/tasks", bytes.NewReader(body)))
			if response.Code != test.wantStatus {
				t.Fatalf("status=%d want=%d body=%s", response.Code, test.wantStatus, response.Body.String())
			}
		})
	}
}

func TestCheckpoint02RetainsStageZeroTaskCapacity(t *testing.T) {
	router := newServer()
	for index := 0; index < maxTasks; index++ {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(`{"title":"task"}`)))
		if response.Code != http.StatusCreated {
			t.Fatalf("create %d status=%d body=%s", index+1, response.Code, response.Body.String())
		}
	}
	full := httptest.NewRecorder()
	router.ServeHTTP(full, httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(`{"title":"overflow"}`)))
	if full.Code != http.StatusConflict || !strings.Contains(full.Body.String(), `"error":"task limit reached"`) {
		t.Fatalf("capacity response status=%d body=%s", full.Code, full.Body.String())
	}
	listed := httptest.NewRecorder()
	router.ServeHTTP(listed, httptest.NewRequest(http.MethodGet, "/tasks", nil))
	var tasks []task
	if err := json.Unmarshal(listed.Body.Bytes(), &tasks); err != nil || len(tasks) != maxTasks || tasks[maxTasks-1].ID != maxTasks {
		t.Fatalf("capacity changed state or IDs: count=%d error=%v", len(tasks), err)
	}
}
