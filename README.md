# Pharmacy POS

A simple pharmacy point-of-sale system with a clean UI and comprehensive features.

## Features

- Modern, responsive UI built with Fyne
- Full inventory management
- Sales tracking and reporting
- Customer management
- Supplier management
- Tax handling
- Backup and restore functionality
- Multi-user support with role-based permissions
- Demo mode for testing

## Building

```bash
go build -o bin/pharmacy-pos ./cmd/pharmacy-pos
```

To build the API server:
```bash
go build -o bin/pharmacy-pos-api ./cmd/pharmacy-pos-api
```

## Running

### Desktop Application (GUI)

```bash
# Run with demo data
./bin/pharmacy-pos --demo

# Run with default configuration
./bin/pharmacy-pos

# Run with custom data directory
./bin/pharmacy-pos --data-dir /path/to/data
```

### API Server

```bash
# Run API server on port 8080 (default)
./bin/pharmacy-pos-api

# Run with demo mode
./bin/pharmacy-pos-api --demo

# Run with custom data directory and listen address
./bin/pharmacy-pos-api --data-dir /path/to/data --listen :9090
```

## Development

### Running Tests

```bash
go test ./...
```

### Code Structure

- `cmd/` - Main application binaries
- `internal/` - Core application logic
  - `application/` - Business logic
  - `domain/` - Domain models and entities
  - `infrastructure/` - Data access and infrastructure
  - `transport/httpapi/` - HTTP API server
  - `ui/` - User interface components
- `tools/` - Utility tools

## Requirements

- Go 1.21 or later
- Fyne GUI toolkit