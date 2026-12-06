package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

const maxRequestBytes = 1024
const maxTicketPreviewBytes = 4096
const maxStage0HandoffBytes = 64 * 1024
const maxTasks = 100
const maxTitleRunes = 80

type ticketPreviewRequest struct {
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

type task struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
	Done  bool   `json:"done"`
}

type stage0Handoff struct {
	SchemaVersion int `json:"schemaVersion"`
	Producer      struct {
		Course   string `json:"course"`
		Artifact string `json:"artifact"`
		Format   string `json:"format"`
	} `json:"producer"`
	Consumer struct {
		Course  string `json:"course"`
		Fixture string `json:"fixture"`
	} `json:"consumer"`
	TaskContract struct {
		ID                        string `json:"id"`
		TitleMaxUnicodeCodePoints int    `json:"titleMaxUnicodeCodePoints"`
		StateField                string `json:"stateField"`
		StateType                 string `json:"stateType"`
	} `json:"taskContract"`
	Tasks []stage0HandoffTask `json:"tasks"`
}

type stage0HandoffTask struct {
	ID    *int    `json:"id"`
	Title *string `json:"title"`
	Done  *bool   `json:"done"`
}

type taskRequest struct {
	Title string `json:"title"`
}

type taskStore struct {
	mu    sync.RWMutex
	items []task
	next  int
}

func newServer() http.Handler {
	return newServerWithTasks(nil)
}

// newServerWithTasks is the course migration seam: stage 0 facts are loaded
// before HTTP is exposed, while normal startup still begins with an empty store.
func newServerWithTasks(initial []task) http.Handler {
	items := append([]task(nil), initial...)
	next := 1
	for _, item := range items {
		if item.ID >= next {
			next = item.ID + 1
		}
	}
	store := &taskStore{items: items, next: next}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/ticket-preview", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		var input ticketPreviewRequest
		if err := readObject(w, r, maxTicketPreviewBytes, []string{"subject", "body"}, &input); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid ticket preview JSON"})
			return
		}
		input.Subject = strings.TrimSpace(input.Subject)
		input.Body = strings.TrimSpace(input.Body)
		if len([]rune(input.Subject)) < 1 || len([]rune(input.Subject)) > 160 ||
			len([]rune(input.Body)) < 1 || len([]rune(input.Body)) > 800 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "subject must contain 1 to 160 characters and body 1 to 800 characters"})
			return
		}
		writeJSON(w, http.StatusOK, input)
	})
	mux.HandleFunc("/tasks", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			values, parseErr := url.ParseQuery(r.URL.RawQuery)
			pendingOnly := len(values) == 1 && len(values["status"]) == 1 && values.Get("status") == "pending"
			if parseErr != nil || (len(values) != 0 && !pendingOnly) {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "use no query or exactly status=pending"})
				return
			}
			store.mu.RLock()
			tasks := append([]task{}, store.items...)
			store.mu.RUnlock()
			if pendingOnly {
				filtered := make([]task, 0, len(tasks))
				for _, item := range tasks {
					if !item.Done {
						filtered = append(filtered, item)
					}
				}
				tasks = filtered
			}
			writeJSON(w, http.StatusOK, tasks)
		case http.MethodPost:
			input, err := decodeTaskRequest(w, r)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			store.mu.Lock()
			if store.next == int(^uint(0)>>1) {
				store.mu.Unlock()
				writeJSON(w, http.StatusConflict, map[string]string{"error": "task ID limit reached"})
				return
			}
			if len(store.items) >= maxTasks {
				store.mu.Unlock()
				writeJSON(w, http.StatusConflict, map[string]string{"error": "task limit reached"})
				return
			}
			created := task{ID: store.next, Title: strings.TrimSpace(input.Title), Done: false}
			store.next++
			store.items = append(store.items, created)
			store.mu.Unlock()
			writeJSON(w, http.StatusCreated, created)
		default:
			w.Header().Set("Allow", "GET, POST")
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		}
	})
	mux.HandleFunc("PATCH /tasks/{id}/done", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil || id < 1 {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "task not found"})
			return
		}
		store.mu.Lock()
		var updated task
		for index := range store.items {
			if store.items[index].ID == id {
				store.items[index].Done = true
				updated = store.items[index]
				break
			}
		}
		store.mu.Unlock()
		if updated.ID == 0 {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "task not found"})
			return
		}
		writeJSON(w, http.StatusOK, updated)
	})
	return mux
}

