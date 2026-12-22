package admin

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/identity"
)

// Telemetry limits for the days parameter.
const (
	DefaultTelemetryDays = 14
	MaxTelemetryDays     = 90
)

// TelemetryDay is one calendar day (in the server's time zone).
type TelemetryDay struct {
	Day          time.Time // midnight, server zone
	Requests     int
	ServerErrors int
	P50Ms, P95Ms int
	LLMCalls     int
}

// TelemetryParser counts the household's imports by parser. ParserID is ""
// for imports no parser claimed.
type TelemetryParser struct {
	ParserID                              string
	Imports, Committed, Held, Failed, OCR int
}

// TelemetryCoverage is how the household's transactions got their category.
type TelemetryCoverage struct {
	Transactions, ByRule, ByStatement, ByLLM, ByUser, Uncategorised int
}

// Telemetry is everything the telemetry screen shows. It is computed from
// this server's own tables; nothing is sent anywhere.
type Telemetry struct {
	Days     []TelemetryDay // oldest first, one per day including quiet ones
	Parsers  []TelemetryParser
	Coverage TelemetryCoverage
}

// zoneName is an IANA name Postgres understands for loc. Go reports the
// process zone as "Local"; it is resolved through TZ, else UTC.
func zoneName(loc *time.Location) string {
	n := loc.String()
	if n == "Local" || n == "" {
		n = os.Getenv("TZ")
	}
	if _, err := time.LoadLocation(n); err != nil || n == "" {
		return "UTC"
	}
	return n
}

// Telemetry reports the last `days` days (default 14, at most 90) of request,
// import and categorisation activity. Parsers and coverage are those of the
// admin's own household; an admin with no household yet sees them empty.
func (s *Service) Telemetry(ctx context.Context, days int) (Telemetry, error) {
	if _, err := identity.RequireAdmin(ctx); err != nil {
		return Telemetry{}, err
	}
	switch {
	case days <= 0:
		days = DefaultTelemetryDays
	case days > MaxTelemetryDays:
		days = MaxTelemetryDays
	}
	zone := zoneName(s.now().Location())
	loc, _ := time.LoadLocation(zone)
	now := s.now().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	first := today.AddDate(0, 0, -(days - 1))

	reqs, err := s.q.TelemetryRequestDays(ctx, dbq.TelemetryRequestDaysParams{Tz: zone, Since: first})
	if err != nil {
		return Telemetry{}, err
	}
	llms, err := s.q.TelemetryLlmDays(ctx, dbq.TelemetryLlmDaysParams{Tz: zone, Since: first})
	if err != nil {
		return Telemetry{}, err
	}
	out := Telemetry{Days: make([]TelemetryDay, days)}
	idx := map[string]int{}
	for i := range out.Days {
		d := first.AddDate(0, 0, i)
		out.Days[i].Day = d
		idx[d.Format(time.DateOnly)] = i
	}
	for _, r := range reqs {
		if i, ok := idx[r.Day.Time.Format(time.DateOnly)]; ok {
			d := &out.Days[i]
			d.Requests, d.ServerErrors, d.P50Ms, d.P95Ms = int(r.Requests), int(r.ServerErrors), int(r.P50Ms), int(r.P95Ms)
		}
	}
	for _, r := range llms {
		if i, ok := idx[r.Day.Time.Format(time.DateOnly)]; ok {
			out.Days[i].LLMCalls = int(r.Calls)
		}
	}

	hh, err := identity.HouseholdID(ctx)
	if errors.Is(err, identity.ErrNoHousehold) {
		return out, nil
	}
	if err != nil {
		return Telemetry{}, err
	}
	ps, err := s.q.TelemetryParsers(ctx, hh)
	if err != nil {
		return Telemetry{}, err
	}
	for _, p := range ps {
		out.Parsers = append(out.Parsers, TelemetryParser{
			ParserID: p.ParserID, Imports: int(p.Imports), Committed: int(p.Committed),
			Held: int(p.Held), Failed: int(p.Failed), OCR: int(p.Ocr),
		})
	}
	c, err := s.q.TelemetryCoverage(ctx, hh)
	if err != nil {
		return Telemetry{}, err
	}
	out.Coverage = TelemetryCoverage{
		Transactions: int(c.Transactions), ByRule: int(c.ByRule), ByStatement: int(c.ByStatement),
		ByLLM: int(c.ByLlm), ByUser: int(c.ByUser), Uncategorised: int(c.Uncategorised),
	}
	return out, nil
}
