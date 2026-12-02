package mailer

import (
	"regexp"
	"strings"
	"testing"
)

func TestHTML2Text(t *testing.T) {
	tests := []struct {
		name    string
		html    string
		want    []string
		notWant []string
	}{
		{
			name: "strips tags",
			html: "<p>Hello <strong>World</strong></p>",
			want: []string{"Hello World"},
		},
		{
			name: "preserves links",
			html: `<a href="https://example.com">Click here</a>`,
			want: []string{"Click here", "https://example.com"},
		},
		{
			// mj-button around a template value compiles to an anchor whose
			// label sits on its own line; the URL must survive and stay on
			// the label's line.
			name: "keeps the link of a multi-line anchor",
			html: "<a href=\"https://example.com/go\" target=\"_blank\">\n    Open your dashboard\n  </a>",
			want: []string{"Open your dashboard (https://example.com/go)"},
		},
		{
			name: "line breaks for block elements",
			html: "<p>First</p><p>Second</p>",
			want: []string{"First", "Second"},
		},
		{
			name: "strips style and script",
			html: `<style>.foo{color:red}</style><script>alert(1)</script><p>Visible</p>`,
			want: []string{"Visible"},
		},
		{
			name: "decodes entities",
			html: "<p>A &amp; B &lt; C</p>",
			want: []string{"A & B < C"},
		},
		{
			name: "collapses whitespace",
			html: "<p>  too   much   space  </p>",
			want: []string{"too much space"},
		},
		{
			// <title> and <meta> are inbox chrome, not body copy: leaking the
			// title made every text part open with the heading twice.
			name:    "drops the document head",
			html:    `<html><head><title>Hourly API limit reached</title><meta charset="utf-8"></head><body><p>Body copy</p></body></html>`,
			want:    []string{"Body copy"},
			notWant: []string{"Hourly API limit reached"},
		},
		{
			// MJML compiles <mj-preview> to a display:none preheader div at
			// the top of <body>; it belongs to the inbox list, not the text
			// part, where it read as a stray duplicate first paragraph.
			name:    "drops the hidden MJML preheader",
			html:    `<body><div style="display:none;font-size:1px;color:#ffffff;max-height:0px;overflow:hidden;">nightly-sync is getting 429s</div><h1>Hourly API limit reached</h1></body>`,
			want:    []string{"Hourly API limit reached"},
			notWant: []string{"nightly-sync is getting 429s"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := htmlToText(tt.html)
			for _, w := range tt.want {
				if !strings.Contains(got, w) {
					t.Errorf("htmlToText() = %q, want substring %q", got, w)
				}
			}
			for _, w := range tt.notWant {
				if strings.Contains(got, w) {
					t.Errorf("htmlToText() = %q, must not contain %q", got, w)
				}
			}
		})
	}
}

var (
	reTestHead      = regexp.MustCompile(`(?is)<head[^>]*>.*?</head>`)
	reTestPreheader = regexp.MustCompile(`(?is)<div[^>]*display:none[^>]*>(.*?)</div>`)
)

// Every compiled template (not only the two fixtures above) must feed the
// text part nothing from its <head> and nothing from its MJML preheader. Run
// over the raw compiled files so no per-template fixture data is needed: the
// unexpanded {{actions}} in the preheader are as good a canary as any.
func TestHTMLToTextIgnoresHeadAndPreheaderInEveryTemplate(t *testing.T) {
	entries, err := templateFS.ReadDir("templates/compiled")
	if err != nil {
		t.Fatalf("read compiled templates: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("no compiled templates embedded")
	}
	for _, e := range entries {
		raw, err := templateFS.ReadFile("templates/compiled/" + e.Name())
		if err != nil {
			t.Fatalf("read %s: %v", e.Name(), err)
		}
		src := string(raw)
		head := reTestHead.FindString(src)
		if head == "" {
			t.Errorf("%s: no <head> found; the fixture assumption changed", e.Name())
		} else if got := htmlToText(head); got != "" {
			t.Errorf("%s: <head> contributes %q to the text part; want nothing", e.Name(), got)
		}
		m := reTestPreheader.FindStringSubmatch(src)
		if m == nil {
			t.Errorf("%s: no display:none preheader; MJML output changed shape, re-check htmlToText", e.Name())
			continue
		}
		preheader := strings.TrimSpace(collapseWhitespace(m[1]))
		if preheader == "" {
			continue
		}
		if got := collapseWhitespace(htmlToText(src)); strings.Contains(got, preheader) {
			t.Errorf("%s: preheader %q leaked into the text part", e.Name(), preheader)
		}
	}
}

// collapseWhitespace folds runs of whitespace to one space (lifted test helper).
func collapseWhitespace(s string) string { return strings.Join(strings.Fields(s), " ") }
