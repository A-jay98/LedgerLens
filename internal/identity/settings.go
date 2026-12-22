package identity

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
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

// GuardSetting refuses a change to the sign-in group settings that would lock
// the caller out: auth.admins_group must stay a group the caller's own
// sign-in presented. raw is the JSON the setting would hold; nil means
// "restore the default". Other keys pass. auth.users_group needs no guard,
// since admins may sign in whatever it says and can always correct it.
func GuardSetting(ctx context.Context, key string, raw json.RawMessage) error {
	if key != AdminsGroup.Key() {
		return nil
	}
	p, err := requireAdmin(ctx)
	if err != nil {
		return err
	}
	next := AdminsGroup.Default()
	if raw != nil {
		if err := json.Unmarshal(raw, &next); err != nil {
			return nil // the setting's own validation reports the bad value
		}
	}
	switch {
	case len(p.Groups) == 0:
		return &ValidationError{Field: "value", Msg: "sign out and back in first, so your groups are known and this change can be checked against them"}
	case !slices.Contains(p.Groups, next):
		return &ValidationError{Field: "value", Msg: fmt.Sprintf("you are not in the group %q, so you would lose admin access; admins can only switch to a group they belong to", next)}
	}
	return nil
}
