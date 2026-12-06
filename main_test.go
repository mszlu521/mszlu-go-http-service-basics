package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestHealthMethod(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/health", nil)
	response := httptest.NewRecorder()
	newServer().ServeHTTP(response, request)
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusMethodNotAllowed)
	}
	if got := response.Header().Get("Allow"); got != http.MethodGet {
		t.Fatalf("Allow = %q, want GET", got)
	}
}

func TestHealthReturnsJSON(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/health", nil)
	response := httptest.NewRecorder()
	newServer().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if got := response.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := strings.TrimSpace(response.Body.String()); got != `{"status":"ok"}` {
		t.Fatalf("body = %q, want health JSON", got)
	}
}

func TestTicketPreviewProjectsTextWithoutMutatingTasks(t *testing.T) {
	router := newServer()
	create := httptest.NewRecorder()
	router.ServeHTTP(create, httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(`{"title":"keep this task"}`)))
	if create.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", create.Code, create.Body.String())
	}

	valid := httptest.NewRecorder()
	router.ServeHTTP(valid, httptest.NewRequest(http.MethodPost, "/ticket-preview", strings.NewReader(`{"subject":"  下载失败  ","body":"  页面返回 503  "}`)))
	var projected map[string]string
	if err := json.Unmarshal(valid.Body.Bytes(), &projected); err != nil || valid.Code != http.StatusOK ||
		len(projected) != 2 || projected["subject"] != "下载失败" || projected["body"] != "页面返回 503" {
		t.Fatalf("preview status=%d value=%#v body=%s error=%v", valid.Code, projected, valid.Body.String(), err)
	}

	boundaryBody, err := json.Marshal(map[string]string{"subject": strings.Repeat("😀", 160), "body": strings.Repeat("😀", 800)})
	if err != nil {
		t.Fatal(err)
	}
	boundary := httptest.NewRecorder()
	router.ServeHTTP(boundary, httptest.NewRequest(http.MethodPost, "/ticket-preview", bytes.NewReader(boundaryBody)))
	if boundary.Code != http.StatusOK {
		t.Fatalf("unicode boundary status=%d body=%s", boundary.Code, boundary.Body.String())
	}

	for _, body := range []string{
		`{"subject":"missing body"}`,
		`{"subject":"x","body":"y","ownerId":"private"}`,
		`{"subject":"  ","body":"y"}`,
		`{"subject":"` + strings.Repeat("😀", 161) + `","body":"y"}`,
		`{"subject":"x","body":"` + strings.Repeat("y", 801) + `"}`,
		`{"subject":"x","body":4}`,
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/ticket-preview", strings.NewReader(body)))
		if response.Code != http.StatusBadRequest {
			t.Fatalf("invalid body status=%d response=%s", response.Code, response.Body.String())
		}
	}

	listed := httptest.NewRecorder()
	router.ServeHTTP(listed, httptest.NewRequest(http.MethodGet, "/tasks", nil))
	var tasks []task
	if err := json.Unmarshal(listed.Body.Bytes(), &tasks); err != nil || listed.Code != http.StatusOK ||
		len(tasks) != 1 || tasks[0].Title != "keep this task" {
		t.Fatalf("ticket preview changed task state: status=%d tasks=%#v error=%v", listed.Code, tasks, err)
	}
}

func TestCreateTask(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		wantStatus int
	}{
		{name: "valid JSON", body: `{"title":" Write tests "}`, wantStatus: http.StatusCreated},
		{name: "invalid JSON", body: `{`, wantStatus: http.StatusBadRequest},
		{name: "empty title", body: `{"title":"  "}`, wantStatus: http.StatusBadRequest},
		{name: "unknown field", body: `{"title":"test","extra":true}`, wantStatus: http.StatusBadRequest},
		{name: "multiple values", body: `{"title":"one"}{"title":"two"}`, wantStatus: http.StatusBadRequest},
		{name: "oversized body", body: `{"title":"` + strings.Repeat("x", maxRequestBytes) + `"}`, wantStatus: http.StatusBadRequest},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(test.body))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			newServer().ServeHTTP(response, request)
			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", response.Code, test.wantStatus, response.Body.String())
			}
			if got := response.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
				t.Fatalf("Content-Type = %q", got)
			}
			if test.wantStatus == http.StatusCreated {
				var created task
				if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil {
					t.Fatal(err)
				}
				if created.ID != 1 || created.Title != "Write tests" || created.Done {
					t.Fatalf("created task = %#v", created)
				}
			}
		})
	}
}

