PREFIX ?= $(HOME)/.local
BINDIR ?= $(PREFIX)/bin
GO     ?= go
BIN    := neolore
SOURCES := $(shell find cmds internal -name '*.go') go.mod go.sum

.PHONY: all build install uninstall clean

all: build

build: $(BIN)

$(BIN): $(SOURCES)
	CGO_ENABLED=0 $(GO) build -o $(BIN) ./cmds/neolore

install: build
	mkdir -p $(DESTDIR)$(BINDIR)
	install -m 0755 $(BIN) $(DESTDIR)$(BINDIR)/neolore
	@echo "installed $(DESTDIR)$(BINDIR)/neolore"

uninstall:
	@target='$(DESTDIR)$(BINDIR)/neolore'; \
	if [ -z '$(DESTDIR)' ] && [ ! -e "$$target" ]; then target=$$(command -v neolore || true); fi; \
	if [ -n "$$target" ] && [ -e "$$target" ]; then \
		rm -f "$$target"; echo "removed $$target"; \
	else \
		echo "neolore is not installed"; \
	fi

clean:
	rm -f $(BIN)
