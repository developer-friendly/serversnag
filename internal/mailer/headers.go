package mailer

import "github.com/wneessen/go-mail"

// OneClickBody is the RFC 8058 List-Unsubscribe-Post value.
const OneClickBody = "List-Unsubscribe=One-Click"

// applyHeaders sets what every message carries, plus RFC 8058 one-click
// unsubscribe when unsubscribeURL is set (alerts only).
func applyHeaders(msg *mail.Msg, unsubscribeURL string) {
	msg.SetGenHeader(mail.Header("Auto-Submitted"), "auto-generated")
	msg.SetGenHeader(mail.Header("X-Auto-Response-Suppress"), "All")
	msg.SetGenHeader(mail.Header("X-Mailer"), "ServerSnag/1")
	if unsubscribeURL != "" {
		msg.SetGenHeader(mail.Header("List-Unsubscribe"), "<"+unsubscribeURL+">")
		msg.SetGenHeader(mail.Header("List-Unsubscribe-Post"), OneClickBody)
	}
}
