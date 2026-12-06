# Go HTTP Service Basics

This repository contains the completed reference implementation for the Go HTTP service course. Follow the course lesson text first; use this repository afterward to compare your implementation.

## Requirements

Go 1.23.1 or newer. The project uses only the Go standard library.

## Check the project

```sh
gofmt -w *.go
go test -count=1 ./...
go vet ./...
go test -tags=pendingexercise -count=1 ./...
```

Run the service with the synthetic handoff fixture:

```sh
go run . -stage0-handoff fixtures/stage0-handoff.v1.json -port 8080
```

The service listens on `127.0.0.1`. Tasks live in process memory. The fixture is loaded read-only at startup.

## Endpoints

- `GET /health`
- `GET /tasks` and `GET /tasks?status=pending`
- `POST /tasks`
- `PATCH /tasks/{id}/done`
- `POST /ticket-preview` (validates and returns `subject` and `body`; it does not call a model)

The server has no database, authentication, or external model connection.
