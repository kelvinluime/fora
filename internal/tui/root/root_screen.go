package root

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/session"
	"github.com/kelvinluime/fora/internal/systray"
)

// timerHolder is implemented by screens on which the session clock keeps
// counting: the timer screen, and the notes/history screens for the card being
// worked on. Any screen that doesn't implement it holds the clock, so time only
// accrues where the work is. Screen activation all funnels through this file,
// which is why the gate lives here rather than in each screen's Init.
type timerHolder interface {
	HoldsTimer() bool
}

func holdsTimer(m tea.Model) bool {
	h, ok := m.(timerHolder)
	return ok && h.HoldsTimer()
}

// timerScreen is implemented only by the timer screen itself, distinct from
// timerHolder: notes/history screens hold the clock but aren't the timer
// screen, so tray controls that act on the timer screen shouldn't enable
// there.
type timerScreen interface {
	IsTimerScreen() bool
}

func isTimerScreen(m tea.Model) bool {
	h, ok := m.(timerScreen)
	return ok && h.IsTimerScreen()
}

var (
	systrayChan chan<- systray.SystrayMsg
)

type RootScreenModel struct {
	screenStack []tea.Model
}

func NewRootScreen(initialScreenModel tea.Model, tc chan<- systray.SystrayMsg) RootScreenModel {
	systrayChan = tc
	session.Default.SetScreen(holdsTimer(initialScreenModel), isTimerScreen(initialScreenModel))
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

	session.Default.SetScreen(holdsTimer(nextModel), isTimerScreen(nextModel))
	return m.screenStack[len(m.screenStack)-1], m.screenStack[len(m.screenStack)-1].Init()
}

func (m *RootScreenModel) PopScreen() (tea.Model, tea.Cmd) {
	if len(m.screenStack) > 1 {
		m.screenStack = m.screenStack[:len(m.screenStack)-1]
	}

	currentScreen := m.screenStack[len(m.screenStack)-1]
	session.Default.SetScreen(holdsTimer(currentScreen), isTimerScreen(currentScreen))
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