func TestInvalidTaskBodiesDoNotCreateRecords(t *testing.T) {
	for _, body := range []string{`{`, `{"title":"  "}`, `{"title":"task","extra":true}`, `{"title":"one"}{"title":"two"}`, `{"title":"ok"}` + strings.Repeat(" ", maxRequestBytes), `null`, `[]`, `{"title":42}`, `{"title":null}`} {
		router := newServer()
		create := httptest.NewRecorder()
		router.ServeHTTP(create, httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(body)))
		if create.Code != http.StatusBadRequest {
			t.Fatalf("body %q: status=%d response=%s", body, create.Code, create.Body.String())
		}
		list := httptest.NewRecorder()
		router.ServeHTTP(list, httptest.NewRequest(http.MethodGet, "/tasks", nil))
		if list.Code != http.StatusOK || strings.TrimSpace(list.Body.String()) != "[]" {
			t.Fatalf("invalid body %q created a task: status=%d body=%s", body, list.Code, list.Body.String())
		}
		valid := httptest.NewRecorder()
		router.ServeHTTP(valid, httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(`{"title":"valid"}`)))
		var created task
		if err := json.Unmarshal(valid.Body.Bytes(), &created); err != nil || valid.Code != http.StatusCreated || created.ID != 1 {
			t.Fatalf("invalid request consumed ID: status=%d, body=%s, error=%v", valid.Code, valid.Body.String(), err)
		}
	}
}

func TestTaskInputLimitsMatchStageZero(t *testing.T) {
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

func TestTaskCapacityMatchesStageZeroAndDoesNotConsumeID(t *testing.T) {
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

func TestMarkTaskDoneUpdatesOnlyTheMatchingTask(t *testing.T) {
	router := newServer()
	for _, title := range []string{"first", "second"} {
		created := httptest.NewRecorder()
		router.ServeHTTP(created, httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(`{"title":"`+title+`"}`)))
		if created.Code != http.StatusCreated {
			t.Fatalf("create status=%d body=%s", created.Code, created.Body.String())
		}
	}

	for attempt := 0; attempt < 2; attempt++ {
		updated := httptest.NewRecorder()
		router.ServeHTTP(updated, httptest.NewRequest(http.MethodPatch, "/tasks/1/done", nil))
		var got task
		if err := json.Unmarshal(updated.Body.Bytes(), &got); err != nil || updated.Code != http.StatusOK ||
			got.ID != 1 || got.Title != "first" || !got.Done {
			t.Fatalf("PATCH attempt %d status=%d task=%#v body=%s error=%v", attempt+1, updated.Code, got, updated.Body.String(), err)
		}
	}

	listed := httptest.NewRecorder()
	router.ServeHTTP(listed, httptest.NewRequest(http.MethodGet, "/tasks", nil))
	var tasks []task
	if err := json.Unmarshal(listed.Body.Bytes(), &tasks); err != nil || len(tasks) != 2 || !tasks[0].Done || tasks[1].Done {
		t.Fatalf("list after PATCH = %#v body=%s error=%v", tasks, listed.Body.String(), err)
	}
}

func TestMarkTaskDoneRejectsInvalidOrMissingIDsWithoutChangingState(t *testing.T) {
	router := newServer()
	created := httptest.NewRecorder()
	router.ServeHTTP(created, httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(`{"title":"keep pending"}`)))
	if created.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", created.Code, created.Body.String())
	}
	for _, path := range []string{"/tasks/0/done", "/tasks/nope/done", "/tasks/2/done"} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPatch, path, nil))
		if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), `"error":"task not found"`) {
			t.Fatalf("%s status=%d body=%s", path, response.Code, response.Body.String())
		}
	}
	listed := httptest.NewRecorder()
	router.ServeHTTP(listed, httptest.NewRequest(http.MethodGet, "/tasks", nil))
	var tasks []task
	if err := json.Unmarshal(listed.Body.Bytes(), &tasks); err != nil || len(tasks) != 1 || tasks[0].Done {
		t.Fatalf("invalid PATCH changed state: body=%s error=%v", listed.Body.String(), err)
	}
}

type failingResponseWriter struct {
	header http.Header
	status int
	err    error
	short  bool
}

func (writer *failingResponseWriter) Header() http.Header    { return writer.header }
func (writer *failingResponseWriter) WriteHeader(status int) { writer.status = status }
func (writer *failingResponseWriter) Write(data []byte) (int, error) {
	if writer.short {
		return len(data) - 1, nil
	}
	return 0, writer.err
}

func TestWriteJSONEncodingFailureReturns500(t *testing.T) {
	response := httptest.NewRecorder()
	err := writeJSON(response, http.StatusOK, make(chan int))
	if err == nil || response.Code != http.StatusInternalServerError ||
		strings.TrimSpace(response.Body.String()) != `{"error":"response encoding failed"}` {
		t.Fatalf("error=%v status=%d body=%s", err, response.Code, response.Body.String())
	}
}

func TestWriteJSONTransportFailureDoesNotUndoCreation(t *testing.T) {
	broken := errors.New("test connection closed")
	writer := &failingResponseWriter{header: make(http.Header), err: broken}
	if err := writeJSON(writer, http.StatusOK, map[string]string{"status": "ok"}); !errors.Is(err, broken) {
		t.Fatalf("write error=%v", err)
	}
	short := &failingResponseWriter{header: make(http.Header), short: true}
	if err := writeJSON(short, http.StatusOK, []task{}); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("short write error=%v", err)
	}
	router := newServer()
	router.ServeHTTP(writer, httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(`{"title":"stored before reply"}`)))
	listed := httptest.NewRecorder()
	router.ServeHTTP(listed, httptest.NewRequest(http.MethodGet, "/tasks", nil))
	var tasks []task
	if err := json.Unmarshal(listed.Body.Bytes(), &tasks); err != nil || len(tasks) != 1 || tasks[0].ID != 1 {
		t.Fatalf("failed response must not pretend to roll back: %s, error=%v", listed.Body.String(), err)
	}
}

