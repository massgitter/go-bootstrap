package domain

import "time"

type Item struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Description string     `json:"description,omitempty"`
	SKU         string     `json:"sku"`
	Price       float64    `json:"price"`
	Currency    string     `json:"currency"`
	Status      ItemStatus `json:"status"`

	Version       int `json:"version"`
	SchemaVersion int `json:"schemaVersion"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (i Item) Clone() Item {
	return i
}
