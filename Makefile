MAKEFLAGS=--no-builtin-rules --no-builtin-variables --always-make

fmt:
	go tool golangci-lint fmt

lint:
	go tool golangci-lint run

build:
	go build -v ./...

test:
	go test -v ./...

# Measure the total time of the gqlgenc command with synthetic schemas and queries (small, medium, large)
bench:
	go test -run '^$$' -bench BenchmarkRun -benchtime 3x .
