package domain

// Taxpayer is what Hacienda says about a registered taxpayer.
type Taxpayer struct {
	ID     string
	Name   string
	IDType IDType

	Regime    string
	Status    string
	TaxOffice string
	// Delinquent is "moroso" and NonFiler is "omiso". Each is nil when the
	// source says neither SI nor NO.
	Delinquent, NonFiler *bool

	Activities []Activity
	Source     Source
}

// Activity is an economic activity of a taxpayer.
type Activity struct {
	Code        string
	Description string
	// Active and Primary, the main one, are nil when the source's code for them
	// isn't a known one.
	Active, Primary *bool
}
