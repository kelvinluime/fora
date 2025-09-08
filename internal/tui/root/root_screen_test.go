package root

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

type dummyModel struct{}

func (dummyModel) Init() tea.Cmd                           { return nil }
func (dummyModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) { return dummyModel{}, nil }
func (dummyModel) View() string                            { return "dummy" }

func TestPushPopScreen(t *testing.T) {
	m := NewRootScreen(dummyModel{}, nil)
	if len(m.screenStack) != 1 {
		t.Fatalf("expected initial stack size 1, got %d", len(m.screenStack))
	}
	_, _ = m.PushScreen(dummyModel{}, dummyModel{})
	if len(m.screenStack) != 2 {
		t.Fatalf("expected stack size 2 after push, got %d", len(m.screenStack))
	}
	_, _ = m.PopScreen()
	if len(m.screenStack) != 1 {
		t.Fatalf("expected stack size 1 after pop, got %d", len(m.screenStack))
	}
}
