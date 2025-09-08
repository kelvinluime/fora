package cache

import (
	"github.com/kelvinluime/focora/internal/api/trello"
	"github.com/kelvinluime/focora/internal/db"
)

func GetCachedCards() ([]trello.Card, error) {
	rows, err := db.Query("SELECT id, name, list_name, list_id FROM cards")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var cards []trello.Card
	for rows.Next() {
		var card trello.Card
		var listName string
		var listID string
		err := rows.Scan(&card.ID, &card.Name, &listName, &listID)
		if err != nil {
			return nil, err
		}
		card.List = &trello.List{
			ID:   listID,
			Name: listName,
		}
		cards = append(cards, card)
	}

	return cards, nil
}
