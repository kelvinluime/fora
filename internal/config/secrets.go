package config

func GetTrelloApiKey() (string, error) {
	return getConfig("default.trello_api_key")
}

func GetTrelloApiToken() (string, error) {
	return getConfig("default.trello_api_token")
}
