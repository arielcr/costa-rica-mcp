package domain

import (
	"encoding/json"
	"time"
)

// The names of the institutions that are sources.
const (
	Hacienda = "Ministerio de Hacienda"
	BCCR     = "Banco Central de Costa Rica"
)

// Source says where a result comes from. Every successful result has one.
type Source struct {
	Name      string `json:"name"`      // the institution
	Reference string `json:"reference"` // what the data is
	URL       string `json:"url"`       // public documentation, never with a token

	// AsOf is the date the data refers to, or nil if the source states none.
	// AsOfNote then says so: the gap is never filled with today's date.
	AsOf     *Date  `json:"as_of"`
	AsOfNote string `json:"as_of_note,omitempty"`

	// RetrievedAt is when the data was fetched or, for embedded data, last
	// checked.
	RetrievedAt time.Time `json:"retrieved_at"`
}

// MarshalJSON writes RetrievedAt to the second, with the Costa Rica offset,
// whatever zone it holds.
func (s Source) MarshalJSON() ([]byte, error) {
	type plain Source // without this method
	s.RetrievedAt = s.RetrievedAt.In(Location()).Truncate(time.Second)
	return json.Marshal(plain(s))
}
