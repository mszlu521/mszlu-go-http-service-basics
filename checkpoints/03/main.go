package main

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

const maxRequestBytes = 1024
const maxTasks = 100
const maxTitleRunes = 80

type task struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
	Done  bool   `json:"done"`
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
	store := &taskStore{items: []task{}, next: 1}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/tasks", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			store.mu.RLock()
			tasks := append([]task{}, store.items...)
			store.mu.RUnlock()
			writeJSON(w, http.StatusOK, tasks)
		case http.MethodPost:
			input, err := decodeTaskRequest(w, r)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			store.mu.Lock()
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
	slog.Info("listening", "addr", "127.0.0.1:8080", "checkpoint", "02")
	if err := http.ListenAndServe("127.0.0.1:8080", newServer()); err != nil {
		slog.Error("server stopped", "reason", err.Error())
		os.Exit(1)
	}
}
