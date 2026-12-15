GO ?= go
TAGS := goolm

.PHONY: build run test race vet fmt

build:
	$(GO) build -tags $(TAGS) ./...

run:
	$(GO) run -tags $(TAGS) .

test:
	$(GO) test -tags $(TAGS) ./...

race:
	$(GO) test -tags $(TAGS) -race ./...

vet:
	$(GO) vet -tags $(TAGS) ./...

fmt:
	$(GO) fmt -tags $(TAGS) ./...
