DAEMON  = whatuid
BINARY  = whatui
LABEL   = com.$(USER).whatuid
PLIST   = $(HOME)/Library/LaunchAgents/$(LABEL).plist
BINDIR ?= $(HOME)/.local/bin
# Runtime data (databases, config, log) lives here — outside the source tree and
# outside TCC-protected ~/Documents so the launchd agent can read it. Override
# with WHATUI_DATA_DIR (the daemon honors the same variable).
DATADIR ?= $(HOME)/.whatui
# Build tags for the daemon. Set TAGS=whisper_cgo to link whisper.cpp in-process
# instead of shelling out to whisper-cli (requires whisper-cpp headers/libs and a
# native arm64 Go toolchain on Apple Silicon).
TAGS ?=

.PHONY: build install pair update uninstall logs

build:
	go build -tags "$(TAGS)" -o $(DAEMON) ./cmd/whatuid/
	go build -o $(BINARY) ./cmd/whatui/

# Seed the user's config into the data dir on first run; never clobber an edited one.
$(DATADIR)/config.toml:
	mkdir -p "$(DATADIR)"
	cp config.toml "$(DATADIR)/config.toml"

pair: build $(DATADIR)/config.toml
	@echo "Linking WhatsApp account — scan the QR code with your phone."
	@echo "WhatsApp → Settings → Linked Devices → Link a Device"
	@echo ""
	WHATUI_DATA_DIR="$(DATADIR)" ./$(DAEMON)

install: build $(DATADIR)/config.toml
	mkdir -p $(BINDIR) "$(DATADIR)"
	cp $(BINARY) $(BINDIR)/$(BINARY)
	cp $(DAEMON) $(BINDIR)/$(DAEMON)
	sed 's|__BIN__|$(BINDIR)/$(DAEMON)|g; s|__DATADIR__|$(DATADIR)|g; s|__LABEL__|$(LABEL)|g' support/daemon.plist.tmpl > $(PLIST)
	-launchctl unload $(PLIST) 2>/dev/null
	launchctl load $(PLIST)
	@echo ""
	@echo "Installed. Daemon is running in the background."
	@echo "  Data directory: $(DATADIR)"
	@echo ""
	@if ! echo "$(PATH)" | tr ':' '\n' | grep -qx "$(BINDIR)"; then \
		echo "  $(BINDIR) is not in your PATH. Add it:"; \
		echo "  echo 'export PATH=\"$(BINDIR):\$$PATH\"' >> ~/.zshrc && source ~/.zshrc"; \
		echo ""; \
	fi
	@echo "  Open the TUI: $(BINARY)"

update: build
	cp $(BINARY) $(BINDIR)/$(BINARY)
	cp $(DAEMON) $(BINDIR)/$(DAEMON)
	-launchctl unload $(PLIST) 2>/dev/null
	launchctl load $(PLIST)
	@echo "Updated and daemon restarted."

uninstall:
	-launchctl unload $(PLIST) 2>/dev/null
	rm -f $(PLIST) $(BINDIR)/$(BINARY) $(BINDIR)/$(DAEMON)
	@echo "Uninstalled. Data directory left in place: $(DATADIR)"

logs:
	tail -f "$(DATADIR)/whatuid.log"