func loadStage0Handoff(path string) ([]task, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open stage 0 handoff: %w", err)
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, maxStage0HandoffBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read stage 0 handoff: %w", err)
	}
	if len(data) > maxStage0HandoffBytes {
		return nil, errors.New("stage 0 handoff exceeds 64 KiB")
	}
	if !utf8.Valid(data) {
		return nil, errors.New("stage 0 handoff is not valid UTF-8")
	}

	if err := validateJSON(data); err != nil {
		return nil, fmt.Errorf("decode stage 0 handoff: %w", err)
	}
	root, err := exactFields(data, "schemaVersion", "producer", "consumer", "taskContract", "tasks")
	if err != nil {
		return nil, err
	}
	for _, shape := range []struct {
		name   string
		fields []string
	}{
		{"producer", []string{"course", "artifact", "format"}},
		{"consumer", []string{"course", "fixture"}},
		{"taskContract", []string{"id", "titleMaxUnicodeCodePoints", "stateField", "stateType"}},
	} {
		if _, err := exactFields(root[shape.name], shape.fields...); err != nil {
			return nil, err
		}
	}
	var sourceItems []json.RawMessage
	if err := json.Unmarshal(root["tasks"], &sourceItems); err != nil {
		return nil, err
	}
	for _, item := range sourceItems {
		if _, err := exactFields(item, "id", "title", "done"); err != nil {
			return nil, err
		}
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	var handoff stage0Handoff
	if err := decoder.Decode(&handoff); err != nil {
		return nil, fmt.Errorf("decode stage 0 handoff: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, errors.New("stage 0 handoff must contain exactly one JSON object")
	}
	if handoff.SchemaVersion != 1 || handoff.Producer.Course != "go-language-foundations" ||
		handoff.Producer.Artifact != "study-task-list" || handoff.Producer.Format != "json" ||
		handoff.Consumer.Course != "go-http-service-basics" ||
		handoff.Consumer.Fixture != "fixtures/stage0-handoff.v1.json" ||
		handoff.TaskContract.ID != "positive unique integer" ||
		handoff.TaskContract.TitleMaxUnicodeCodePoints != maxTitleRunes ||
		handoff.TaskContract.StateField != "done" || handoff.TaskContract.StateType != "boolean" {
		return nil, errors.New("stage 0 handoff contract is not supported")
	}
	if handoff.Tasks == nil {
		return nil, errors.New("stage 0 handoff tasks must be an array")
	}
	if len(handoff.Tasks) > maxTasks {
		return nil, fmt.Errorf("stage 0 handoff exceeds %d tasks", maxTasks)
	}
	items := make([]task, 0, len(handoff.Tasks))
	seen := make(map[int]struct{}, len(handoff.Tasks))
	for index, imported := range handoff.Tasks {
		if imported.ID == nil || imported.Title == nil || imported.Done == nil {
			return nil, fmt.Errorf("stage 0 handoff task %d is missing a required field", index)
		}
		item := task{ID: *imported.ID, Title: *imported.Title, Done: *imported.Done}
		if item.ID < 1 {
			return nil, fmt.Errorf("stage 0 handoff task %d has an invalid ID", index)
		}
		if item.ID == int(^uint(0)>>1) {
			return nil, fmt.Errorf("stage 0 handoff task %d ID is too large", index)
		}
		if _, exists := seen[item.ID]; exists {
			return nil, fmt.Errorf("stage 0 handoff task %d repeats an ID", index)
		}
		seen[item.ID] = struct{}{}
		if item.Title == "" || strings.TrimSpace(item.Title) != item.Title ||
			utf8.RuneCountInString(item.Title) > maxTitleRunes {
			return nil, fmt.Errorf("stage 0 handoff task %d has an invalid title", index)
		}
		for _, character := range item.Title {
			if unicode.IsControl(character) {
				return nil, fmt.Errorf("stage 0 handoff task %d has an invalid title", index)
			}
		}
		items = append(items, item)
	}
	return items, nil
}

func decodeTaskRequest(w http.ResponseWriter, r *http.Request) (taskRequest, error) {
	var input taskRequest
	if err := readObject(w, r, maxRequestBytes, []string{"title"}, &input); err != nil {
		return taskRequest{}, errors.New("invalid JSON body")
	}
	if strings.TrimSpace(input.Title) == "" {
		return taskRequest{}, errors.New("title is required")
	}
	input.Title = strings.TrimSpace(input.Title)
	if utf8.RuneCountInString(input.Title) > maxTitleRunes {
		return taskRequest{}, errors.New("title is too long")
	}
	for _, character := range input.Title {
		if unicode.IsControl(character) {
			return taskRequest{}, errors.New("title contains a control character")
		}
	}
	return input, nil
}

func writeJSON(w http.ResponseWriter, status int, value any) error {
	data, encodeErr := json.Marshal(value)
	if encodeErr != nil {
		status = http.StatusInternalServerError
		data = []byte(`{"error":"response encoding failed"}`)
		slog.Error("response encoding failed")
	}
	data = append(data, '\n')
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	n, err := w.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	if err != nil {
		// Do not log the response body, request data or raw transport error.
		slog.Warn("response write failed", "status", status)
		return err
	}
	return encodeErr
}

func main() {
	if err := run(); err != nil {
		slog.Error("server stopped", "reason", err.Error())
		os.Exit(1)
	}
}

func run() error {
	port := flag.Int("port", 8080, "loopback HTTP port")
	handoffPath := flag.String("stage0-handoff", "", "load a stage 0 task snapshot into the in-memory HTTP service")
	flag.Parse()
	if *port < 1 || *port > 65535 {
		return errors.New("-port must be between 1 and 65535")
	}
	var initial []task
	if *handoffPath != "" {
		var err error
		initial, err = loadStage0Handoff(*handoffPath)
		if err != nil {
			return err
		}
	}
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(*port)))
	if err != nil {
		return fmt.Errorf("listen on 127.0.0.1:%d failed: %w", *port, err)
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(stop)
	return serveUntilStopped(listener, newServerWithTasks(initial), stop, 5*time.Second)
}

func serveUntilStopped(listener net.Listener, handler http.Handler, stop <-chan os.Signal, grace time.Duration) error {
	defer listener.Close()
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 2 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    8192,
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	slog.Info("listening", "addr", listener.Addr().String())

	select {
	case err := <-serveErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("HTTP serve failed: %w", err)
	case <-stop:
	}

	ctx, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		_ = server.Close()
		return fmt.Errorf("graceful shutdown failed: %w", err)
	}
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("HTTP serve failed: %w", err)
	}
	slog.Info("shutdown complete")
	return nil
}