func TestRoutesAndMethodErrorsKeepExistingState(t *testing.T) {
	router := newServer()
	for _, test := range []struct {
		method, path string
		status       int
		allow        string
	}{
		{http.MethodDelete, "/tasks", http.StatusMethodNotAllowed, "GET, POST"},
		{http.MethodGet, "/missing", http.StatusNotFound, ""},
		{http.MethodGet, "/tasks/99", http.StatusNotFound, ""},
		{http.MethodPost, "/tasks/1/done", http.StatusMethodNotAllowed, "PATCH"},
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(test.method, test.path, nil))
		if response.Code != test.status || response.Header().Get("Allow") != test.allow {
			t.Fatalf("%s %s: status=%d Allow=%q", test.method, test.path, response.Code, response.Header().Get("Allow"))
		}
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/tasks", nil))
	if strings.TrimSpace(response.Body.String()) != "[]" {
		t.Fatalf("unexpected state=%s", response.Body.String())
	}
}

func TestBodyLimitIncludesTrailingWhitespace(t *testing.T) {
	base := `{"title":"valid"}`
	for _, size := range []int{maxRequestBytes - 1, maxRequestBytes, maxRequestBytes + 1} {
		body := base + strings.Repeat(" ", size-len(base))
		response := httptest.NewRecorder()
		newServer().ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(body)))
		want := http.StatusCreated
		if size > maxRequestBytes {
			want = http.StatusBadRequest
		}
		if response.Code != want {
			t.Fatalf("body bytes=%d status=%d want=%d response=%s", size, response.Code, want, response.Body.String())
		}
	}
}

func TestShutdownWaitsForActiveRequest(t *testing.T) {
	testShutdown(t, false)
}

func TestShutdownDeadlineClosesActiveConnection(t *testing.T) {
	testShutdown(t, true)
}

func testShutdown(t *testing.T, timeout bool) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	started, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var once sync.Once
	releaseHandler := func() { once.Do(func() { close(release) }) }
	defer releaseHandler()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		defer close(finished)
		select {
		case <-release:
		case <-r.Context().Done():
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "finished"})
	})
	stop := make(chan os.Signal, 1)
	result := make(chan error, 1)
	grace := 2 * time.Second
	if timeout {
		grace = 50 * time.Millisecond
	}
	go func() { result <- serveUntilStopped(listener, handler, stop, grace) }()
	defer listener.Close()
	client := &http.Client{Timeout: 3 * time.Second}
	defer client.CloseIdleConnections()
	requestDone := make(chan error, 1)
	go func() {
		response, err := client.Get("http://" + address + "/held")
		if err == nil {
			_, err = io.Copy(io.Discard, response.Body)
			response.Body.Close()
		}
		requestDone <- err
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("request did not start")
	}
	stop <- os.Interrupt
	if !timeout {
		select {
		case err := <-result:
			t.Fatalf("shutdown returned before active request completed: %v", err)
		case <-time.After(30 * time.Millisecond):
		}
		releaseHandler()
	}
	select {
	case err := <-result:
		if timeout && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("shutdown error=%v", err)
		}
		if !timeout && err != nil {
			t.Fatal(err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("shutdown did not finish")
	}
	select {
	case err := <-requestDone:
		if !timeout && err != nil {
			t.Fatalf("active request failed: %v", err)
		}
		if timeout && err == nil {
			t.Fatal("forced connection close must interrupt response")
		}
	case <-time.After(4 * time.Second):
		t.Fatal("client did not finish")
	}
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("handler did not exit")
	}
	rebound, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatalf("listener not released: %v", err)
	}
	rebound.Close()
}

func TestConcurrentTaskRequests(t *testing.T) {
	router := newServer()
	const count = 100
	var wg sync.WaitGroup
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			created := httptest.NewRecorder()
			router.ServeHTTP(created, httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(`{"title":"parallel"}`)))
			if created.Code != http.StatusCreated {
				t.Errorf("create status=%d", created.Code)
			}
			listed := httptest.NewRecorder()
			router.ServeHTTP(listed, httptest.NewRequest(http.MethodGet, "/tasks", nil))
			var snapshot []task
			if err := json.Unmarshal(listed.Body.Bytes(), &snapshot); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/tasks", nil))
	var tasks []task
	if err := json.Unmarshal(response.Body.Bytes(), &tasks); err != nil {
		t.Fatal(err)
	}
	if len(tasks) != count {
		t.Fatalf("tasks=%d, want %d", len(tasks), count)
	}
	seen := make(map[int]bool)
	for _, item := range tasks {
		if item.ID < 1 || item.ID > count || seen[item.ID] {
			t.Fatalf("invalid or duplicate ID %d", item.ID)
		}
		seen[item.ID] = true
	}
}
