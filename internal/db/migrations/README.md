Schema migrations, applied in order by `ledgerlens migrate` (goose, embedded in
the binary). Create one with `goose -dir internal/db/migrations create <name> sql`;
never edit one that has shipped. Releases must stay backward compatible with
the previous schema (expand, then contract in a later release), because a
rollback runs the old binary against the new schema.
