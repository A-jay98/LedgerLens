package categorise

import "github.com/a-jay98/ledgerlens/internal/settings"

// Settings that steer what waits in Review. Editable in Admin → General.
var (
	ConfidentAt = settings.Define(settings.Def[int]{
		Key:         "categorise.confident_at",
		Default:     80,
		Validate:    settings.Between(1, 100),
		Description: "Percent. An LLM suggestion at or above this becomes the category; below it the transaction waits in Review as unsure.",
	})
	AskPerson = settings.Define(settings.Def[bool]{
		Key:         "categorise.ask_person",
		Default:     false,
		Description: "Put transactions on a joint account in Review when only the primary holder could be assumed. Off by default: it would flag everything.",
	})
	AutoAccept = settings.Define(settings.Def[bool]{
		Key:         "categorise.auto_accept",
		Default:     true,
		Description: "File confident LLM suggestions without asking. They show under Review → Filed for you, where one tap keeps or corrects them.",
	})
	AutoAcceptAt = settings.Define(settings.Def[int]{
		Key:         "categorise.auto_accept_at",
		Default:     90,
		Validate:    settings.Between(1, 100),
		Description: "Percent. A suggestion needs at least this (and the confident level above) to be filed without asking. A model's own confidence runs high, so keep it strict.",
	})
	AutoAcceptMaxCents = settings.Define(settings.Def[int]{
		Key:         "categorise.auto_accept_max_cents",
		Default:     30000,
		Validate:    settings.Between(0, 100_000_000),
		Description: "Cents. A charge above this is always asked about, even when the suggestion is confident. 0 means no limit.",
	})
)
