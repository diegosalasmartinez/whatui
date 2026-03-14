package ui

import (
	"context"
	// "fmt"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/diegosalas/whatui/internal/whatsapp"
)

type panel int

const (
	panelChats panel = iota
	panelMessages
)

// msgReceived carries a new incoming message into the Bubble Tea update loop.
type msgReceived struct{ msg whatsapp.Message }

// waitForMessage returns a Cmd that blocks until the next event arrives on the
// channel, then wraps it as a tea.Msg.
func waitForMessage(ch <-chan whatsapp.Event) tea.Cmd {
	return func() tea.Msg {
		evt := <-ch
		switch e := evt.(type) {
		case whatsapp.MessageEvent:
			// fmt.Printf("Message received %v\n", e)
			return msgReceived{msg: e.Message}
		}
		return nil
	}
}

// Root Bubble Tea model.
type App struct {
	client    *whatsapp.Client
	chatList  chatList
	msgPane   messagePane
	inputBox  inputBox
	statusBar statusBar
	focus     panel
	width     int
	height    int
}

func NewApp(client *whatsapp.Client) App {
	chats, _ := client.Chats()
	return App{
		client:   client,
		chatList: chatList{chats: chats},
		msgPane:  messagePane{},
		inputBox: newInputBox(),
		statusBar: statusBar{
			mode:      modeNormal,
			connected: true,
		},
		focus: panelChats,
	}
}

func (a App) Init() tea.Cmd {
	return waitForMessage(a.client.Events())
}

func (a App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		// fmt.Printf("Update: WindowSizeMsg\n")
		a.width = msg.Width
		a.height = msg.Height
		a.layout()
		return a, nil

	case msgReceived:
		// fmt.Println("Update: MsgReceived")
		if msg.msg.ChatJID == a.chatList.selectedJID() {
			a.msgPane.appendMessage(msg.msg)
		}
		return a, waitForMessage(a.client.Events())

	case tea.KeyMsg:
		// fmt.Println("Update: KeyMsg")
		return a.handleKey(msg)
	}

	// Forward key events to input when in insert mode.
	if a.statusBar.mode == modeInsert {
		var cmd tea.Cmd
		// fmt.Println("Update: InsertMode %v", msg)
		a.inputBox, cmd = a.inputBox.update(msg)
		return a, cmd
	}

	return a, nil
}

func (a *App) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if a.statusBar.mode == modeInsert {
		switch msg.String() {
		case "esc":
			a.statusBar.mode = modeNormal
			a.inputBox.blur()
			return a, nil
		case "enter":
			text := a.inputBox.value()
			if text != "" && a.chatList.selectedJID() != "" {
				go func() {
					_ = a.client.Send(context.Background(), a.chatList.selectedJID(), text)
				}()
				a.inputBox.reset()
			}
			return a, nil
		}
		var cmd tea.Cmd
		a.inputBox, cmd = a.inputBox.update(msg)
		return a, cmd
	}

	// Normal mode keybindings
	switch msg.String() {
	case "q", ":q":
		return a, tea.Quit
	case "i":
		a.statusBar.mode = modeInsert
		a.focus = panelMessages
		a.inputBox.focus()
		a.chatList.focused = false
		a.msgPane.focused = true
	case "h":
		a.focus = panelChats
		a.chatList.focused = true
		a.msgPane.focused = false
	case "l":
		a.focus = panelMessages
		a.chatList.focused = false
		a.msgPane.focused = true
	case "j":
		if a.focus == panelChats {
			a.chatList.moveDown()
		} else {
			a.msgPane.scrollDown()
		}
	case "k":
		if a.focus == panelChats {
			a.chatList.moveUp()
		} else {
			a.msgPane.scrollUp()
		}
	case "g":
		if a.focus == panelChats {
			a.chatList.top()
		} else {
			a.msgPane.top()
		}
	case "G":
		if a.focus == panelChats {
			a.chatList.bottom()
		} else {
			a.msgPane.bottom()
		}
	}
	return a, nil
}

func (a *App) layout() {
	statusH := 1
	inputH := 5
	contentH := a.height - statusH - inputH

	chatW := 28
	msgW := a.width - chatW

	a.chatList.width = chatW
	a.chatList.height = contentH
	a.msgPane.width = msgW
	a.msgPane.height = contentH
	a.inputBox.resize(a.width)
	a.statusBar.width = a.width
}

func (a App) View() string {
	content := lipgloss.JoinHorizontal(
		lipgloss.Top,
		a.chatList.view(),
		a.msgPane.view(),
	)
	return lipgloss.JoinVertical(
		lipgloss.Left,
		content,
		a.inputBox.view(),
		a.statusBar.view(),
	)
}
