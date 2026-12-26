package hacienda

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"

	"github.com/arielcr/costa-rica-mcp/internal/domain"
	"github.com/arielcr/costa-rica-mcp/internal/upstream"
)

type taxpayerRecord struct {
	Name   string `json:"nombre"`
	IDType string `json:"tipoIdentificacion"`
	Regime struct {
		Description string `json:"descripcion"`
	} `json:"regimen"`
	Situation struct {
		Delinquent string `json:"moroso"`
		NonFiler   string `json:"omiso"`
		Status     string `json:"estado"`
		TaxOffice  string `json:"administracionTributaria"`
	} `json:"situacion"`
	Activities []activityRecord `json:"actividades"`
}

type activityRecord struct {
	State       string `json:"estado"` // A is active
	Kind        string `json:"tipo"`   // P is the main one
	Code        string `json:"codigo"`
	Description string `json:"descripcion"`
}

func (r *taxpayerRecord) UnmarshalJSON(b []byte) error {
	type plain taxpayerRecord // without this method
	return decodeRecord(b, (*plain)(r))
}

// Taxpayer returns what Hacienda has on the ID number, which holds only digits.
func (c *Client) Taxpayer(ctx context.Context, number string) (domain.Taxpayer, error) {
	var r taxpayerRecord
	err := c.upstream.GetJSON(ctx, "taxpayer", "/fe/ae", url.Values{"identificacion": {number}}, &r)
	if err != nil {
		return domain.Taxpayer{}, c.taxpayerError(ctx, err)
	}
	// Without these, an empty value would read as a fact about the taxpayer.
	if r.Name == "" || r.IDType == "" || r.Situation.Status == "" || r.Activities == nil {
		return domain.Taxpayer{}, c.incomplete(ctx, "taxpayer")
	}

	activities := make([]domain.Activity, len(r.Activities))
	for i, a := range r.Activities {
		if a.Code == "" || a.State == "" || a.Kind == "" {
			return domain.Taxpayer{}, c.incomplete(ctx, "taxpayer")
		}
		activities[i] = domain.Activity{
			Code:        a.Code,
			Description: a.Description,
			Active:      flag(a.State, "A", "I"),
			Primary:     flag(a.Kind, "P", "S"),
		}
	}
	return domain.Taxpayer{
		ID:         number,
		Name:       r.Name,
		IDType:     domain.IDTypeOf(r.IDType),
		Regime:     r.Regime.Description,
		Status:     r.Situation.Status,
		TaxOffice:  r.Situation.TaxOffice,
		Delinquent: flag(r.Situation.Delinquent, "SI", "NO"),
		NonFiler:   flag(r.Situation.NonFiler, "SI", "NO"),
		Activities: activities,
		Source:     source("Taxpayer registration, tax status and economic activities"),
	}, nil
}

// taxpayerError reads a 404 with Hacienda's own body as no such taxpayer. Any
// other 404, such as a gateway's after a changed path, is a failure, so that it
// never reads as "not registered".
func (c *Client) taxpayerError(ctx context.Context, err error) error {
	var status *upstream.StatusError
	if !errors.As(err, &status) {
		return err
	}
	var body struct {
		Error string `json:"error"`
	}
	if status.Code == http.StatusNotFound && json.Unmarshal(status.Body, &body) == nil && body.Error == "Not found" {
		return notFound("Hacienda has no taxpayer with that ID. That doesn't mean that the ID or the person " +
			"doesn't exist. Check the number against the document")
	}
	return c.statusFailure(ctx, "taxpayer", status)
}

// flag reads one of the two codes of a yes or no. Any other is unknown, which
// isn't the same as no.
func flag(code, yes, no string) *bool {
	switch code {
	case yes:
		return new(true)
	case no:
		return new(false)
	}
	return nil
}
