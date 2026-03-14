package ui

import (
	"context"
	"log"
	"sort"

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
type chatsLoaded struct{ chats []whatsapp.Chat }

// unknownEvent is returned when we receive an event we don't handle, so
// Update still re-arms the listener.
type unknownEvent struct{}

// waitForEvent blocks until the next event on the channel and converts it to a tea.Msg.
func waitForEvent(ch <-chan whatsapp.Event) tea.Cmd {
	return func() tea.Msg {
		switch e := (<-ch).(type) {
		case whatsapp.MessageEvent:
			return msgReceived{msg: e.Message}
		case whatsapp.ChatsLoadedEvent:
			return chatsLoaded{chats: e.Chats}
		case whatsapp.ChatUpdatedEvent:
			return chatUpdated{chat: e.Chat}
		default:
			log.Printf("ui: unhandled event type %T", e)
			return unknownEvent{}
		}
	}
}

type chatUpdated struct{ chat whatsapp.Chat }
type messagesLoaded struct {
	chatJID  string
	messages []whatsapp.Message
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
	return App{
		client:   client,
		chatList: chatList{},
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
	return waitForEvent(a.client.Events())
}

func (a App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		a.width = msg.Width
		a.height = msg.Height
		a.layout()
		return a, waitForEvent(a.client.Events())

	case chatsLoaded:
		log.Printf("ui: chatsLoaded with %d chats", len(msg.chats))
		a.chatList.chats = msg.chats
		return a, tea.Batch(
			waitForEvent(a.client.Events()),
			loadMessages(a.client, a.chatList.selectedJID()),
		)

	case msgReceived:
		if msg.msg.ChatJID == a.chatList.selectedJID() {
			a.msgPane.appendMessage(msg.msg)
		}
		return a, waitForEvent(a.client.Events())

	case chatUpdated:
		a.upsertChat(msg.chat)
		return a, waitForEvent(a.client.Events())

	case messagesLoaded:
		log.Printf("ui: messagesLoaded chatJID=%s count=%d selectedJID=%s", msg.chatJID, len(msg.messages), a.chatList.selectedJID())
		if msg.chatJID == a.chatList.selectedJID() {
			a.msgPane.setMessages(msg.messages)
		}
		return a, nil

	case unknownEvent:
		return a, waitForEvent(a.client.Events())

	case tea.KeyMsg:
		return a.handleKey(msg)
	}

	// Forward key events to input when in insert mode.
	if a.statusBar.mode == modeInsert {
		var cmd tea.Cmd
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
			return a, loadMessages(a.client, a.chatList.selectedJID())
		}
		a.msgPane.scrollDown()
	case "k":
		if a.focus == panelChats {
			a.chatList.moveUp()
			return a, loadMessages(a.client, a.chatList.selectedJID())
		}
		a.msgPane.scrollUp()
	case "enter":
		if a.focus == panelChats {
			return a, loadMessages(a.client, a.chatList.selectedJID())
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

func loadMessages(client *whatsapp.Client, chatJID string) tea.Cmd {
	if chatJID == "" {
		return nil
	}
	return func() tea.Msg {
		msgs, err := client.LoadMessages(context.Background(), chatJID)
		if err != nil {
			log.Printf("load messages for %s: %v", chatJID, err)
		}
		log.Printf("load messages for %s: got %d", chatJID, len(msgs))
		return messagesLoaded{chatJID: chatJID, messages: msgs}
	}
}

// upsertChat adds a new chat or updates an existing one, then re-sorts by recency.
func (a *App) upsertChat(chat whatsapp.Chat) {
	for i, c := range a.chatList.chats {
		if c.JID == chat.JID {
			a.chatList.chats[i] = chat
			sort.Slice(a.chatList.chats, func(i, j int) bool {
				return a.chatList.chats[i].LastMessageAt.After(a.chatList.chats[j].LastMessageAt)
			})
			return
		}
	}
	a.chatList.chats = append(a.chatList.chats, chat)
	sort.Slice(a.chatList.chats, func(i, j int) bool {
		return a.chatList.chats[i].LastMessageAt.After(a.chatList.chats[j].LastMessageAt)
	})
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
