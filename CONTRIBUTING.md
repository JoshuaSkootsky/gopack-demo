# Contributing to gopack

Thanks for your interest in gopack! The project is in early development, so the most useful contributions right now are design feedback, compatibility findings, and focused patches with tests.

## Development setup

- Go 1.24 or newer
- Linux is recommended (needed to run the future rootless execution tests)
- No external dependencies, daemons, or build tags are required for the current code

```console
$ go test ./...
$ go vet ./...
$ gofmt -l .
```

A `Makefile` wraps these commands:

```console
$ make check
```

## Making changes

1. Open an issue or start a discussion before large changes — especially anything touching Dockerfile semantics, the workspace, or the execution helper. It is easier to agree on behavior before writing code.
2. Keep pull requests small and focused. One behavior per PR.
3. Add tests for new behavior. Parser changes should include table-driven cases in `internal/dockerfile/parser_test.go`; build-engine changes should cover both success and error paths.
4. Match the existing style: standard library first, small packages, explicit errors, no panics on malformed input.
5. Make sure `make check` passes.

## Compatibility questions

When a Dockerfile behavior is unclear, the reference is Docker/BuildKit's actual behavior, not what the documentation implies. If you report a compatibility bug, include the Dockerfile, the base image digest, and what Docker did versus what gopack did.

## Commit messages

Short imperative subject lines are preferred (`parser: handle escape directive`). There is no strict format.

## Code of conduct

Be decent. Assume good faith, critique ideas rather than people, and help newcomers get oriented. Harassment or personal attacks are not welcome in any project space.
