package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/diegosalas/whatui/internal/ipc"
	"github.com/diegosalas/whatui/internal/whatsapp"
)

func main() {
	f, err := os.OpenFile("whatuid.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to open log file: %v\n", err)
		os.Exit(1)
	}
	defer f.Close()
	log.SetOutput(f)
	log.SetFlags(log.Ltime | log.Lshortfile)
	log.Println("starting whatuid daemon")

	client, err := whatsapp.NewClient()
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to create whatsapp client: %v\n", err)
		os.Exit(1)
	}
	defer client.Disconnect()

	if err := client.Connect(); err != nil {
		fmt.Fprintf(os.Stderr, "failed to connect: %v\n", err)
		os.Exit(1)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	// Merge any existing @lid chats into their phone-JID equivalents.
	client.CleanupLIDChats(ctx)

	srv := ipc.NewServer(client)
	log.Printf("listening on %s", ipc.SocketPath)
	fmt.Printf("whatuid listening on %s\n", ipc.SocketPath)

	if err := srv.Listen(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "server error: %v\n", err)
		os.Exit(1)
	}
	log.Println("daemon exiting")
}
