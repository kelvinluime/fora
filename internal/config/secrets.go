package config

import "os"

func GetTrelloApiKey() (string, error) {
	if key := os.Getenv("TRELLO_API_KEY"); key != "" {
		return key, nil
	}
	return getConfig("default.trello_api_key")
}

func GetTrelloApiToken() (string, error) {
	if token := os.Getenv("TRELLO_API_TOKEN"); token != "" {
		return token, nil
	}
	return getConfig("default.trello_api_token")
}
