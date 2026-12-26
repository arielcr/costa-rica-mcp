package tools

import (
	"encoding/json"
	"errors"
)

// Amount is the amount of an item of a batch, which is a string.
//
// The schema lets a number through too, so that it fails its own item with a
// message of this server. The SDK's would fail the whole call, and would show
// the number as rewritten, such as 85 for 85.000, which a model could then send.
//
// A null leaves it empty. Tag its field omitempty, so that a missing one is left
// empty too instead of failing the whole call.
type Amount struct {
	text   string
	number bool // it was sent as one, and its value is not kept
}

// UnmarshalJSON keeps the text of a string, without judging it, and only the
// fact that a number was one.
func (a *Amount) UnmarshalJSON(data []byte) error {
	*a = Amount{}
	// The decoder only passes valid JSON, so the first byte tells its type.
	switch c := data[0]; {
	case c == 'n': // null
		return nil
	case c == '"':
		return json.Unmarshal(data, &a.text)
	case c == '-' || c >= '0' && c <= '9':
		a.number = true
		return nil
	}
	return errors.New("an amount is a string")
}
