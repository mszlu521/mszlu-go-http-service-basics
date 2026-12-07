package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestStage0HandoffLoadsIntoHTTPStoreWithoutChangingTaskFacts(t *testing.T) {
	handoffPath := os.Getenv("STAGE0_HANDOFF")
	if handoffPath == "" {
		handoffPath = "fixtures/stage0-handoff.v1.json"
	}
	handoffTasks, err := loadStage0Handoff(handoffPath)
	if err != nil {
		t.Fatal(err)
	}
	router := newServerWithTasks(handoffTasks)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/tasks", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", response.Code, response.Body.String())
	}
	var got []task
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != len(handoffTasks) {
		t.Fatalf("task count=%d want=%d", len(got), len(handoffTasks))
	}
	for index, want := range handoffTasks {
		if got[index] != want {
			t.Fatalf("task %d changed during handoff: got=%+v want=%+v", index, got[index], want)
		}
	}

	created := httptest.NewRecorder()
	router.ServeHTTP(created, httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(`{"title":"迁移后新增"}`)))
	if created.Code != http.StatusCreated {
		t.Fatalf("post status=%d body=%s", created.Code, created.Body.String())
	}
	var next task
	if err := json.Unmarshal(created.Body.Bytes(), &next); err != nil {
		t.Fatal(err)
	}
	if next.ID != 4 {
		t.Fatalf("next id=%d want 4 after preserving sparse ids", next.ID)
	}
}

func TestStage0HandoffRejectsInvalidPayloads(t *testing.T) {
	fixture, err := os.ReadFile("fixtures/stage0-handoff.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	replace := func(old, next string) string {
		t.Helper()
		if !strings.Contains(string(fixture), old) {
			t.Fatalf("fixture does not contain %q", old)
		}
		return strings.Replace(string(fixture), old, next, 1)
	}
	cases := map[string]string{
		"unsupported producer": replace(`"go-language-foundations"`, `"other-course"`),
		"unknown field":        replace(`"done": true`, `"done": true, "ownerId": "not-allowed"`),
		"missing field":        replace(`, "done": true`, ``),
		"duplicate id":         replace(`"id": 3`, `"id": 1`),
		"trailing JSON":        string(fixture) + `{}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			path := t.TempDir() + "/handoff.json"
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := loadStage0Handoff(path); err == nil {
				t.Fatal("invalid handoff was accepted")
			}
		})
	}
	t.Run("invalid UTF-8", func(t *testing.T) {
		path := t.TempDir() + "/handoff.json"
		invalid := append(append([]byte(nil), fixture...), 0xff)
		if err := os.WriteFile(path, invalid, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadStage0Handoff(path); err == nil {
			t.Fatal("invalid UTF-8 handoff was accepted")
		}
	})
	t.Run("oversized handoff", func(t *testing.T) {
		path := t.TempDir() + "/handoff.json"
		if err := os.WriteFile(path, []byte(strings.Repeat(" ", maxStage0HandoffBytes+1)), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadStage0Handoff(path); err == nil {
			t.Fatal("oversized handoff was accepted")
		}
	})
}
