package select_task

import (
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/api/trello"
	"github.com/kelvinluime/fora/internal/cache"
	"github.com/kelvinluime/fora/internal/commands"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/systray"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/internal/tui/description"
	"github.com/kelvinluime/fora/internal/tui/timer"
	"github.com/kelvinluime/fora/styles"
	"github.com/spf13/viper"
)

type taskListItem struct {
	id          string
	title       string
	description string
	due         *time.Time
	dueComplete bool
}

func (i taskListItem) ID() string {
	return i.id
}

func (i taskListItem) Title() string {
	return i.title
}

func (i taskListItem) Description() string {
	desc := i.description

	// Add due date if present
	if i.due != nil {
		dueStr := formatDueDate(i.due, i.dueComplete)
		desc = desc + " • " + dueStr
	}

	return desc
}

func (i taskListItem) FilterValue() string {
	return i.title
}

// extractTrelloCardID extracts the card ID from a Trello URL
// URLs can be in format: https://trello.com/c/CARDID or https://trello.com/c/CARDID/card-name
func extractTrelloCardID(url string) (string, bool) {
	// Match Trello card URLs: https://trello.com/c/CARDID or https://trello.com/c/CARDID/anything
	re := regexp.MustCompile(`^https?://trello\.com/c/([a-zA-Z0-9]+)`)
	matches := re.FindStringSubmatch(url)
	if len(matches) > 1 {
		return matches[1], true
	}
	return "", false
}

// buildCardIndex builds a map from card short ID to card for in-memory mirror resolution.
func buildCardIndex(cards []*trello.Card) map[string]*trello.Card {
	index := make(map[string]*trello.Card, len(cards))
	for _, card := range cards {
		index[card.ShortLink] = card
		index[card.ID] = card
	}
	return index
}

// formatDueDate formats a due date with color coding based on status
func formatDueDate(due *time.Time, dueComplete bool) string {
	if due == nil {
		return ""
	}

	now := time.Now()
	// Convert UTC time from Trello API to local timezone
	dueTime := due.Local()

	// Format the date
	var dateStr string
	if dueTime.Year() == now.Year() && dueTime.Month() == now.Month() && dueTime.Day() == now.Day() {
		dateStr = "Today"
	} else if dueTime.Year() == now.Year() && dueTime.Month() == now.Month() && dueTime.Day() == now.Day()+1 {
		dateStr = "Tomorrow"
	} else if dueTime.Before(now.AddDate(0, 0, 7)) && dueTime.After(now) {
		dateStr = dueTime.Format("Mon Jan 2")
	} else {
		dateStr = dueTime.Format("Jan 2, 2006")
	}

	// Add time if it's set (not just a date)
	if dueTime.Hour() != 0 || dueTime.Minute() != 0 {
		dateStr += " " + dueTime.Format("3:04 PM")
	}

	// Color code based on status
	if dueComplete {
		return styles.SuccessStyle.Render("✓ " + dateStr)
	} else if dueTime.Before(now) {
		return styles.ErrorStyle.Render("⚠ " + dateStr)
	} else if dueTime.Before(now.AddDate(0, 0, 1)) {
		return styles.WarningStyle.Render("⏰ " + dateStr)
	}

	return styles.SubtleStyle.Render("📅 " + dateStr)
}

type taskScreenModel struct {
	tasksList             list.Model
	delegateKeys          *delegateKeyMap
	spinner               spinner.Model
	isFetchingTrelloCards bool
	currentBoardTitle     string
	currentBoardId        string
	isAddingTask          bool
	taskInput             textinput.Model
	width                 int
	height                int
	hasCachedCards        bool
}

