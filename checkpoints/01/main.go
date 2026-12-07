package main

import (
	"log"
	"net/http"
)

func newServer() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			w.WriteHeader(http.StatusMethodNotAllowed)
			if _, err := w.Write([]byte("{\"error\":\"method not allowed\"}\n")); err != nil {
				log.Print("response write failed")
			}
			return
		}
		w.WriteHeader(http.StatusOK)
		if _, err := w.Write([]byte("{\"status\":\"ok\"}\n")); err != nil {
			log.Print("response write failed")
		}
	})
	return mux
}

func main() {
	log.Print("listening on 127.0.0.1:8080; checkpoint 01")
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", newServer()))
}
