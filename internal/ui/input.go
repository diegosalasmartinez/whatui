package ui

import (
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
)

type inputBox struct {
	ta    textarea.Model
	width int
}

func newInputBox() inputBox {
	ta := textarea.New()
	ta.Placeholder = "i to type, Enter to send..."
	ta.CharLimit = 4096
	ta.ShowLineNumbers = false
	ta.SetHeight(3)
	return inputBox{ta: ta}
}

func (ib *inputBox) focus() {
	ib.ta.Focus()
}

func (ib *inputBox) blur() {
	ib.ta.Blur()
}

func (ib *inputBox) value() string {
	return ib.ta.Value()
}

func (ib *inputBox) reset() {
	ib.ta.Reset()
}

func (ib *inputBox) setValue(s string) {
	ib.ta.SetValue(s)
}

func (ib *inputBox) resize(w int) {
	ib.width = w
	ib.ta.SetWidth(w - 4)
}

func (ib inputBox) update(msg tea.Msg) (inputBox, tea.Cmd) {
	var cmd tea.Cmd
	ib.ta, cmd = ib.ta.Update(msg)
	return ib, cmd
}

func (ib inputBox) view() string {
	return stylePanel.Width(ib.width - 2).Render(ib.ta.View())
}
