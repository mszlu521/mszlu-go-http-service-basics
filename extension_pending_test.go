//go:build pendingexercise

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPendingQueryKeepsOrderAndState(t *testing.T) {
	router := newServer()
	createTaskForExtension(t, router, `{"title":"已完成"}`)
	createTaskForExtension(t, router, `{"title":"待办一"}`)
	createTaskForExtension(t, router, `{"title":"待办二"}`)
	markTaskDoneForExtension(t, router, "/tasks/1/done")

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/tasks?status=pending", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("pending status = %d, want 200; body=%s", response.Code, response.Body.String())
	}
	var tasks []struct {
		ID   int   `json:"id"`
		Done *bool `json:"done"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &tasks); err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 2 || tasks[0].ID != 2 || tasks[1].ID != 3 || tasks[0].Done == nil || tasks[1].Done == nil || *tasks[0].Done || *tasks[1].Done {
		t.Fatalf("pending response = %#v, want IDs 2 and 3 with done=false", tasks)
	}

	all := httptest.NewRecorder()
	router.ServeHTTP(all, httptest.NewRequest(http.MethodGet, "/tasks", nil))
	if !strings.Contains(all.Body.String(), `"id":1`) || !strings.Contains(all.Body.String(), `"id":3`) {
		t.Fatalf("full list lost records: %s", all.Body.String())
	}
}

func TestPendingQueryRejectsAmbiguousParameters(t *testing.T) {
	router := newServer()
	for _, path := range []string{"/tasks?status=done", "/tasks?status=pending&status=pending", "/tasks?other=pending", "/tasks?status=", "/tasks?status=pending&other=x", "/tasks?bad=%zz", "/tasks?status=pending&bad=%zz", "/tasks?bad=x;y"} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusBadRequest {
			t.Fatalf("%s status = %d, want 400; body=%s", path, response.Code, response.Body.String())
		}
		var problem map[string]string
		if err := json.Unmarshal(response.Body.Bytes(), &problem); err != nil || problem["error"] != "use no query or exactly status=pending" {
			t.Fatalf("%s error=%v body=%s", path, err, response.Body.String())
		}
	}
	createTaskForExtension(t, router, `{"title":"first after invalid queries"}`)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/tasks", nil))
	var all []task
	if err := json.Unmarshal(response.Body.Bytes(), &all); err != nil || len(all) != 1 || all[0].ID != 1 {
		t.Fatalf("queries changed state: body=%s, error=%v", response.Body.String(), err)
	}
}

func TestPendingQueryEmptyAndDoneListsRemainArrays(t *testing.T) {
	router := newServer()
	for _, path := range []string{"/tasks", "/tasks?status=pending"} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusOK || strings.TrimSpace(response.Body.String()) != "[]" {
			t.Fatalf("%s empty list status=%d body=%s", path, response.Code, response.Body.String())
		}
	}
	createTaskForExtension(t, router, `{"title":"already done"}`)
	markTaskDoneForExtension(t, router, "/tasks/1/done")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/tasks?status=pending", nil))
	if strings.TrimSpace(response.Body.String()) != "[]" {
		t.Fatalf("completed-only pending list=%s", response.Body.String())
	}
	createTaskForExtension(t, router, `{"title":"still pending"}`)
	listed := httptest.NewRecorder()
	router.ServeHTTP(listed, httptest.NewRequest(http.MethodGet, "/tasks", nil))
	var all []struct {
		ID   int   `json:"id"`
		Done *bool `json:"done"`
	}
	if err := json.Unmarshal(listed.Body.Bytes(), &all); err != nil || len(all) != 2 ||
		all[0].ID != 1 || all[1].ID != 2 || all[0].Done == nil || !*all[0].Done ||
		all[1].Done == nil || *all[1].Done {
		t.Fatalf("filter lost state or consumed ID: body=%s, error=%v", listed.Body.String(), err)
	}
}

func markTaskDoneForExtension(t *testing.T, router http.Handler, path string) {
	t.Helper()
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPatch, path, nil))
	if response.Code != http.StatusOK {
		t.Fatalf("mark done status=%d body=%s", response.Code, response.Body.String())
	}
}

func createTaskForExtension(t *testing.T, router http.Handler, body string) {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201; body=%s", response.Code, response.Body.String())
	}
}
