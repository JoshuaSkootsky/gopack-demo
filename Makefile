GO ?= go

.PHONY: test vet fmt-check check tidy

test:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

fmt-check:
	@unformatted="$$(gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then \
		echo "These files need gofmt:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

check: vet fmt-check test

tidy:
	$(GO) mod tidy
