package mailer

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"time"

	"github.com/developer-friendly/serversnag/internal/notify"
)

//go:embed templates/compiled/*.html
var templateFS embed.FS

type templateName string

const (
	tplConfirm templateName = "confirm"
	tplAlert   templateName = "alert"
	tplGoodbye templateName = "goodbye"
)

var allTemplates = []templateName{tplConfirm, tplAlert, tplGoodbye}

// envelope is what every template sees; Content is the per-template data.
type envelope struct {
	LegalName      string
	PostalAddress  string
	SiteURL        string
	PrivacyURL     string
	ManageURL      string
	UnsubscribeURL string
	Year           int
	Content        any
}

type confirmData struct{ ConfirmURL string }

type alertData struct {
	Title      string
	Specs      string
	Command    string
	ConsoleURL string
}

type goodbyeData struct{}

func envelopeFor(cfg Config, manageURL, unsubscribeURL string, content any) envelope {
	return envelope{
		LegalName:      cfg.LegalName,
		PostalAddress:  cfg.PostalAddress,
		SiteURL:        cfg.SiteURL,
		PrivacyURL:     cfg.SiteURL + "/privacy/",
		ManageURL:      manageURL,
		UnsubscribeURL: unsubscribeURL,
		Year:           time.Now().UTC().Year(),
		Content:        content,
	}
}

func alertDataFor(a notify.Alert) alertData {
	return alertData{
		Title:      notify.Title(a),
		Specs:      notify.SpecsLine(a),
		Command:    notify.Command(a),
		ConsoleURL: notify.ConsoleURL(a),
	}
}

func parseTemplates() (map[templateName]*template.Template, error) {
	out := make(map[templateName]*template.Template, len(allTemplates))
	for _, n := range allTemplates {
		t, err := template.ParseFS(templateFS, "templates/compiled/"+string(n)+".html")
		if err != nil {
			return nil, fmt.Errorf("parse template %s: %w", n, err)
		}
		out[n] = t
	}
	return out, nil
}

func (m *Mailer) render(n templateName, env envelope) (string, error) {
	t, ok := m.templates[n]
	if !ok {
		return "", fmt.Errorf("unknown template %s", n)
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, env); err != nil {
		return "", fmt.Errorf("render %s: %w", n, err)
	}
	return buf.String(), nil
}
