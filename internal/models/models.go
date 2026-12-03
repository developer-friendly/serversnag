// Package models holds the types shared across packages, so storage adapters
// never import their consumers.
package models

import (
	"errors"
	"time"
)

// Watch is one (server type, location) pair of a provider that a destination
// wants; location "*" means every location of the type. A watch written
// without a provider is Hetzner's.
type Watch struct {
	ServerType string `json:"server_type"`
	Location   string `json:"location"`
	Provider   string `json:"provider"`
}

// Subscription is a destination with its watches, as the manage API sees it.
type Subscription struct {
	ID      int64
	Channel string
	Target  string
	Secret  string // webhook signing secret; never leaves the server
	Status  string
	Watches []Watch
}

// LocationStats summarizes 30 days of availability for one type in one location.
type LocationStats struct {
	Location            string  `json:"location"`
	TimesOrderable      int     `json:"times_orderable"`
	MedianWindowMinutes float64 `json:"median_window_minutes"`
}

// Delivery records one attempt to alert one destination about one event.
type Delivery struct {
	DestinationID int64
	EventID       int64
	Channel       string
	Status        string
	ErrorCode     string
	DetectedAt    time.Time
	SentAt        time.Time
}

// ErrNotFound means the row, token or link does not exist (or expired).
var ErrNotFound = errors.New("not found")
