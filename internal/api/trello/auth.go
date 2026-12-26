package trello

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// authTransport adds the user's credentials to each request as a header, and
// only when the request goes to Trello over HTTPS. Keeping them out of the URL
// matters because Go's HTTP errors quote it, and the app shows those errors on
// screen. Checking each request (rather than setting the header up front) also
// covers redirects and attachment links that point somewhere else.
type authTransport struct{ key, token string }

func (t authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if isTrelloURL(req.URL) {
		req = req.Clone(req.Context())
		req.Header.Set("Authorization", fmt.Sprintf(`OAuth oauth_consumer_key="%s", oauth_token="%s"`, t.key, t.token))
	}
	return http.DefaultTransport.RoundTrip(req)
}

func isTrelloURL(u *url.URL) bool {
	host := strings.ToLower(u.Hostname())
	return u.Scheme == "https" && (host == "trello.com" || host == "api.trello.com")
}

func newAuthClient(key, token string) *http.Client {
	return &http.Client{Transport: authTransport{key: key, token: token}}
}
