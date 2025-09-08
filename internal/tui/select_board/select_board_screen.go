package select_board

import (
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/focora/internal/api/trello"
	"github.com/kelvinluime/focora/internal/cache"
	"github.com/kelvinluime/focora/internal/systray"
	"github.com/kelvinluime/focora/internal/tui"
	"github.com/kelvinluime/focora/styles"
	"github.com/spf13/viper"
)

type SelectBoardScreenModel struct {
	boardsList             list.Model
	delegateKeys           *delegateKeyMap
	spinner                spinner.Model
	isFetchingTrelloBoards bool
	currentBoardTitle      string
}

func NewSelectBoardScreen() SelectBoardScreenModel {
	var (
		delegateKeys       = newDelegateKeyMap()
		boardsListDelegate = newItemDelegate(delegateKeys)
		boardsList         = list.New(make([]list.Item, 0), boardsListDelegate, 0, 0)
		s                  = spinner.New()
	)

	boardsList.Title = "boards"
	boardsList.SetShowStatusBar(false)
	boardsList.StatusMessageLifetime = 3 * time.Second

	return SelectBoardScreenModel{
		boardsList:             boardsList,
		delegateKeys:           delegateKeys,
		spinner:                s,
		isFetchingTrelloBoards: true,
		currentBoardTitle:      "",
	}
}

func (m SelectBoardScreenModel) Init() tea.Cmd {
	cmds := make([]tea.Cmd, 0)
	cmds = append(cmds, cache.QueryCachedBoardTitle())
	cmds = append(cmds, queryCachedBoards())
	cmds = append(cmds, m.spinner.Tick)
	cmds = append(cmds, tea.WindowSize())
	return tea.Batch(cmds...)
}

func (m SelectBoardScreenModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		h, v := styles.AppStyle.GetFrameSize()
		m.boardsList.SetSize(msg.Width-h, msg.Height-v)
	case systray.SystrayMsg:
		switch msg.Data.(type) {
		case systray.QuitMessage:
			return m, tea.Quit
		}

	case tea.KeyMsg:
		// Don't match any of the keys below if we're actively filtering.
		if m.boardsList.FilterState() == list.Filtering {
			break
		}

		switch {
		case key.Matches(msg, m.delegateKeys.back):
			return tui.RootScreen.PopScreen()
		case key.Matches(msg, m.delegateKeys.refresh):
			m.isFetchingTrelloBoards = true
			return m, fetchTrelloBoards()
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
			return m, m.boardsList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.Err.Error()))
		}

	case fetchTrelloBoardsMessage:
		m.isFetchingTrelloBoards = false

		if msg.err != nil {
			switch msg.err.(type) {
			case viper.ConfigFileNotFoundError:
				return m, m.boardsList.NewStatusMessage(styles.ErrorStatusMessageStyle("Please create a config file in: ~/.focora/credential"))
			default:
				if strings.HasPrefix(msg.err.Error(), "HTTP request failure on ") {
					statusCode := strings.Split(msg.err.Error(), "\n")[1]
					if strings.Contains(statusCode, "401") {
						return m, m.boardsList.NewStatusMessage(styles.ErrorStatusMessageStyle("Please check your Trello API key and token in ~/.focora/credential"))
					} else {
						return m, m.boardsList.NewStatusMessage(styles.ErrorStatusMessageStyle("Unable to fetch boards: " + statusCode))
					}
				}
				return m, m.boardsList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.err.Error()))
			}
		}

		boards := sortBoards(msg.boards)
		newItems := make([]list.Item, 0, len(boards))

		for _, board := range boards {
			title := board.Name

			if board.Starred {
				title = "⭐️ " + title
			}

			newItems = append(newItems, boardsListItem{
				id:            board.ID,
				title:         title,
				originalTitle: board.Name,
				description:   "workspace: " + board.Organization.DisplayName,
			})
		}

		cmds = append(cmds, m.boardsList.SetItems(newItems))
		cmds = append(cmds, cacheBoards(msg.boards))

	case insertCurrentBoardIdToConfigTableMessage:
		m.boardsList.StopSpinner()
		if msg.err != nil {
			return m, m.boardsList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.err.Error()))
		}

		m.currentBoardTitle = msg.boardTitle
	case getCurrentBoardTitleMessage:
		if msg.err != nil {
			cmds = append(cmds, m.boardsList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.err.Error())))
		}

		m.currentBoardTitle = msg.title
		cmds = append(cmds, cache.CacheBoardTitle(msg.title))

	case cacheBoardsMessage:
		if msg.err != nil {
			return m, m.boardsList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.err.Error()))
		}

		m.boardsList.StopSpinner()
	case queryCachedBoardsMessage:
		if msg.err == nil {
			boards := sortBoards(msg.boards)
			newItems := make([]list.Item, 0, len(boards))

			for _, board := range boards {
				title := board.Name

				if board.Starred {
					title = "⭐️ " + title
				}

				newItems = append(newItems, boardsListItem{
					id:            board.ID,
					title:         title,
					originalTitle: board.Name,
					description:   "workspace: " + board.Organization.DisplayName,
				})
			}

			cmds = append(cmds, m.boardsList.SetItems(newItems))
		}

		cmds = append(cmds, fetchTrelloBoards())
	}

	var cmd tea.Cmd
	m.spinner, cmd = m.spinner.Update(msg)
	cmds = append(cmds, cmd)

	newBoardsListModel, cmd := m.boardsList.Update(msg)
	m.boardsList = newBoardsListModel
	cmds = append(cmds, cmd)

	return m, tea.Batch(cmds...)
}

func sortBoards(boards []*trello.Board) []*trello.Board {
	starredBoards := make([]*trello.Board, 0)
	otherBoards := make([]*trello.Board, 0)

	for _, board := range boards {
		if board.Starred {
			starredBoards = append(starredBoards, board)
		} else {
			otherBoards = append(otherBoards, board)
		}
	}

	return append(starredBoards, otherBoards...)
}

func (m SelectBoardScreenModel) View() string {
	var sb = strings.Builder{}

	if m.isFetchingTrelloBoards {
		sb.WriteString(m.spinner.View())
		sb.WriteString(" ")
	} else {
		sb.WriteString("  ")
	}

	sb.WriteString("current board: ")
	sb.WriteString(activeForegroundBold.Render(m.currentBoardTitle))
	sb.WriteString("\n\n")
	sb.WriteString(m.boardsList.View())

	return styles.AppStyle.Render(sb.String())
}
