package root

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/focora/internal/config"
	"github.com/kelvinluime/focora/internal/db"
)

type createAppFolderIfNotExistMessage struct {
	err error
}

func createAppFolderIfNotExist() tea.Cmd {
	return func() tea.Msg {
		err := config.CreateConfigFileIfNotExist()
		if err != nil {
			return createAppFolderIfNotExistMessage{err}
		}

		return createAppFolderIfNotExistMessage{nil}
	}
}

type createSqlTablesIfNotExistMessage struct {
	err error
}

func createSqlTablesIfNotExist() tea.Cmd {
	return func() tea.Msg {
		err := db.CreateTablesIfNotExist()
		if err != nil {
			return createSqlTablesIfNotExistMessage{err}
		}

		return createSqlTablesIfNotExistMessage{nil}
	}
}
