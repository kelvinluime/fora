package trello

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

const (
	fakeKey   = "fake-api-key"
	fakeToken = "fake-api-token"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// withFakeNetwork sets fake credentials and routes all HTTP traffic through rt.
func withFakeNetwork(t *testing.T, rt roundTripFunc) {
	t.Helper()
	t.Setenv("TRELLO_API_KEY", fakeKey)
	t.Setenv("TRELLO_API_TOKEN", fakeToken)
	orig := http.DefaultTransport
	http.DefaultTransport = rt
	t.Cleanup(func() { http.DefaultTransport = orig })
}

func response(r *http.Request, status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    r,
	}
}

func hasCredentials(s string) bool {
	return strings.Contains(s, fakeKey) || strings.Contains(s, fakeToken)
}

// Go's HTTP errors quote the full request URL, and the app shows errors on
// screen, so credentials must never be part of a URL.
func TestNetworkErrorsDoNotExposeCredentials(t *testing.T) {
	calls := map[string]func() error{
		"GetMyBoards":           func() error { _, err := GetMyBoards(); return err },
		"GetBoard":              func() error { _, err := GetBoard("b"); return err },
		"GetCard":               func() error { _, err := GetCard("c"); return err },
		"AddCard":               func() error { _, err := AddCard("b", "l", "t", 0, false); return err },
		"GetCardAttachments":    func() error { _, err := GetCardAttachments("c"); return err },
		"GetDescriptionHistory": func() error { _, err := GetDescriptionHistory("c"); return err },
		"UpdateCardDescription": func() error { return UpdateCardDescription("c", "d") },
		"UpdateCardName":        func() error { return UpdateCardName("c", "n") },
		"StarBoard":             func() error { return StarBoard("b") },
		"UnstarBoard":           func() error { return UnstarBoard("b") },
		"DownloadAttachment": func() error {
			_, err := DownloadAttachment("https://trello.com/1/cards/c/attachments/a/download/x.eml")
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			withFakeNetwork(t, func(r *http.Request) (*http.Response, error) {
				return nil, errors.New("network down")
			})
			err := call()
			if err == nil {
				t.Fatal("expected a network error")
			}
			if hasCredentials(err.Error()) {
				t.Fatalf("error exposes credentials: %v", err)
			}
		})
	}
}

func TestUnstarBoardSignsRequestsWithoutExposingCredentials(t *testing.T) {
	var methods []string
	withFakeNetwork(t, func(r *http.Request) (*http.Response, error) {
		methods = append(methods, r.Method)
		if hasCredentials(r.URL.String()) {
			t.Errorf("%s URL contains credentials", r.Method)
		}
		if auth := r.Header.Get("Authorization"); !strings.Contains(auth, fakeKey) || !strings.Contains(auth, fakeToken) {
			t.Errorf("%s request is not signed", r.Method)
		}
		if r.Method == http.MethodGet {
			return response(r, 200, `[{"id":"star1","idBoard":"b"}]`), nil
		}
		return nil, errors.New("network down")
	})

	err := UnstarBoard("b")
	if err == nil || hasCredentials(err.Error()) {
		t.Fatalf("expected a delete error without credentials, got %v", err)
	}
	if got := strings.Join(methods, " "); got != "GET DELETE" {
		t.Fatalf("requests = %q, want GET DELETE", got)
	}
}

// Attachment URLs can be set by anyone with access to the card.
func TestDownloadAttachmentOnlySendsCredentialsToTrello(t *testing.T) {
	tests := []struct {
		url    string
		signed bool
	}{
		{"https://trello.com/1/cards/c/attachments/a/download/x.eml", true},
		{"https://api.trello.com/1/cards/c/attachments/a/download/x.eml", true},
		{"http://trello.com/x.eml", false},
		{"https://example.com/x.eml", false},
		{"https://trello.com.example.com/x.eml", false},
		{"https://eviltrello.com/x.eml", false},
		{"https://trello.com@example.com/x.eml", false},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			var signed bool
			withFakeNetwork(t, func(r *http.Request) (*http.Response, error) {
				signed = hasCredentials(r.Header.Get("Authorization"))
				return response(r, 200, "data"), nil
			})
			data, err := DownloadAttachment(tt.url)
			if err != nil || string(data) != "data" {
				t.Fatalf("DownloadAttachment = %q, %v", data, err)
			}
			if signed != tt.signed {
				t.Fatalf("credentials sent = %v, want %v", signed, tt.signed)
			}
		})
	}
}

func TestDownloadAttachmentDropsCredentialsOnRedirect(t *testing.T) {
	var redirected bool
	withFakeNetwork(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "trello.com" {
			resp := response(r, 302, "")
			resp.Header.Set("Location", "https://storage.example.com/x.eml")
			return resp, nil
		}
		redirected = true
		if hasCredentials(r.Header.Get("Authorization")) || hasCredentials(r.URL.String()) {
			t.Error("credentials forwarded to redirect target")
		}
		return response(r, 200, "data"), nil
	})
	if _, err := DownloadAttachment("https://trello.com/x.eml"); err != nil {
		t.Fatal(err)
	}
	if !redirected {
		t.Fatal("redirect was not followed")
	}
}
