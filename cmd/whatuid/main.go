package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"time"

	"github.com/diegosalas/whatui/internal/config"
	"github.com/diegosalas/whatui/internal/ipc"
	"github.com/diegosalas/whatui/internal/notify"
	"github.com/diegosalas/whatui/internal/paths"
	"github.com/diegosalas/whatui/internal/whatsapp"
)

func main() {
	f, err := os.OpenFile(paths.Data("whatuid.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to open log file: %v\n", err)
		os.Exit(1)
	}
	defer f.Close()
	log.SetOutput(f)
	log.SetFlags(log.Ltime | log.Lshortfile)
	log.Println("starting whatuid daemon")

	cfg, err := config.Load(paths.Data("config.toml"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to load config: %v\n", err)
		os.Exit(1)
	}

	client, err := whatsapp.NewClient()
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to create whatsapp client: %v\n", err)
		os.Exit(1)
	}
	defer client.Disconnect()

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	interval := time.Duration(cfg.Notifications.IntervalMinutes) * time.Minute
	notifier := notify.New(cfg.Notifications.Contacts, interval, cfg.Notifications.ActiveFrom, cfg.Notifications.ActiveUntil)

	srv := ipc.NewServer(client, notifier, cfg.AutoReplies)

	// Start the socket before Connect() so the TUI can connect and receive the
	// QR code event while pairing is in progress.
	go func() {
		if err := srv.Listen(ctx); err != nil {
			log.Printf("ipc: server error: %v", err)
		}
	}()
	log.Printf("listening on %s", ipc.SocketPath)

	wasPaired := client.IsPaired()

	if err := client.Connect(); err != nil {
		fmt.Fprintf(os.Stderr, "failed to connect: %v\n", err)
		os.Exit(1)
	}

	if !wasPaired {
		if !client.IsPaired() {
			fmt.Fprintln(os.Stderr, "\nPairing did not complete — no device was linked. Run 'make pair' and scan the QR again.")
			os.Exit(1)
		}
		fmt.Println("\nPaired successfully! Run 'make install' then 'whatui'.")
		return
	}

	// Remove any downloaded media left over from a previous run.
	client.CleanupMedia()
	// Merge any existing @lid chats into their phone-JID equivalents.
	client.CleanupLIDChats(ctx)
	// Backfill group sender names left as bare numbers by an earlier history sync.
	client.BackfillGroupSenderNames(ctx)

	<-ctx.Done()
	log.Println("daemon exiting")
}
