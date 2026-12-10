// Package bot runs the Telegram bot: the /start handshake that binds a chat
// to a pending subscription, and /stop.
package bot

import (
	"context"
	"errors"
	"html"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"github.com/developer-friendly/serversnag/internal/logger"
	"github.com/developer-friendly/serversnag/internal/models"
	"github.com/developer-friendly/serversnag/internal/notify/telegram"
	"github.com/developer-friendly/serversnag/internal/provider"
	"github.com/developer-friendly/serversnag/internal/token"
)

const (
	pollTimeoutSec = 50
	errorBackoff   = 5 * time.Second
)

var pollErrors = promauto.NewCounter(prometheus.CounterOpts{
	Name: "serversnag_telegram_poll_errors_total",
	Help: "Failed Telegram getUpdates calls.",
})

// BotStore binds and unbinds Telegram chats.
type BotStore interface {
	// ActivateTelegram binds chatID to the pending destination with this
	// verify token hash and returns the surviving destination ID (an existing
	// one for the same chat absorbs the watches). models.ErrNotFound when the
	// token is unknown or expired. watched lists the providers that
	// destination watches.
	ActivateTelegram(ctx context.Context, verifyHash string, chatID int64, now time.Time) (id int64, watched []provider.ID, err error)
	DeleteByTelegramChat(ctx context.Context, chatID int64) (int, error)
}

// Bot long-polls Telegram for commands.
type Bot struct {
	api      *telegram.API
	store    BotStore
	adapters map[provider.ID]provider.Adapter
	tok      *token.Deriver
	siteURL  string
	log      *logger.Logger
}

// NewBot builds the bot. adapters are the enabled providers: the reply to
// /start names the ones the chat watches.
func NewBot(api *telegram.API, store BotStore, adapters map[provider.ID]provider.Adapter, tok *token.Deriver, siteURL string, log *logger.Logger) *Bot {
	return &Bot{api: api, store: store, adapters: adapters, tok: tok, siteURL: strings.TrimRight(siteURL, "/"), log: log}
}

// Run polls until ctx ends.
func (b *Bot) Run(ctx context.Context) error {
	var offset int64
	for ctx.Err() == nil {
		updates, err := b.api.GetUpdates(ctx, offset, pollTimeoutSec)
		if err != nil {
			if ctx.Err() == nil { // a shutdown is not a poll failure
				pollErrors.Inc()
				b.log.Warn().Err(err).Msg("telegram getUpdates")
				select {
				case <-ctx.Done():
				case <-time.After(errorBackoff):
				}
			}
			continue
		}
		for _, u := range updates {
			offset = u.UpdateID + 1
			b.handle(ctx, u)
		}
	}
	return nil
}

func (b *Bot) handle(ctx context.Context, u telegram.Update) {
	fields := strings.Fields(u.Text)
	if len(fields) == 0 || u.ChatID == 0 {
		return
	}
	cmd := fields[0]
	if at := strings.IndexByte(cmd, '@'); at > 0 {
		cmd = cmd[:at] // "/start@ServerSnagBot" in groups
	}
	switch cmd {
	case "/start":
		if len(fields) < 2 {
			b.reply(ctx, u.ChatID, "Pick the server types you want at "+b.siteURL+"/ and choose Telegram.", nil)
			return
		}
		b.start(ctx, u.ChatID, fields[1])
	case "/stop":
		n, err := b.store.DeleteByTelegramChat(ctx, u.ChatID)
		switch {
		case err != nil:
			b.log.Error().Err(err).Msg("delete telegram chat destinations")
			b.reply(ctx, u.ChatID, "Something went wrong on our side. Try /stop again in a minute.", nil)
		case n > 0:
			b.reply(ctx, u.ChatID, "Done. Alerts for this chat are off.", nil)
		default:
			b.reply(ctx, u.ChatID, "This chat has no alerts.", nil)
		}
	default:
	}
}

func (b *Bot) start(ctx context.Context, chatID int64, verify string) {
	id, watched, err := b.store.ActivateTelegram(ctx, token.HashVerify(verify), chatID, time.Now())
	switch {
	case errors.Is(err, models.ErrNotFound):
		b.reply(ctx, chatID, "That link has expired. Start again at "+b.siteURL+"/", nil)
	case err != nil:
		b.log.Error().Err(err).Msg("activate telegram destination")
		b.reply(ctx, chatID, "Something went wrong on our side. Open the link again in a minute.", nil)
	default:
		manage := b.siteURL + "/manage/#t=" + b.tok.Token(token.PurposeManage, id)
		s := provider.SetupFor(b.adapters, watched)
		b.reply(ctx, chatID, "You're set. I'll message you here"+s.Within+" when "+s.Who+" reports one of your "+s.Noun+" orderable.",
			[]telegram.Button{{Text: "Manage alerts", URL: manage}})
	}
}

func (b *Bot) reply(ctx context.Context, chatID int64, text string, buttons []telegram.Button) {
	if err := b.api.SendMessage(ctx, strconv.FormatInt(chatID, 10), html.EscapeString(text), buttons); err != nil {
		b.log.Warn().Err(err).Msg("telegram reply")
	}
}
