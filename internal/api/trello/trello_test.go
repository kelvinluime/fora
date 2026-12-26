package trello

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"testing"

	"github.com/adlio/trello"
)

func withMockTrello(t *testing.T, routes map[string]http.HandlerFunc, fn func()) {
	t.Helper()

	mux := http.NewServeMux()
	for p, h := range routes {
		full := path.Join("/1", p)
		mux.HandleFunc(full, h)
	}

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	cli := trello.NewClient("testKey", "testToken")
	cli.BaseURL = strings.TrimRight(srv.URL, "/") + "/1"

	SetClientForTest(cli)
	t.Cleanup(func() { SetClientForTest(nil) })

	fn()
}

func TestFindListByName_FindsExisting(t *testing.T) {
	boardID := "b123"

	routes := map[string]http.HandlerFunc{
		// GET /1/boards/{id}/lists
		path.Join("boards", boardID, "lists"): func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				t.Fatalf("expected GET, got %s", r.Method)
			}
			resp := []map[string]any{
				{"id": "list1", "name": "To Do"},
				{"id": "list2", "name": "Done"},
			}
			_ = json.NewEncoder(w).Encode(resp)
		},
		// GET /1/boards/{id}
		path.Join("boards", boardID): func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				t.Fatalf("expected GET, got %s", r.Method)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": boardID, "name": "Board"})
		},
	}

	withMockTrello(t, routes, func() {
		l, err := FindListByName(boardID, "done")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if l == nil || l.ID != "list2" {
			t.Fatalf("expected list2 (Done), got %#v", l)
		}
	})
}

func TestCreateList_CreatesAtBottom(t *testing.T) {
	boardID := "b456"
	var created bool
	var createdName, createdPos, gotBoard string

	routes := map[string]http.HandlerFunc{
		// GET /1/boards/{id}
		path.Join("boards", boardID): func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				t.Fatalf("expected GET, got %s", r.Method)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": boardID, "name": "Board"})
		},
		// POST /1/lists  (Trello create list endpoint)
		"lists": func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				t.Fatalf("expected POST, got %s", r.Method)
			}
			if err := r.ParseForm(); err != nil {
				t.Fatalf("ParseForm: %v", err)
			}
			created = true
			createdName = r.Form.Get("name")
			createdPos = r.Form.Get("pos")
			gotBoard = r.Form.Get("idBoard")

			if gotBoard != boardID {
				t.Fatalf("expected idBoard=%q, got %q", boardID, gotBoard)
			}

			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":   "newListID",
				"name": createdName,
			})
		},
	}

	withMockTrello(t, routes, func() {
		l, err := CreateList(boardID, "Done", "bottom")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !created || createdName != "Done" || createdPos != "bottom" {
			t.Fatalf("create list not called correctly: created=%v name=%q pos=%q idBoard=%q",
				created, createdName, createdPos, gotBoard)
		}
		if l == nil || l.ID != "newListID" {
			t.Fatalf("expected returned list id newListID, got %#v", l)
		}
	})
}

func TestMoveCardToList_MovesAndBottom(t *testing.T) {
	cardID := "c789"
	targetListID := "listDone"

	var updated bool
	var gotIDList, gotPos string

	// Single handler for the cards endpoint; switch on method to avoid key collisions.
	cardHandler := func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":     cardID,
				"idList": "listTodo",
				"name":   "Card",
			})
		case http.MethodPut:
			if err := r.ParseForm(); err != nil {
				t.Fatalf("ParseForm: %v", err)
			}
			updated = true
			gotIDList = r.Form.Get("idList")
			gotPos = r.Form.Get("pos")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":     cardID,
				"idList": gotIDList,
				"name":   "Card",
			})
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	}

	routes := map[string]http.HandlerFunc{
		path.Join("cards", cardID): cardHandler,
	}

	withMockTrello(t, routes, func() {
		if err := MoveCardToList(cardID, targetListID, "bottom"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !updated || gotIDList != targetListID || gotPos != "bottom" {
			t.Fatalf("expected update idList=%q pos=bottom, got idList=%q pos=%q (updated=%v)",
				targetListID, gotIDList, gotPos, updated)
		}
	})
}

// TestAddCard_PostsToDocumentedCardsEndpointWithPos guards against
// regressing to adlio/trello's List.AddCard, which posts to the
// undocumented /1/lists/{id}/cards path and was observed to silently
// ignore a requested pos — this asserts the card is created via the
// documented POST /1/cards endpoint, with idList and pos both present in
// that single request, and that the server's returned pos round-trips back
// onto the returned card.
func TestAddCard_PostsToDocumentedCardsEndpointWithPos(t *testing.T) {
	boardID := "b1"
	listID := "listDoing"

	var postedToCards bool
	var postedToListsCards bool
	var gotIDList, gotName, gotPos string

	routes := map[string]http.HandlerFunc{
		"lists/" + listID: func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				t.Fatalf("expected GET on lists/%s, got %s", listID, r.Method)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": listID, "name": "Doing"})
		},
		"cards": func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				t.Fatalf("expected POST on /cards, got %s", r.Method)
			}
			if err := r.ParseForm(); err != nil {
				t.Fatalf("ParseForm: %v", err)
			}
			postedToCards = true
			gotIDList = r.Form.Get("idList")
			gotName = r.Form.Get("name")
			gotPos = r.Form.Get("pos")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":     "newCard1",
				"idList": gotIDList,
				"name":   gotName,
				"pos":    250.0,
			})
		},
		"lists/" + listID + "/cards": func(w http.ResponseWriter, r *http.Request) {
			postedToListsCards = true
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "wrongCard"})
		},
	}

	withMockTrello(t, routes, func() {
		card, err := AddCard(boardID, listID, "New Card", 250, true)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !postedToCards {
			t.Fatal("expected a POST to the documented /cards endpoint")
		}
		if postedToListsCards {
			t.Fatal("must not use the undocumented /lists/{id}/cards endpoint — it silently ignores pos")
		}
		if gotIDList != listID {
			t.Fatalf("expected idList=%q, got %q", listID, gotIDList)
		}
		if gotName != "New Card" {
			t.Fatalf("expected name=%q, got %q", "New Card", gotName)
		}
		if gotPos != "250.000000" {
			t.Fatalf("expected pos=250.000000, got %q", gotPos)
		}
		if card.Pos != 250 {
			t.Fatalf("expected returned card.Pos=250, got %v", card.Pos)
		}
	})
}
