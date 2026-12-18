# TaskForge

**A self-hosted distributed job orchestration platform built with Go.**

TaskForge is an open-source platform designed to schedule, distribute, execute, and monitor background jobs across multiple workers.

It aims to provide a reliable foundation for applications that need asynchronous task processing, controlled execution, automatic retries, and visibility into job lifecycles — without depending on a managed third-party service.

> **Status:** Under active development. The initial phase focuses on the application foundation, database infrastructure, health checks, and graceful shutdown.

## Overview

TaskForge is being developed to address common challenges in distributed background processing:

- Persisting jobs reliably.
- Distributing work across multiple workers.
- Managing job execution and lifecycle transitions.
- Recovering from worker failures.
- Retrying failed jobs with configurable policies.
- Monitoring execution status and system health.

The long-term goal is to provide a lightweight, self-hosted alternative for applications that need control over their background processing infrastructure.

## Architecture

TaskForge follows a vertical-slice architecture, organizing functionality around business capabilities rather than technical layers alone.

The platform is designed around two primary components:

- **API Server:** Accepts job submissions, exposes management endpoints, and provides visibility into the platform.
- **Workers:** Claim available jobs, execute registered handlers, and report execution results.

PostgreSQL serves as the initial persistence and coordination layer.

### Technology stack

| Component | Technology |
|---|---|
| Language | Go |
| HTTP framework | Gin |
| Database | PostgreSQL |
| Database driver | pgx |
| Integration testing | Testcontainers |
| Logging | Go `log/slog` |
| Containerization | Docker |

## Design principles

- **Durability:** Job state is persisted in PostgreSQL.
- **Reliability:** The system is designed to recover from worker failures and interrupted executions.
- **Concurrency:** Multiple workers should be able to process jobs safely without claiming the same execution simultaneously.
- **At-least-once execution:** Jobs may execute more than once under failure conditions. Handlers should be designed to be idempotent when necessary.
- **Observability:** Execution state, failures, and system health should be visible and measurable.
- **Simplicity:** Prefer well-understood technologies and explicit architectural decisions over unnecessary complexity.

## Planned capabilities

The project roadmap includes:

- [ ] API server foundation and configuration
- [ ] PostgreSQL connection management
- [ ] Health and readiness endpoints
- [ ] Graceful shutdown
- [ ] Job submission and persistence
- [ ] Worker registration and job execution
- [ ] Atomic job claiming and concurrency control
- [ ] Execution tracking and attempt history
- [ ] Configurable retries and backoff strategies
- [ ] Job priorities and scheduling
- [ ] Worker heartbeats and abandoned-job recovery
- [ ] Job cancellation and timeouts
- [ ] Job dependencies and workflow orchestration
- [ ] Metrics, tracing, and operational visibility
- [ ] Docker Compose deployment
- [ ] CI/CD and comprehensive integration testing

## Development

### Prerequisites

- Go 1.25.3 or later
- PostgreSQL
- Docker (for integration tests using Testcontainers)

### Build

```bash
make build
```

### Run tests

```bash
make test
```

### Static analysis

```bash
make vet
```

For integration tests, ensure Docker is running and available to Testcontainers.

## Project structure

The codebase is organized around application features and shared infrastructure.

```text
taskforge/
├── cmd/
│   └── api/
├── docs/
│   └── ARCHITECTURE.md
├── internal/
│   ├── config/
│   ├── features/
│   ├── migrations/
│   └── shared/
│       └── database/
├── LICENSE
├── Makefile
├── README.md
├── go.mod
└── go.sum
```

The structure will evolve as new capabilities are introduced.

## Documentation

- [Architecture](docs/ARCHITECTURE.md)

## License

TaskForge is licensed under the [MIT License](LICENSE).

TaskForge is licensed under the [MIT License](LICENSE).