func NewTaskScreen() taskScreenModel {
	var (
		delegateKeys      = newDelegateKeyMap()
		tasksListDelegate = newItemDelegate(delegateKeys)
		tasksList         = list.New(make([]list.Item, 0), tasksListDelegate, 0, 0)
		s                 = spinner.New()
		taskInput         = textinput.New()
	)

	tasksList.Title = "cards"
	tasksList.Styles.TitleBar = tasksList.Styles.TitleBar.PaddingLeft(0)
	tasksList.Paginator.ActiveDot = tasksList.Paginator.ActiveDot
	tasksList.Styles.PaginationStyle = tasksList.Styles.PaginationStyle.PaddingLeft(0)
	tasksList.Styles.HelpStyle = tasksList.Styles.HelpStyle.PaddingLeft(0)
	tasksList.SetShowStatusBar(false)
	tasksList.StatusMessageLifetime = 2 * time.Second

	taskInput.Prompt = "New task title: "

	return taskScreenModel{
		tasksList:             tasksList,
		delegateKeys:          delegateKeys,
		spinner:               s,
		isFetchingTrelloCards: true,
		currentBoardTitle:     "",
		isAddingTask:          false,
		taskInput:             taskInput,
	}
}

func (m taskScreenModel) Init() tea.Cmd {
	cmds := make([]tea.Cmd, 0)
	cmds = append(cmds, m.tasksList.NewStatusMessage(""))
	cmds = append(cmds, cache.QueryCachedBoardTitle())
	cmds = append(cmds, queryCachedCards())
	cmds = append(cmds, tea.WindowSize())
	cmds = append(cmds, tea.SetWindowTitle("Fora"))
	cmds = append(cmds, m.spinner.Tick)
	return tea.Batch(cmds...)
}

