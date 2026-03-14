package main

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/diegosalas/whatui/internal/ui"
	"github.com/diegosalas/whatui/internal/whatsapp"
)

func main() {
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

	p := tea.NewProgram(ui.NewApp(client), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "error running UI: %v\n", err)
		os.Exit(1)
	}
}
