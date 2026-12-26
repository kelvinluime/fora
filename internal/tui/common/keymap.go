package common

import (
	"github.com/charmbracelet/bubbles/key"
)

// KeymapBuilder provides a fluent interface for building keymaps
type KeymapBuilder struct {
	bindings map[string]key.Binding
}

// NewKeymapBuilder creates a new keymap builder
func NewKeymapBuilder() *KeymapBuilder {
	return &KeymapBuilder{
		bindings: make(map[string]key.Binding),
	}
}

// AddKey adds a key binding to the builder
func (kb *KeymapBuilder) AddKey(name string, keys []string, help string) *KeymapBuilder {
	displayKey := keys[0]
	if displayKey == " " {
		displayKey = "space"
	}
	kb.bindings[name] = key.NewBinding(
		key.WithKeys(keys...),
		key.WithHelp(displayKey, help),
	)
	return kb
}

// AddCommonKey adds a common key binding (choose, back, quit, etc.)
func (kb *KeymapBuilder) AddCommonKey(name string) *KeymapBuilder {
	if binding, exists := CommonKeyBindings[name]; exists {
		kb.bindings[name] = binding
	}
	return kb
}

// Build returns the final keymap
func (kb *KeymapBuilder) Build() map[string]key.Binding {
	return kb.bindings
}

// TimerKeymap creates a standard timer keymap
func TimerKeymap() map[string]key.Binding {
	return NewKeymapBuilder().
		AddKey("toggle", []string{" ", "p"}, "pause/resume").
		AddKey("skip", []string{"s"}, "skip").
		AddKey("reset", []string{"r"}, "reset").
		AddKey("activity", []string{"a"}, "activity").
		AddKey("description", []string{"enter"}, "description").
		AddKey("anonymous", []string{"i"}, "hide").
		AddCommonKey("back").
		AddCommonKey("quit").
		Build()
}

// ListKeymap creates a standard list keymap
func ListKeymap() map[string]key.Binding {
	return NewKeymapBuilder().
		AddCommonKey("choose").
		AddCommonKey("back").
		AddCommonKey("quit").
		Build()
}

// TaskListKeymap creates a keymap for task list screens
func TaskListKeymap() map[string]key.Binding {
	return NewKeymapBuilder().
		AddCommonKey("choose").
		AddCommonKey("refresh").
		AddCommonKey("moveLeft").
		AddCommonKey("moveRight").
		AddCommonKey("addTask").
		AddCommonKey("back").
		AddCommonKey("escape").
		Build()
}

// ExtractKeyBindings extracts key bindings from a map for help display
func ExtractKeyBindings(keymap map[string]key.Binding, keys []string) []key.Binding {
	var result []key.Binding
	for _, keyName := range keys {
		if binding, exists := keymap[keyName]; exists {
			result = append(result, binding)
		}
	}
	return result
}