func (m taskScreenModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		h, v := styles.AppStyle.GetFrameSize()
		m.width = msg.Width
		m.height = msg.Height
		headerLines := 2 // board title + blank line
		m.tasksList.SetSize(m.width-h, m.height-v-headerLines)

	case systray.SystrayMsg:
		switch msg.Data.(type) {
		case systray.QuitMessage:
			return m, tea.Quit
		}
	case tea.KeyMsg:
		// When filtering allow the list component to handle key events
		if m.tasksList.FilterState() == list.Filtering {
			break
		}

		if m.taskInput.Focused() {
			switch msg.Type {
			case tea.KeyEsc:
				m.isAddingTask = false
				m.taskInput.Blur()
				return m, nil
			case tea.KeyCtrlC:
				return m, tea.Quit
			case tea.KeyEnter:
				m.isAddingTask = false
				m.taskInput.Blur()

				if m.taskInput.Value() != "" {
					return m, addTask(m.taskInput.Value())
				} else {
					return m, nil
				}
			}

			var cmd tea.Cmd
			m.taskInput, cmd = m.taskInput.Update(msg)
			return m, cmd
		}

		switch {
		case key.Matches(msg, m.delegateKeys.back):
			return tui.RootScreen.PopScreen()
		case key.Matches(msg, m.delegateKeys.moveLeft):
			item := m.tasksList.SelectedItem()
			if item == nil {
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("No task selected"))
			}

			taskItem, ok := item.(taskListItem)
			if !ok {
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("Selected item is not a task"))
			}

			if taskItem.id == "" {
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("Selected task has no ID"))
			}

			m.isFetchingTrelloCards = true
			return m, moveTaskLeft(taskItem.id)
		case key.Matches(msg, m.delegateKeys.moveRight):
			item := m.tasksList.SelectedItem()
			if item == nil {
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("No task selected"))
			}

			taskItem, ok := item.(taskListItem)
			if !ok {
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("Selected item is not a task"))
			}

			if taskItem.id == "" {
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("Selected task has no ID"))
			}

			m.isFetchingTrelloCards = true
			return m, moveTaskRight(taskItem.id)
		case key.Matches(msg, m.delegateKeys.addTask):
			if m.isAddingTask {
				return m, nil
			}
			m.isAddingTask = true
			m.taskInput.SetValue("")
			return m, m.taskInput.Focus()
		case key.Matches(msg, m.delegateKeys.archiveTask):
			item := m.tasksList.SelectedItem()
			if item == nil {
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("No task selected"))
			}

			taskItem, ok := item.(taskListItem)
			if !ok {
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("Selected item is not a task"))
			}

			if taskItem.id == "" {
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("Selected task has no ID"))
			}

			m.isFetchingTrelloCards = true
			return m, archiveTask(taskItem.id)
		}

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case cache.QueryCachedBoardTitleMessage:
		if msg.Err == nil {
			m.currentBoardTitle = msg.Title
		}

		cmds = append(cmds, getCurrentBoardTitle())

	case cache.CacheBoardTitleMessage:
		if msg.Err != nil {
			return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.Err.Error()))
		}

	case queryCachedCardsMessage:
		if msg.err == nil && len(msg.cards) > 0 {
			m.hasCachedCards = true
			cmds = append(cmds, m.tasksList.SetItems(cardsToItems(msg.cards)))
		}

		cmds = append(cmds, fetchTrelloCards())

	case fetchTrelloCardsMessage:
		if msg.err != nil {
			if m.hasCachedCards {
				m.isFetchingTrelloCards = false
				break
			}
			switch msg.err.(type) {
			case viper.ConfigFileNotFoundError:
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("Please create a config file in: ~/.fora/credential"))
			default:
				if strings.HasPrefix(msg.err.Error(), "HTTP request failure on ") {
					statusCode := strings.Split(msg.err.Error(), "\n")[1]
					if strings.Contains(statusCode, "401") {
						return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("Please check your Trello API key and token in ~/.fora/credential"))
					} else {
						return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("Unable to fetch boards: " + statusCode))
					}
				}
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.err.Error()))
			}
		}

		cards := msg.cards
		m.isFetchingTrelloCards = false
		m.tasksList.SetItems(cardsToItems(cards))
		return m, cache.CacheCards(cards)

	case startTimerMessage:
		duration, focused, err := config.GetCachedTimerState()
		if err != nil {
			return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle(err.Error()))
		}

		title := msg.itemTitle
		if !focused {
			title = "Break"
		}

		tui.RootScreen.PublishMessage(systray.SystrayMsg{
			Data: systray.SelectTaskMessage{
				Title:          title,
				CachedDuration: duration,
				CachedFocused:  focused,
			},
		})
		return tui.RootScreen.PushScreen(m, timer.NewTimerScreen(m.currentBoardTitle, m.currentBoardId, msg.itemID, msg.itemTitle))
	case openDescriptionMessage:
		return tui.RootScreen.PushScreen(m, description.NewDescriptionScreen(msg.itemID, msg.itemTitle))
	case commands.UpdateDescriptionMessage:
		if msg.Err != nil {
			return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.Err.Error()))
		}
	case getCurrentBoardTitleMessage:
		if msg.err == nil {
			m.currentBoardTitle = msg.title
			m.currentBoardId = msg.id
			m.isFetchingTrelloCards = true
		}
	case cache.CacheCardsMessage:
		if msg.Err != nil {
			return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.Err.Error()))
		}

		m.isFetchingTrelloCards = false
	case addTaskMessage:
		if msg.err != nil {
			return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.err.Error()))
		}

		m.isFetchingTrelloCards = true
		// Insert immediately with raw name for responsiveness, fetch will resolve mirrors
		return m, tea.Batch(
			m.tasksList.NewStatusMessage(styles.StatusMessageStyle("Successfully added task: "+msg.card.Name)),
			m.tasksList.InsertItem(0, taskListItem{
				id:          msg.card.ID,
				title:       msg.card.Name,
				description: msg.card.List.Name,
				due:         msg.card.Due,
				dueComplete: msg.card.DueComplete,
			}),
			fetchTrelloCards(),
		)
	case moveTaskRightMessage:
		if msg.err != nil {
			m.isFetchingTrelloCards = false
			return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.err.Error()))
		}

		m.isFetchingTrelloCards = false
		m.tasksList.SetItems(cardsToItems(msg.cards))
		return m, tea.Batch(
			m.tasksList.NewStatusMessage(styles.StatusMessageStyle("Task moved right to: "+msg.listName)),
			cache.CacheCards(msg.cards),
		)
	case moveTaskLeftMessage:
		if msg.err != nil {
			m.isFetchingTrelloCards = false
			return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.err.Error()))
		}

		m.isFetchingTrelloCards = false
		m.tasksList.SetItems(cardsToItems(msg.cards))
		return m, tea.Batch(
			m.tasksList.NewStatusMessage(styles.StatusMessageStyle("Task moved left to: "+msg.listName)),
			cache.CacheCards(msg.cards),
		)
	case archiveTaskMessage:
		if msg.err != nil {
			m.isFetchingTrelloCards = false
			return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.err.Error()))
		}

		m.isFetchingTrelloCards = false
		m.tasksList.SetItems(cardsToItems(msg.cards))
		return m, tea.Batch(
			m.tasksList.NewStatusMessage(styles.StatusMessageStyle("Task archived successfully")),
			cache.CacheCards(msg.cards),
		)
	}

	// Only let the list handle the message if we haven't already handled it
	if msg, ok := msg.(tea.KeyMsg); ok {
		if key.Matches(msg, m.delegateKeys.moveLeft) || key.Matches(msg, m.delegateKeys.moveRight) {
			// Don't pass move keys to the list component
			return m, tea.Batch(cmds...)
		}
	}

	newtasksList, cmd := m.tasksList.Update(msg)
	m.tasksList = newtasksList
	cmds = append(cmds, cmd)

	return m, tea.Batch(cmds...)
}

