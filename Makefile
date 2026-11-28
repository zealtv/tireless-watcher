PREFIX ?= $(HOME)/.local
BINDIR ?= $(PREFIX)/bin

.PHONY: install
install:
	install -d "$(DESTDIR)$(BINDIR)"
	go build -o "$(DESTDIR)$(BINDIR)/tireless-watcher" ./cmd/tireless-watcher
