GO ?= go
TAGS := goolm

.PHONY: build run test test-visual race vet fmt cross

# Same target list as .github/workflows/build.yml. Windows ARM64 is absent:
# GoUI v0.4.7 only ships FreeType offsets for windows/amd64.
PLATFORMS := darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64

build:
	$(GO) build -tags $(TAGS) ./...

# CGO is off on purpose: goolm is pure Go and GoUI loads the platform
# rendering/font libraries at runtime, so no cross toolchain is needed.
cross:
	@mkdir -p dist
	@for target in $(PLATFORMS); do \
		os=$${target%/*}; arch=$${target#*/}; ext=""; \
		if [ "$$os" = "windows" ]; then ext=".exe"; fi; \
		echo "building $$os/$$arch"; \
		CGO_ENABLED=0 GOWORK=off GOOS=$$os GOARCH=$$arch \
			$(GO) build -tags $(TAGS) -trimpath -ldflags '-s -w' \
			-o dist/matrix-client-$$os-$$arch$$ext . || exit 1; \
	done
	@uidir=$$(GOWORK=off $(GO) list -m -f '{{.Dir}}' github.com/kasuganosora/ui); \
		if [ -f "$$uidir/font/freetype/libfreetype.dll" ]; then \
			cp "$$uidir/font/freetype/libfreetype.dll" dist/; \
		fi

run:
	$(GO) run -tags $(TAGS) .

# Keep windowed tests in their own process: AppKit needs NSWindow on the
# main thread, so mixing them with state tests in one test binary is flaky.
test:
	$(GO) test -tags $(TAGS) ./matrix . -count=1
	$(GO) test -tags $(TAGS) ./panel -run 'Test[^V]' -count=1
	$(MAKE) test-visual

# Each windowed test gets its own process: AppKit/Metal keeps NSWindow and
# drawable state on the main thread, and creating many windows in one test
# binary intermittently crashes with an exit-code-1 native fault on CI.
test-visual:
	@for tn in $$($(GO) test -tags $(TAGS) ./panel -list '^TestVisual' | grep '^Test'); do \
		echo "visual: $$tn"; \
		$(GO) test -tags $(TAGS) ./panel -run "^$$tn$$" -count=1 || exit 1; \
	done

# AppKit requires NSWindow on the OS main thread. Under the race detector the
# windowed visual tests can land on another thread, so they run without -race
# here; every other test (and the whole matrix package) is race-checked.
race:
	$(GO) test -tags $(TAGS) -race ./matrix -count=1
	$(GO) test -tags $(TAGS) -race ./panel -run 'Test[^V]' -count=1
	$(MAKE) test-visual

# The AppKit drop bridge passes Objective-C object addresses (uintptr from
# purego.SyscallN) back into unsafe.Pointer to read C strings; the unsafeptr
# analyser flags that pattern even though the memory is not Go-managed. The
# upstream GoUI Cocoa layer has the same warnings. Everything else stays on.
vet:
	$(GO) vet -unsafeptr=false -tags $(TAGS) ./...

fmt:
	$(GO) fmt -tags $(TAGS) ./...
