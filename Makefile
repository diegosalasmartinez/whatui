DAEMON  = whatuid
BINARY  = whatui
LABEL   = com.$(USER).whatuid
PLIST   = $(HOME)/Library/LaunchAgents/$(LABEL).plist
BINDIR ?= $(HOME)/.local/bin
DIR     = $(CURDIR)

.PHONY: build install pair update uninstall logs

build:
	go build -o $(DAEMON) ./cmd/whatuid/
	go build -o $(BINARY) ./cmd/whatui/

pair: build
	@echo "Linking WhatsApp account — scan the QR code with your phone."
	@echo "WhatsApp → Settings → Linked Devices → Link a Device"
	@echo ""
	./$(DAEMON)

install: build
	mkdir -p $(BINDIR)
	cp $(BINARY) $(BINDIR)/$(BINARY)
	sed 's|__DIR__|$(DIR)|g; s|__LABEL__|$(LABEL)|g' support/daemon.plist.tmpl > $(PLIST)
	-launchctl unload $(PLIST) 2>/dev/null
	launchctl load $(PLIST)
	@echo ""
	@echo "Installed. Daemon is running in the background."
	@echo ""
	@if ! echo "$(PATH)" | tr ':' '\n' | grep -qx "$(BINDIR)"; then \
		echo "  $(BINDIR) is not in your PATH. Add it:"; \
		echo "  echo 'export PATH=\"$(BINDIR):\$$PATH\"' >> ~/.zshrc && source ~/.zshrc"; \
		echo ""; \
	fi
	@echo "  Open the TUI: $(BINARY)"

update: build
	cp $(BINARY) $(BINDIR)/$(BINARY)
	-launchctl unload $(PLIST) 2>/dev/null
	launchctl load $(PLIST)
	@echo "Updated and daemon restarted."

uninstall:
	-launchctl unload $(PLIST) 2>/dev/null
	rm -f $(PLIST) $(BINDIR)/$(BINARY)
	@echo "Uninstalled. Databases (whatui.db, whatui-data.db) left in place."

logs:
	tail -f $(DIR)/whatuid.log