func Prepend[T any](slice []T, elems ...T) []T {
	return append(elems, slice...)
}

func (m taskScreenModel) View() string {
	var sb = strings.Builder{}

	if m.taskInput.Focused() {
		sb.WriteString(m.taskInput.View())
	} else {
		sb.WriteString("current board: ")
		sb.WriteString(activeForegroundBold.Render(m.currentBoardTitle))
	}

	sb.WriteString("\n\n")
	sb.WriteString(m.tasksList.View())

	rendered := styles.AppStyle.Width(m.width).Height(m.height).Render(sb.String())
	if m.isFetchingTrelloCards {
		rendered = strings.Replace(rendered, "    current board:", "  "+m.spinner.View()+" current board:", 1)
	}
	return rendered
}

// getListPosition returns the position of a list based on its name
// "doing" list always gets position -1 to appear first, others get their board position
func getListPosition(listName string, listPositions map[string]int) int {
	lowerName := strings.ToLower(listName)
	if lowerName == "doing" {
		return -1 // "doing" list always comes first
	}

	// For other lists, try to find their position
	// Since we don't have the list ID here, we'll use a simple approach:
	// assign positions based on common list names or alphabetical order as fallback
	commonListOrder := map[string]int{
		"to do":       0,
		"todo":        0,
		"backlog":     1,
		"in progress": 2,
		"in review":   3,
		"review":      3,
		"testing":     4,
		"done":        5,
		"complete":    5,
		"completed":   5,
	}

	if pos, exists := commonListOrder[lowerName]; exists {
		return pos
	}

	// For unknown lists, return a high number to put them at the end
	return 1000
}

// cardsToItems sorts cards and converts them to list items.
// Mirror card names should already be resolved before calling this.
func cardsToItems(cards []*trello.Card) []list.Item {
	sortedCards := sortCardsByList(cards)
	items := make([]list.Item, 0, len(sortedCards))
	for _, card := range sortedCards {
		items = append(items, taskListItem{
			id:          card.ID,
			title:       card.Name,
			description: card.List.Name,
			due:         card.Due,
			dueComplete: card.DueComplete,
		})
	}
	return items
}

// sortCardsByList sorts cards so that "doing" list cards appear first,
// then other lists by their board position, with newest cards at the top within each list
func sortCardsByList(cards []*trello.Card) []*trello.Card {
	sortedCards := make([]*trello.Card, len(cards))
	copy(sortedCards, cards)

	sort.SliceStable(sortedCards, func(i, j int) bool {
		listI := strings.ToLower(sortedCards[i].List.Name)
		listJ := strings.ToLower(sortedCards[j].List.Name)

		posI := getListPosition(listI, nil)
		posJ := getListPosition(listJ, nil)

		// Sort by list position first
		if posI != posJ {
			return posI < posJ
		}

		// Within the same list, sort by card position in descending order (newest first)
		return sortedCards[i].Pos > sortedCards[j].Pos
	})

	return sortedCards
}
