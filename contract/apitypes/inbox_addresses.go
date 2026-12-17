package apitypes

import "time"

type InboxAddress struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Label     string    `json:"label"`
	Addresses []string  `json:"addresses"`
	CreatedAt time.Time `json:"created_at"`
}

type InboxAddressRequest struct {
	Name  string `json:"name"`
	Label string `json:"label,omitempty"`
}

type InboxAddresses struct {
	Addresses  []InboxAddress `json:"addresses"`
	NextCursor string         `json:"next_cursor,omitempty"`
}
