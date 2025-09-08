package common

import (
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
)

// ListDelegateConfig holds configuration for creating list delegates
type ListDelegateConfig struct {
	// KeyBindings defines the available key bindings
	KeyBindings map[string]key.Binding
	// HandleSelection is called when an item is selected
	HandleSelection func(item list.Item) tea.Cmd
	// HelpKeys defines which keys to show in help
	HelpKeys []string
}

// CreateListDelegate creates a list delegate with the given configuration
func CreateListDelegate(config ListDelegateConfig) list.DefaultDelegate {
	d := list.NewDefaultDelegate()

	d.UpdateFunc = func(msg tea.Msg, m *list.Model) tea.Cmd {
		if item := m.SelectedItem(); item != nil {
			switch msg := msg.(type) {
			case tea.KeyMsg:
				// Check if any configured key matches
				for keyName, keyBinding := range config.KeyBindings {
					if key.Matches(msg, keyBinding) {
						switch keyName {
						case "choose", "select", "enter":
							if config.HandleSelection != nil {
								return config.HandleSelection(item)
							}
						}
						// Other keys are handled by the parent screen
						return nil
					}
				}
			}
		}
		return nil
	}

	// Build help keys based on configuration
	var helpKeys []key.Binding
	for _, keyName := range config.HelpKeys {
		if binding, exists := config.KeyBindings[keyName]; exists {
			helpKeys = append(helpKeys, binding)
		}
	}

	d.ShortHelpFunc = func() []key.Binding {
		return helpKeys
	}

	d.FullHelpFunc = func() [][]key.Binding {
		return [][]key.Binding{helpKeys}
	}

	return d
}

// CommonKeyBindings provides commonly used key bindings
var CommonKeyBindings = map[string]key.Binding{
	"choose": key.NewBinding(
		key.WithKeys("enter"),
		key.WithHelp("enter", "choose"),
	),
	"back": key.NewBinding(
		key.WithKeys("b"),
		key.WithHelp("b", "back"),
	),
	"quit": key.NewBinding(
		key.WithKeys("q", "ctrl+c"),
		key.WithHelp("q", "quit"),
	),
	"refresh": key.NewBinding(
		key.WithKeys("r"),
		key.WithHelp("r", "refresh"),
	),
	"moveLeft": key.NewBinding(
		key.WithKeys(","),
		key.WithHelp(",", "move left"),
	),
	"moveRight": key.NewBinding(
		key.WithKeys("."),
		key.WithHelp(".", "move right"),
	),
	"addTask": key.NewBinding(
		key.WithKeys("n"),
		key.WithHelp("n", "new task"),
	),
	"escape": key.NewBinding(
		key.WithKeys("esc"),
		key.WithHelp("esc", "escape"),
	),
}

// SelectionMessage represents a generic selection message
type SelectionMessage struct {
	ItemID    string
	ItemTitle string
	ItemData  interface{}
}

// CreateSelectionHandler creates a handler that emits SelectionMessage
func CreateSelectionHandler(extractID func(list.Item) string, extractTitle func(list.Item) string, extractData func(list.Item) interface{}) func(list.Item) tea.Cmd {
	return func(item list.Item) tea.Cmd {
		return func() tea.Msg {
			var id, title string
			var data interface{}
			
			if extractID != nil {
				id = extractID(item)
			}
			if extractTitle != nil {
				title = extractTitle(item)
			}
			if extractData != nil {
				data = extractData(item)
			}
			
			return SelectionMessage{
				ItemID:    id,
				ItemTitle: title,
				ItemData:  data,
			}
		}
	}
}