package categorise

import "github.com/a-jay98/ledgerlens/internal/settings"

// Settings that steer what waits in Review. Editable in Admin → Settings.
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
		Default:     false,
		Description: "Skip Review for confident LLM suggestions: they are applied without asking.",
	})
)
