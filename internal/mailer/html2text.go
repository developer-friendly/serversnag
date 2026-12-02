package mailer

import (
	"html"
	"regexp"
	"strings"
)

var (
	// reHead drops <title>, <meta> and the MSO conditional blocks: inbox
	// chrome that has no place in the text part (the title used to open
	// every text part as a duplicate heading).
	reHead = regexp.MustCompile(`(?is)<head[^>]*>.*?</head>`)
	// rePreheader drops the display:none div MJML emits for <mj-preview>.
	// It is the inbox-list preview line, not body copy. Non-greedy is safe:
	// the MJML preheader never nests another div.
	rePreheader = regexp.MustCompile(`(?is)<div[^>]*style="[^"]*display:\s*none[^"]*"[^>]*>.*?</div>`)
	reStyle     = regexp.MustCompile(`(?is)<style[^>]*>.*?</style>`)
	reScript    = regexp.MustCompile(`(?is)<script[^>]*>.*?</script>`)
	reLink      = regexp.MustCompile(`(?is)<a\s[^>]*href="([^"]*)"[^>]*>(.*?)</a>`)
	reBlock     = regexp.MustCompile(`(?i)</(p|div|h[1-6]|tr|li|br\s*/?)>`)
	reBR        = regexp.MustCompile(`(?i)<br\s*/?>`)
	reTag       = regexp.MustCompile(`<[^>]+>`)
	reSpaces    = regexp.MustCompile(`[ \t]+`)
	reNewlines  = regexp.MustCompile(`\n{3,}`)
)

// htmlToText converts HTML to plain text for the MIME text/plain part.
func htmlToText(h string) string {
	h = reHead.ReplaceAllString(h, "")
	h = rePreheader.ReplaceAllString(h, "")
	h = reStyle.ReplaceAllString(h, "")
	h = reScript.ReplaceAllString(h, "")
	// reLink spans lines: MJML lays a templated button label out on a line
	// of its own, and an anchor the pattern misses loses its URL.
	h = reLink.ReplaceAllStringFunc(h, func(a string) string {
		m := reLink.FindStringSubmatch(a)
		return strings.TrimSpace(m[2]) + " (" + m[1] + ")"
	})
	h = reBlock.ReplaceAllString(h, "\n")
	h = reBR.ReplaceAllString(h, "\n")
	h = reTag.ReplaceAllString(h, "")
	h = html.UnescapeString(h)

	lines := strings.Split(h, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSpace(reSpaces.ReplaceAllString(line, " "))
	}
	h = strings.Join(lines, "\n")
	h = reNewlines.ReplaceAllString(h, "\n\n")

	return strings.TrimSpace(h)
}
