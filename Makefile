GO ?= go
TAGS := goolm

.PHONY: build run test race vet fmt

build:
	$(GO) build -tags $(TAGS) ./...

run:
	$(GO) run -tags $(TAGS) .

# Keep windowed tests in their own process: AppKit needs NSWindow on the
# main thread, so mixing them with state tests in one test binary is flaky.
test:
	$(GO) test -tags $(TAGS) ./matrix . -count=1
	$(GO) test -tags $(TAGS) ./panel -run 'Test[^V]' -count=1
	$(GO) test -tags $(TAGS) ./panel -run TestVisual -count=1

# AppKit requires NSWindow on the OS main thread. Under the race detector the
# windowed visual tests can land on another thread, so they run without -race
# here; every other test (and the whole matrix package) is race-checked.
race:
	$(GO) test -tags $(TAGS) -race ./matrix -count=1
	$(GO) test -tags $(TAGS) -race ./panel -run 'Test[^V]' -count=1
	$(GO) test -tags $(TAGS) ./panel -run TestVisual -count=1

# The AppKit drop bridge passes Objective-C object addresses (uintptr from
# purego.SyscallN) back into unsafe.Pointer to read C strings; the unsafeptr
# analyser flags that pattern even though the memory is not Go-managed. The
# upstream GoUI Cocoa layer has the same warnings. Everything else stays on.
vet:
	$(GO) vet -unsafeptr=false -tags $(TAGS) ./...

fmt:
	$(GO) fmt -tags $(TAGS) ./...
