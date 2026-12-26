// Package emi provides helpers for fetching and opening .eml email attachments
// from Trello cards.
package emi

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	trelloapi "github.com/kelvinluime/fora/internal/api/trello"
)

// OpenEmlMsg is sent after OpenCardEmlInBrowser finishes.
type OpenEmlMsg struct{ Err error }

// OpenCardEmlInBrowser fetches the first .eml attachment on a card, extracts
// its HTML body (with inline CID images inlined as data: URIs), writes it to a
// temp file, and opens it in the system default browser.
func OpenCardEmlInBrowser(cardID string) tea.Cmd {
	return func() tea.Msg {
		attachments, err := trelloapi.GetCardAttachments(cardID)
		if err != nil {
			return OpenEmlMsg{Err: err}
		}

		for _, att := range attachments {
			if !strings.HasSuffix(strings.ToLower(att.Name), ".eml") {
				continue
			}
			data, err := trelloapi.DownloadAttachment(att.URL)
			if err != nil {
				return OpenEmlMsg{Err: fmt.Errorf("download: %w", err)}
			}

			htmlBody, err := extractHTMLFromEml(data)
			if err != nil {
				return OpenEmlMsg{Err: fmt.Errorf("extract html: %w", err)}
			}

			f, err := os.CreateTemp("", "fora-*.html")
			if err != nil {
				return OpenEmlMsg{Err: fmt.Errorf("temp file: %w", err)}
			}
			if _, err := f.WriteString(htmlBody); err != nil {
				f.Close()
				return OpenEmlMsg{Err: fmt.Errorf("write: %w", err)}
			}
			f.Close()

			if err := exec.Command("open", f.Name()).Run(); err != nil {
				return OpenEmlMsg{Err: fmt.Errorf("open: %w", err)}
			}
			return OpenEmlMsg{}
		}

		return OpenEmlMsg{Err: fmt.Errorf("no .eml attachment found")}
	}
}

// emlParts holds the extracted HTML and a map of Content-ID → data URI.
type emlParts struct {
	html   string
	cidMap map[string]string // cid (without <>) → "data:mime/type;base64,..."
}

// extractHTMLFromEml parses an .eml file, collects inline images, and returns
// an HTML string with cid: references replaced by data: URIs.
func extractHTMLFromEml(data []byte) (string, error) {
	msg, err := mail.ReadMessage(bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("parse eml: %w", err)
	}

	contentType := msg.Header.Get("Content-Type")
	mediaType, params, _ := mime.ParseMediaType(contentType)

	if strings.HasPrefix(mediaType, "text/html") {
		raw, err := io.ReadAll(decodeTransfer(msg.Header, msg.Body))
		if err != nil {
			return "", err
		}
		return string(raw), nil
	}

	if !strings.HasPrefix(mediaType, "multipart/") {
		return "", fmt.Errorf("no HTML part found")
	}

	parts := &emlParts{cidMap: make(map[string]string)}
	collectParts(msg.Body, params["boundary"], parts)

	if parts.html == "" {
		return "", fmt.Errorf("no HTML part found")
	}

	return inlineCIDImages(parts.html, parts.cidMap), nil
}

// collectParts recursively walks the MIME tree, collecting the HTML body and
// all inline image parts (Content-ID attachments).
func collectParts(r io.Reader, boundary string, out *emlParts) {
	mr := multipart.NewReader(r, boundary)
	for {
		part, err := mr.NextPart()
		if err != nil {
			break
		}
		ct := part.Header.Get("Content-Type")
		mediaType, params, _ := mime.ParseMediaType(ct)

		switch {
		case strings.HasPrefix(mediaType, "multipart/"):
			collectParts(part, params["boundary"], out)

		case strings.HasPrefix(mediaType, "text/html") && out.html == "":
			raw, err := io.ReadAll(decodeTransfer(part.Header, part))
			if err == nil {
				out.html = string(raw)
			}

		default:
			cid := strings.TrimSpace(part.Header.Get("Content-Id"))
			if cid == "" {
				cid = strings.TrimSpace(part.Header.Get("Content-ID"))
			}
			if cid == "" {
				break
			}
			cid = strings.TrimFunc(cid, func(r rune) bool {
				return r == '<' || r == '>' || unicode.IsSpace(r)
			})
			raw, err := io.ReadAll(decodeTransfer(part.Header, part))
			if err != nil || len(raw) == 0 {
				break
			}
			mimeBase := mediaType
			if idx := strings.Index(mimeBase, ";"); idx >= 0 {
				mimeBase = mimeBase[:idx]
			}
			out.cidMap[cid] = "data:" + mimeBase + ";base64," + base64.StdEncoding.EncodeToString(raw)
		}
	}
}

// inlineCIDImages replaces src="cid:XXX" with the corresponding data: URI.
func inlineCIDImages(html string, cidMap map[string]string) string {
	if len(cidMap) == 0 {
		return html
	}
	reCID := regexp.MustCompile(`(?i)src=["']cid:([^"']+)["']`)
	return reCID.ReplaceAllStringFunc(html, func(match string) string {
		sub := reCID.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		if dataURI, ok := cidMap[strings.TrimSpace(sub[1])]; ok {
			quote := `"`
			if strings.HasPrefix(match, "src='") {
				quote = "'"
			}
			return "src=" + quote + dataURI + quote
		}
		return match
	})
}

// textprotoHeader is satisfied by both mail.Header and textproto.MIMEHeader.
type textprotoHeader interface {
	Get(key string) string
}

// decodeTransfer wraps r according to Content-Transfer-Encoding.
func decodeTransfer(header textprotoHeader, r io.Reader) io.Reader {
	switch strings.ToLower(strings.TrimSpace(header.Get("Content-Transfer-Encoding"))) {
	case "quoted-printable":
		return quotedprintable.NewReader(r)
	case "base64":
		return base64.NewDecoder(base64.StdEncoding, newBase64StripReader(r))
	}
	return r
}

// newBase64StripReader strips line breaks that RFC 2045 allows but Go's
// base64 decoder rejects.
func newBase64StripReader(r io.Reader) io.Reader {
	pr, pw := io.Pipe()
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				stripped := bytes.ReplaceAll(buf[:n], []byte("\r\n"), nil)
				stripped = bytes.ReplaceAll(stripped, []byte("\n"), nil)
				stripped = bytes.ReplaceAll(stripped, []byte("\r"), nil)
				if _, werr := pw.Write(stripped); werr != nil {
					pw.CloseWithError(werr)
					return
				}
			}
			if err == io.EOF {
				pw.Close()
				return
			}
			if err != nil {
				pw.CloseWithError(err)
				return
			}
		}
	}()
	return pr
}
