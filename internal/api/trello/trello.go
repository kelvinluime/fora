// internal/api/trello/client.go
package trello

import (
	"encoding/json"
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

	// Given a key and token, the library puts them in every request URL, so
	// leave them empty and let the HTTP client sign requests instead.
	client := trello.NewClient("", "")
	client.Client = newAuthClient(trelloApiKey, trelloApiToken)
	return client, nil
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

func GetCards(boardId string) ([]*trello.Card, []*trello.List, error) {
	board, err := GetBoard(boardId)
	if err != nil {
		return nil, nil, err
	}

	cards, err := board.GetCards()
	if err != nil {
		return nil, nil, err
	}

	lists, err := board.GetLists(trello.Defaults())
	if err != nil {
		return nil, nil, err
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

	return cards, lists, nil
}

// AddCard creates a card in listId. When hasPos is true, pos is passed
// through as the card's Trello position, placing it exactly there instead
// of wherever the API defaults new cards to.
//
// This posts directly to the documented POST /1/cards endpoint (idList +
// pos) rather than going through adlio/trello's List.AddCard, which posts
// to the undocumented /1/lists/{id}/cards path — that path was observed to
// silently ignore the requested pos and always place the card at the
// server's own default position instead.
func AddCard(boardId, listId, title string, pos float64, hasPos bool) (*trello.Card, error) {
	trelloClient, err := getTrelloClient()
	if err != nil {
		return nil, err
	}

	list, err := trelloClient.GetList(listId, trello.Arguments{})
	if err != nil {
		return nil, fmt.Errorf("failed to get list: %w", err)
	}

	args := trello.Arguments{
		"name":   title,
		"idList": list.ID,
	}
	if hasPos {
		args["pos"] = fmt.Sprintf("%f", pos)
	}

	card := trello.Card{}
	if err := trelloClient.Post("cards", args, &card); err != nil {
		return nil, fmt.Errorf("failed to add card: %w", err)
	}
	card.List = list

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
		Old struct {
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

// Attachment is re-exported so callers don't need to import adlio/trello directly.
type Attachment = trello.Attachment

// GetCardAttachments returns all attachments for a given card.
func GetCardAttachments(cardID string) ([]*trello.Attachment, error) {
	cl, err := getTrelloClient()
	if err != nil {
		return nil, err
	}
	card, err := cl.GetCard(cardID, trello.Arguments{"attachments": "true"})
	if err != nil {
		return nil, fmt.Errorf("get card: %w", err)
	}
	return card.Attachments, nil
}

// DownloadAttachment downloads the raw bytes of an attachment. Credentials are
// sent only if it is hosted on Trello, so private uploads are accessible but
// links to other sites never receive them.
func DownloadAttachment(attachmentURL string) ([]byte, error) {
	trelloApiKey, err := config.GetTrelloApiKey()
	if err != nil {
		return nil, fmt.Errorf("get api key: %w", err)
	}
	trelloApiToken, err := config.GetTrelloApiToken()
	if err != nil {
		return nil, fmt.Errorf("get api token: %w", err)
	}

	resp, err := newAuthClient(trelloApiKey, trelloApiToken).Get(attachmentURL)
	if err != nil {
		return nil, fmt.Errorf("download attachment: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("attachment download error %d for %s", resp.StatusCode, attachmentURL)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read attachment body: %w", err)
	}
	return data, nil
}

type boardStarResponse struct {
	ID      string `json:"id"`
	IDBoard string `json:"idBoard"`
}

func StarBoard(boardID string) error {
	apiKey, err := config.GetTrelloApiKey()
	if err != nil {
		return fmt.Errorf("get api key: %w", err)
	}
	apiToken, err := config.GetTrelloApiToken()
	if err != nil {
		return fmt.Errorf("get api token: %w", err)
	}

	form := url.Values{}
	form.Set("idBoard", boardID)
	form.Set("pos", "top")
	form.Set("key", apiKey)
	form.Set("token", apiToken)

	req, err := http.NewRequest("POST", "https://api.trello.com/1/members/me/boardStars", strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("star board: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("star board API error %d: %s", resp.StatusCode, truncate(string(body), 100))
	}
	return nil
}

func UnstarBoard(boardID string) error {
	apiKey, err := config.GetTrelloApiKey()
	if err != nil {
		return fmt.Errorf("get api key: %w", err)
	}
	apiToken, err := config.GetTrelloApiToken()
	if err != nil {
		return fmt.Errorf("get api token: %w", err)
	}

	client := newAuthClient(apiKey, apiToken)
	starsURL := "https://api.trello.com/1/members/me/boardStars"
	resp, err := client.Get(starsURL) //nolint:noctx
	if err != nil {
		return fmt.Errorf("get board stars: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read board stars response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("get board stars API error %d: %s", resp.StatusCode, truncate(string(body), 100))
	}

	var stars []boardStarResponse
	if err := json.Unmarshal(body, &stars); err != nil {
		return fmt.Errorf("parse board stars: %w", err)
	}

	for _, star := range stars {
		if star.IDBoard != boardID {
			continue
		}
		req, err := http.NewRequest("DELETE", starsURL+"/"+star.ID, nil)
		if err != nil {
			return fmt.Errorf("create delete request: %w", err)
		}
		delResp, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("unstar board: %w", err)
		}
		defer delResp.Body.Close()
		if delResp.StatusCode < 200 || delResp.StatusCode > 299 {
			b, _ := io.ReadAll(delResp.Body)
			return fmt.Errorf("unstar board API error %d: %s", delResp.StatusCode, truncate(string(b), 100))
		}
		return nil
	}
	return nil // already unstarred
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

func ArchiveBoard(boardID string) error {
	cl, err := getTrelloClient()
	if err != nil {
		return err
	}
	board, err := cl.GetBoard(boardID, trello.Defaults())
	if err != nil {
		return fmt.Errorf("get board: %w", err)
	}
	if err := board.Update(trello.Arguments{"closed": "true"}); err != nil {
		return fmt.Errorf("archive board: %w", err)
	}
	return nil
}

func CreateBoard(name string) (*trello.Board, error) {
	cl, err := getTrelloClient()
	if err != nil {
		return nil, err
	}
	board := trello.NewBoard(name)
	board.Prefs.Background = "blue"
	if err := cl.CreateBoard(&board, trello.Arguments{"defaultLists": "false"}); err != nil {
		return nil, fmt.Errorf("create board: %w", err)
	}
	for _, listName := range []string{"To Do", "Doing", "Done", "Notes"} {
		if _, err := CreateList(board.ID, listName, "bottom"); err != nil {
			return nil, fmt.Errorf("create list %q: %w", listName, err)
		}
	}
	// Re-fetch with organization info so the workspace subtitle renders correctly.
	full, err := GetBoard(board.ID)
	if err != nil {
		return &board, nil
	}
	return full, nil
}

func UpdateCardName(cardID, name string) error {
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
	form.Set("name", name)
	form.Set("key", trelloApiKey)
	form.Set("token", trelloApiToken)

	req, err := http.NewRequest("PUT", apiURL, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("update card name: %w", err)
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

// RestoreCard un-archives a card, returning it to whichever list it still
// references (Trello keeps a closed card's idList). If that list is no
// longer open (e.g. it was archived too since), falls back to the board's
// first open list instead, matching Trello's own restore behavior.
func RestoreCard(cardID string) error {
	cl, err := getTrelloClient()
	if err != nil {
		return err
	}
	card, err := cl.GetCard(cardID, trello.Arguments{})
	if err != nil {
		return fmt.Errorf("get card: %w", err)
	}

	args := trello.Arguments{"closed": "false"}
	if card.IDBoard != "" {
		if board, err := cl.GetBoard(card.IDBoard, trello.Arguments{}); err == nil {
			if lists, err := board.GetLists(trello.Defaults()); err == nil && len(lists) > 0 {
				stillOpen := false
				for _, l := range lists {
					if l.ID == card.IDList {
						stillOpen = true
						break
					}
				}
				if !stillOpen {
					args["idList"] = lists[0].ID
				}
			}
		}
		// Best-effort: if the board/list lookup fails, still restore the
		// card to wherever it already points rather than failing outright.
	}

	if err := card.Update(args); err != nil {
		return fmt.Errorf("restore card: %w", err)
	}
	return nil
}

// GetArchivedCards returns the board's archived (closed) cards, with their
// original list resolved for display. Lists are fetched with filter=all so a
// card whose own list was also archived still resolves a name.
func GetArchivedCards(boardId string) ([]*trello.Card, error) {
	board, err := GetBoard(boardId)
	if err != nil {
		return nil, err
	}

	cards, err := board.GetCards(trello.Arguments{"filter": "closed"})
	if err != nil {
		return nil, err
	}

	lists, err := board.GetLists(trello.Arguments{"filter": "all"})
	if err != nil {
		return nil, err
	}

	for _, card := range cards {
		for _, list := range lists {
			if card.IDList == list.ID {
				card.List = list
				break
			}
		}
	}

	return cards, nil
}
