# Contributing to Pharmacy POS

Thank you for your interest in contributing to Pharmacy POS! This project is open source and welcomes contributions from the community.

## How to Contribute

### Reporting Issues

If you find a bug or have a feature request, please create an issue on our GitHub repository. When reporting issues, please include:

- A clear description of the problem
- Steps to reproduce the issue
- Expected vs actual behavior
- Any relevant error messages or logs

### Pull Requests

We welcome pull requests for bug fixes, new features, and improvements. Before submitting a pull request:

1. Fork the repository
2. Create a feature branch (`git checkout -b feature/your-feature-name`)
3. Make your changes
4. Write tests for new functionality
5. Ensure all tests pass (`go test ./...`)
6. Commit your changes with clear, descriptive messages
7. Push to your fork
8. Submit a pull request

### Code Style

- Follow Go's official style guide (Effective Go)
- Use meaningful variable and function names
- Write clear, concise comments
- Maintain consistent formatting
- Keep functions small and focused

### Testing

All contributions should include appropriate tests:

- Unit tests for new functionality
- Integration tests where applicable
- Ensure existing tests continue to pass

## Development Setup

### Prerequisites

- Go 1.21 or later
- Git

### Getting Started

```bash
# Clone the repository
git clone https://github.com/yourusername/pharmacy-pos.git
cd pharmacy-pos

# Install dependencies
go mod tidy

# Run tests
go test ./...

# Build the application
go build -o bin/pharmacy-pos ./cmd/pharmacy-pos
```

## Code of Conduct

By participating in this project, you agree to abide by our Code of Conduct. Please treat everyone with respect and professionalism.

## License

By contributing to Pharmacy POS, you agree that your contributions will be licensed under the MIT License.