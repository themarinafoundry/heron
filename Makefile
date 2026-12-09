# Build and install heron from source.
#   make              build ./bin/heron
#   make install      build and copy to $(BINDIR) (default ~/.local/bin, no sudo)
#   make install PREFIX=/usr/local
#   make uninstall
#   make test

PREFIX  ?= $(HOME)/.local
BINDIR  ?= $(PREFIX)/bin
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build install uninstall test clean

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/heron ./cmd/heron

install: build
	install -d "$(BINDIR)"
	install -m 0755 bin/heron "$(BINDIR)/heron"
	@echo "Installed $(BINDIR)/heron ($(VERSION))"
	@case ":$$PATH:" in *":$(BINDIR):"*) ;; *) echo "Add $(BINDIR) to your PATH, e.g. echo 'export PATH=\"$(BINDIR):\$$PATH\"' >> ~/.zshrc";; esac

uninstall:
	rm -f "$(BINDIR)/heron"
	@echo "Removed $(BINDIR)/heron. Run 'heron sync schedule --off' first if you enabled the schedule."

test:
	go vet ./...
	go test ./...

clean:
	rm -rf bin
