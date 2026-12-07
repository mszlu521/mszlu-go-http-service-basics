package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestStrictHTTPInputRejectsAmbiguousJSONWithoutConsumingIDs(t *testing.T) {
	for _, input := range []string{
		`{"title":"one","title":"two"}`, `{"title":"one","\u0074itle":"two"}`,
		`{"Title":"case mismatch"}`, `{"title":"\ud800"}`, `{"title":"\udfff"}`,
		`{"title":"ok"} {}`, "{\"title\":\"" + string([]byte{0xff}) + "\"}",
	} {
		router := newServer()
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(input)))
		if response.Code != http.StatusBadRequest {
			t.Fatalf("input=%q status=%d body=%s", input, response.Code, response.Body.String())
		}
		valid := httptest.NewRecorder()
		router.ServeHTTP(valid, httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(`{"title":"valid"}`)))
		if valid.Code != http.StatusCreated || !strings.Contains(valid.Body.String(), `"id":1`) {
			t.Fatalf("bad input consumed ID: %s", valid.Body.String())
		}
	}
}

func TestUnicodeValidationPreservesPairsAndLiteralBackslashes(t *testing.T) {
	for _, input := range []string{`{"title":"\ud83d\ude00"}`, `{"title":"😀"}`, `{"title":"\\ud800"}`,
		`{"title":"quote: \" ; slash: \\"}`, `{"title":"\ufffd"}`} {
		response := httptest.NewRecorder()
		newServer().ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(input)))
		if response.Code != http.StatusCreated {
			t.Fatalf("valid Unicode rejected: %q: %s", input, response.Body.String())
		}
	}
	for _, input := range []string{`{"title":"\ud800x"}`, `{"title":"\ud800\u0061"}`, `{"title":"\ud800\ud800"}`} {
		if validateJSON([]byte(input)) == nil {
			t.Fatalf("invalid surrogate accepted: %s", input)
		}
	}
}

func TestStage0HandoffRejectsAmbiguousJSONAndPreservesSourceBytes(t *testing.T) {
	fixture, err := os.ReadFile("fixtures/stage0-handoff.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{
		bytes.Replace(fixture, []byte(`"schemaVersion": 1`), []byte(`"schemaVersion": 1, "schemaVersion": 1`), 1),
		bytes.Replace(fixture, []byte(`"course": "go-language-foundations"`), []byte(`"course": "go-language-foundations", "course": "go-language-foundations"`), 1),
		bytes.Replace(fixture, []byte(`"schemaVersion": 1`), []byte(`"schemaVersion": 1.5`), 1),
		bytes.Replace(fixture, []byte(`"schemaVersion"`), []byte(`"SchemaVersion"`), 1),
		bytes.Replace(fixture, []byte(`"done": true`), []byte(`"Done": true`), 1),
		bytes.Replace(fixture, []byte(`"复习 HTTP 状态码"`), []byte(`"\ud800"`), 1),
	} {
		if bytes.Equal(data, fixture) {
			t.Fatal("mutation did not change fixture")
		}
		path := t.TempDir() + "/bad.json"
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadStage0Handoff(path); err == nil {
			t.Fatalf("bad snapshot accepted: %s", data)
		}
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(data, after) {
			t.Fatal("rejected input was rewritten")
		}
	}
}

func TestImportedIDLimitRejectsCreationWithoutOverflow(t *testing.T) {
	initial := []task{{ID: int(^uint(0)>>1) - 1, Title: "boundary", Done: false}}
	router := newServerWithTasks(initial)
	for index := 0; index < 2; index++ {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(`{"title":"new"}`)))
		if response.Code != http.StatusConflict {
			t.Fatalf("ID exhaustion status=%d body=%s", response.Code, response.Body.String())
		}
	}
	listed := httptest.NewRecorder()
	router.ServeHTTP(listed, httptest.NewRequest(http.MethodGet, "/tasks", nil))
	if strings.Count(listed.Body.String(), `"id":`) != 1 {
		t.Fatalf("exhaustion changed state: %s", listed.Body.String())
	}
}
