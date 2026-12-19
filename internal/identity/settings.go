package identity

import (
	"strings"

	"github.com/a-jay98/ledgerlens/internal/settings"
)

// Auth settings, editable in the admin panel.
var (
	UsersGroup = settings.Define(settings.Def[string]{
		Key:         "auth.users_group",
		Default:     "ledgerlens_users",
		Description: "Pocket ID group whose members may sign in.",
		Validate:    nonEmpty,
	})
	AdminsGroup = settings.Define(settings.Def[string]{
		Key:         "auth.admins_group",
		Default:     "ledgerlens_admins",
		Description: "Pocket ID group whose members are admins (they may also sign in).",
		Validate:    nonEmpty,
	})
	SessionDays = settings.Define(settings.Def[int]{
		Key:         "auth.session_days",
		Default:     30,
		Validate:    settings.Between(1, 365),
		Description: "Days a session lasts after its last use.",
	})
	SessionMaxDays = settings.Define(settings.Def[int]{
		Key:         "auth.session_max_days",
		Default:     90,
		Validate:    settings.Between(1, 730),
		Description: "Days after sign-in at which a session ends however active it is, so group changes at the identity provider take effect.",
	})
	AdminRecheckHours = settings.Define(settings.Def[int]{
		Key:         "auth.admin_recheck_hours",
		Default:     12,
		Validate:    settings.Between(1, 168),
		Description: "Hours after which an admin session must re-confirm the admins group with the identity provider.",
	})
	RetentionExpiredAuthDays = settings.Define(settings.Def[int]{
		Key:         "retention.expired_auth_days",
		Default:     30,
		Validate:    settings.Between(1, 3650),
		Description: "Days to keep expired or revoked sessions.",
	})
)

func nonEmpty(s string) error {
	if strings.TrimSpace(s) == "" {
		return &ValidationError{Field: "value", Msg: "must not be empty"}
	}
	return nil
}
