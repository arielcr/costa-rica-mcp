package tools

import (
	"encoding/json"
	"errors"
)

// Amount is an amount in the input of a tool, sent as a JSON string or number.
// It keeps the text as written, so that no float ever holds it and so that
// domain.ParseAmount can give each item of a batch its own error.
//
// A null leaves it empty, and ParseAmount rejects that. Tag its field omitempty,
// so that a missing one is left empty too instead of failing the whole call.
//
// The SDK rewrites a number that is a whole one, such as 1e3 to 1000 and -0
// to 0, before Amount sees it.
type Amount struct{ raw string }

// UnmarshalJSON keeps the text of a string or a number, without judging it, and
// nothing for a null.
func (a *Amount) UnmarshalJSON(data []byte) error {
	// The decoder only passes valid JSON, so the first byte tells its type.
	switch c := data[0]; {
	case c == 'n': // null
		a.raw = ""
		return nil
	case c == '"':
		return json.Unmarshal(data, &a.raw)
	case c == '-' || c >= '0' && c <= '9':
		a.raw = string(data)
		return nil
	}
	return errors.New("an amount is a string, a number or null")
}
