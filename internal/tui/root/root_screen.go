package root

import (
	"reflect"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/systray"
)

var (
	systrayChan chan<- systray.SystrayMsg
)

type RootScreenModel struct {
	screenStack []tea.Model
}

func NewRootScreen(initialScreenModel tea.Model, tc chan<- systray.SystrayMsg) RootScreenModel {
	systrayChan = tc
	return RootScreenModel{screenStack: []tea.Model{initialScreenModel}}
}

func (m RootScreenModel) Init() tea.Cmd {
	return m.screenStack[len(m.screenStack)-1].Init()
}

func (m RootScreenModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m.screenStack[len(m.screenStack)-1].Update(msg)
}

func (m RootScreenModel) View() string {
	return m.screenStack[len(m.screenStack)-1].View()
}

func (m *RootScreenModel) PushScreen(currModel tea.Model, nextModel tea.Model) (tea.Model, tea.Cmd) {
	m.screenStack[len(m.screenStack)-1] = currModel
	m.screenStack = append(m.screenStack, nextModel)
	
	// Notify systray about screen change
	if isTimerScreen(nextModel) {
		m.PublishMessage(systray.SystrayMsg{
			Data: systray.ScreenChangeMessage{OnTimerScreen: true},
		})
	} else if isTimerScreen(currModel) {
		m.PublishMessage(systray.SystrayMsg{
			Data: systray.ScreenChangeMessage{OnTimerScreen: false},
		})
	}
	
	return m.screenStack[len(m.screenStack)-1], m.screenStack[len(m.screenStack)-1].Init()
}

func (m *RootScreenModel) PopScreen() (tea.Model, tea.Cmd) {
	var wasOnTimerScreen bool
	if len(m.screenStack) > 1 {
		wasOnTimerScreen = isTimerScreen(m.screenStack[len(m.screenStack)-1])
		m.screenStack = m.screenStack[:len(m.screenStack)-1]
	}

	currentScreen := m.screenStack[len(m.screenStack)-1]
	isNowOnTimerScreen := isTimerScreen(currentScreen)
	
	// Notify systray about screen change if we're transitioning to/from timer screen
	if wasOnTimerScreen != isNowOnTimerScreen {
		m.PublishMessage(systray.SystrayMsg{
			Data: systray.ScreenChangeMessage{OnTimerScreen: isNowOnTimerScreen},
		})
	}

	return currentScreen, currentScreen.Init()
}

func (m *RootScreenModel) PublishMessage(msg systray.SystrayMsg) {
	// Non-blocking send — the channel is buffered; drop stale messages if the
	// consumer falls behind (e.g. on slow SSH / iSH connections).
	select {
	case systrayChan <- msg:
	default:
	}
}

func isTimerScreen(model tea.Model) bool {
	typeName := reflect.TypeOf(model).String()
	return strings.Contains(typeName, "timerScreenModel")
}
