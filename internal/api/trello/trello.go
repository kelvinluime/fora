// internal/api/trello/client.go
package trello

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/adlio/trello"
	"github.com/kelvinluime/fora/internal/config"
)

type Board = trello.Board
type Card = trello.Card
type List = trello.List
type Arguments = trello.Arguments

var clientOverride *trello.Client

// SetClientForTest allows tests to inject a mock Trello client pointed at a
// local httptest.Server. Call with nil to clear.
func SetClientForTest(c *trello.Client) { clientOverride = c }

// -----------------------------------------------------------------------------
// Client acquisition
// -----------------------------------------------------------------------------

func getTrelloClient() (*trello.Client, error) {
	// If a test injected a client, use it.
	if clientOverride != nil {
		return clientOverride, nil
	}

	trelloApiKey, getTrelloApiKeyErr := config.GetTrelloApiKey()
	trelloApiToken, getTrelloApiTokenErr := config.GetTrelloApiToken()
	if getTrelloApiKeyErr != nil || getTrelloApiTokenErr != nil {
		return nil, fmt.Errorf("please provide trello_api_key and trello_api_token in ~/.fora/credential")
	}

	return trello.NewClient(trelloApiKey, trelloApiToken), nil
}

// -----------------------------------------------------------------------------
// Existing higher-level helpers (kept as-is for compatibility)
// -----------------------------------------------------------------------------

func GetBoard(id string, extraArgs ...trello.Arguments) (*trello.Board, error) {
	trelloClient, err := getTrelloClient()
	if err != nil {
		return nil, err
	}
	// Keep including organization in response; extraArgs currently unused.
	board, err := trelloClient.GetBoard(id, trello.Arguments{"organization": "true"})
	if err != nil {
		return nil, err
	}
	return board, nil
}

func GetMyBoards() ([]*trello.Board, error) {
	trelloClient, err := getTrelloClient()
	if err != nil {
		return nil, err
	}
	boards, err := trelloClient.GetMyBoards(trello.Arguments{
		"organization": "true",
		"filter":       "open",
		"lists":        "open",
	})
	if err != nil {
		return nil, err
	}
	return boards, nil
}

func GetCards(boardId string) ([]*trello.Card, error) {
	board, err := GetBoard(boardId)
	if err != nil {
		return nil, err
	}

	cards, err := board.GetCards()
	if err != nil {
		return nil, err
	}

	lists, err := board.GetLists(trello.Defaults())
	if err != nil {
		return nil, err
	}

	// Create a map of list IDs to their positions
	listPositions := make(map[string]int)
	for i, list := range lists {
		listPositions[list.ID] = i
	}

	for _, card := range cards {
		for _, list := range lists {
			if card.IDList == list.ID {
				card.List = list
				// Store the list position - we'll use this for sorting
				// Note: This requires adding a custom field to store list position
				// For now, we'll pass the list positions separately to the sorting function
				break
			}
		}
	}

	return cards, nil
}

func AddCard(boardId, listId, title string) (*trello.Card, error) {
	trelloClient, err := getTrelloClient()
	if err != nil {
		return nil, err
	}

	list, err := trelloClient.GetList(listId, trello.Arguments{})
	if err != nil {
		return nil, fmt.Errorf("failed to get list: %w", err)
	}

	card := trello.Card{
		Name:   title,
		IDList: list.ID,
	}
	if err := list.AddCard(&card, trello.Arguments{}); err != nil {
		return nil, fmt.Errorf("failed to add card: %w", err)
	}

	return &card, nil
}

func GetCard(cardID string) (*trello.Card, error) {
	cl, err := getTrelloClient()
	if err != nil {
		return nil, err
	}
	card, err := cl.GetCard(cardID, trello.Arguments{"list": "true"})
	if err != nil {
		return nil, fmt.Errorf("get card: %w", err)
	}
	return card, nil
}

func FindListByName(boardID, name string) (*trello.List, error) {
	cl, err := getTrelloClient()
	if err != nil {
		return nil, err
	}
	board, err := cl.GetBoard(boardID, trello.Defaults())
	if err != nil {
		return nil, fmt.Errorf("get board: %w", err)
	}
	lists, err := board.GetLists(trello.Defaults())
	if err != nil {
		return nil, fmt.Errorf("get lists: %w", err)
	}
	for _, l := range lists {
		if strings.EqualFold(l.Name, name) {
			return l, nil
		}
	}
	return nil, nil
}

func CreateList(boardID, name, pos string) (*trello.List, error) {
	if pos == "" {
		pos = "bottom"
	}
	cl, err := getTrelloClient()
	if err != nil {
		return nil, err
	}
	board, err := cl.GetBoard(boardID, trello.Defaults())
	if err != nil {
		return nil, fmt.Errorf("get board: %w", err)
	}
	l, err := board.CreateList(name, trello.Arguments{"pos": pos})
	if err != nil {
		return nil, fmt.Errorf("create list: %w", err)
	}
	return l, nil
}

func MoveCardToList(cardID, targetListID, pos string) error {
	if pos == "" {
		pos = "bottom"
	}
	cl, err := getTrelloClient()
	if err != nil {
		return err
	}
	card, err := cl.GetCard(cardID, trello.Arguments{})
	if err != nil {
		return fmt.Errorf("get card: %w", err)
	}
	if err := card.Update(trello.Arguments{"idList": targetListID, "pos": pos}); err != nil {
		return fmt.Errorf("move card: %w", err)
	}
	return nil
}

type DescriptionAction struct {
	ID   string    `json:"id"`
	Date time.Time `json:"date"`
	Data struct {
		Old  struct {
			Desc string `json:"desc"`
		} `json:"old"`
		Card struct {
			Desc string `json:"desc"`
		} `json:"card"`
	} `json:"data"`
	MemberCreator struct {
		FullName string `json:"fullName"`
	} `json:"memberCreator"`
}

// UpdateCardDescription sends the description as a form-encoded request body
// instead of a URL query parameter, avoiding URL length limits for long descriptions.
func UpdateCardDescription(cardID, desc string) error {
	trelloApiKey, err := config.GetTrelloApiKey()
	if err != nil {
		return fmt.Errorf("get api key: %w", err)
	}
	trelloApiToken, err := config.GetTrelloApiToken()
	if err != nil {
		return fmt.Errorf("get api token: %w", err)
	}

	apiURL := fmt.Sprintf("https://api.trello.com/1/cards/%s", cardID)

	form := url.Values{}
	form.Set("desc", desc)
	form.Set("key", trelloApiKey)
	form.Set("token", trelloApiToken)

	req, err := http.NewRequest("PUT", apiURL, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("update card: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read response body: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("trello API error %d: %s", resp.StatusCode, truncate(string(body), 100))
	}

	return nil
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

func GetDescriptionHistory(cardID string) ([]DescriptionAction, error) {
	cl, err := getTrelloClient()
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("cards/%s/actions", cardID)
	var actions []DescriptionAction
	err = cl.Get(path, Arguments{"filter": "updateCard:desc"}, &actions)
	if err != nil {
		return nil, fmt.Errorf("get description history: %w", err)
	}
	return actions, nil
}

func ArchiveCard(cardID string) error {
	cl, err := getTrelloClient()
	if err != nil {
		return err
	}
	card, err := cl.GetCard(cardID, trello.Arguments{})
	if err != nil {
		return fmt.Errorf("get card: %w", err)
	}
	if err := card.Update(trello.Arguments{"closed": "true"}); err != nil {
		return fmt.Errorf("archive card: %w", err)
	}
	return nil
}
