package app

import (
	"context"
	"fmt"
	"io"

	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/config"
	"github.com/a-jay98/ledgerlens/internal/db"
	"github.com/a-jay98/ledgerlens/internal/settings"
)

// ListSettings prints every stored setting override (never a secret's value).
// It is the break-glass view for an operator who can't sign in.
func ListSettings(ctx context.Context, cfg config.Config, out io.Writer) error {
	store, closeFn, err := openSettings(ctx, cfg)
	if err != nil {
		return err
	}
	defer closeFn()
	n := 0
	for _, v := range store.List() {
		if !v.IsSet {
			continue
		}
		n++
		if v.Secret {
			_, _ = fmt.Fprintf(out, "%s = (secret)\n", v.Key)
		} else {
			_, _ = fmt.Fprintf(out, "%s = %v\n", v.Key, v.Value)
		}
	}
	if n == 0 {
		_, _ = fmt.Fprintln(out, "no settings are changed from their defaults")
	}
	return nil
}

// ResetSetting restores a setting's default straight in the database, so a
// bad value can be undone when nobody can sign in to the admin panel. A
// running server picks the change up immediately (LISTEN/NOTIFY). It is
// audited as a change by no user.
func ResetSetting(ctx context.Context, cfg config.Config, key string, out io.Writer) error {
	store, closeFn, err := openSettings(ctx, cfg)
	if err != nil {
		return err
	}
	defer closeFn()
	if _, ok := settings.Lookup(key); !ok {
		return fmt.Errorf("unknown setting %q (see `ledgerlens settings list`)", key)
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		ch, err := store.ResetTx(ctx, tx, key)
		if err != nil {
			return err
		}
		var before any
		if !ch.Secret {
			before = ch.Before
		}
		return audit.Record(ctx, tx, "setting.reset", audit.Target{Type: "setting", ID: key}, before, map[string]string{"via": "cli"})
	})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "%s restored to its default\n", key)
	return err
}

func openSettings(ctx context.Context, cfg config.Config) (*settings.Store, func(), error) {
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, nil, err
	}
	store, err := settings.NewStore(pool, cfg.SecretKey)
	if err != nil {
		pool.Close()
		return nil, nil, err
	}
	if err := store.Load(ctx); err != nil {
		pool.Close()
		return nil, nil, err
	}
	return store, pool.Close, nil
}
