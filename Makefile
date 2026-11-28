MAKEFLAGS=--no-builtin-rules --no-builtin-variables --always-make

fmt:
	go tool golangci-lint fmt

lint:
	go tool golangci-lint run

build:
	go build -v ./...

test:
	go test -v ./...

# gqlgenc コマンド全体の所要時間を、合成のスキーマとクエリ (small・medium・large) で測る
bench:
	go test -run '^$$' -bench BenchmarkRun -benchtime 3x .
