package select_board

type tasksListItem struct {
	id          string
	title       string
	description string
}

func (i tasksListItem) ID() string          { return i.id }
func (i tasksListItem) Title() string       { return i.title }
func (i tasksListItem) Description() string { return i.description }
func (i tasksListItem) FilterValue() string { return i.title }

type boardsListItem struct {
	id            string
	title         string
	originalTitle string
	workspace     string // grouping key: "Local", the Trello org display name, or "Personal"
	starred       bool
}

func (i boardsListItem) ID() string            { return i.id }
func (i boardsListItem) Title() string         { return i.title }
func (i boardsListItem) OriginalTitle() string { return i.originalTitle }
func (i boardsListItem) Description() string   { return i.workspace }
func (i boardsListItem) Starred() bool         { return i.starred }
func (i boardsListItem) FilterValue() string   { return i.title }
