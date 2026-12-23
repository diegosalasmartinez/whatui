package main

import (
	"fmt"
	"log"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/diegosalasmartinez/whatui/internal/ipc"
	"github.com/diegosalasmartinez/whatui/internal/ui"
)

func main() {
	f, err := os.OpenFile("whatui.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to open log file: %v\n", err)
		os.Exit(1)
	}
	defer f.Close()
	log.SetOutput(f)
	log.SetFlags(log.Ltime | log.Lshortfile)

	client, err := ipc.Dial()
	if err != nil {
		fmt.Fprintf(os.Stderr, "cannot connect to daemon: %v\n", err)
		fmt.Fprintf(os.Stderr, "start the daemon first with: whatuid\n")
		os.Exit(1)
	}
	defer client.Close()

	p := tea.NewProgram(ui.NewApp(client), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "error running UI: %v\n", err)
		os.Exit(1)
	}
}
