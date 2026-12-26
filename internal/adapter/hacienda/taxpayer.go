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
		return domain.Taxpayer{}, taxpayerError(err)
	}
	// Without these, an empty value would read as a fact about the taxpayer.
	if r.Name == "" || r.Situation.Status == "" || r.Activities == nil {
		return domain.Taxpayer{}, incomplete()
	}

	activities := make([]domain.Activity, len(r.Activities))
	for i, a := range r.Activities {
		if a.Code == "" || a.State == "" || a.Kind == "" {
			return domain.Taxpayer{}, incomplete()
		}
		activities[i] = domain.Activity{
			Code:        a.Code,
			Description: a.Description,
			Active:      a.State == "A",
			Primary:     a.Kind == "P",
		}
	}
	return domain.Taxpayer{
		ID:         number,
		Name:       r.Name,
		IDType:     domain.IDTypeOf(r.IDType),
		Regime:     r.Regime.Description,
		Status:     r.Situation.Status,
		TaxOffice:  r.Situation.TaxOffice,
		Delinquent: yesNo(r.Situation.Delinquent),
		NonFiler:   yesNo(r.Situation.NonFiler),
		Activities: activities,
		Source:     source("Taxpayer registration, tax status and economic activities"),
	}, nil
}

// taxpayerError reads a 404 with Hacienda's own body as no such taxpayer. Any
// other 404, such as a gateway's after a changed path, is a failure, so that it
// never reads as "not registered".
func taxpayerError(err error) error {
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
	return statusFailure(status)
}

// yesNo reads SI and NO. Anything else is unknown, which isn't the same as no.
func yesNo(s string) *bool {
	switch s {
	case "SI":
		return new(true)
	case "NO":
		return new(false)
	}
	return nil
}
