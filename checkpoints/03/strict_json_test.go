package main

import (
	"net/http"
	"net/http/httptest"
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
