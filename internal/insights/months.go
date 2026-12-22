package insights

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// MonthInfo is one month with data and whether the statements reach its end.
type MonthInfo struct {
	Month             string
	Complete          bool
	MissingAccountIDs []uuid.UUID
	CoveredThrough    *time.Time
}

// MonthList is every month with data, oldest first, and the one to show first.
type MonthList struct {
	Months  []MonthInfo
	Default string // empty when there is no data
}

// Months lists the months with data and their completeness.
func (s *Service) Months(ctx context.Context) (MonthList, error) {
	hh, err := s.householdAndPerson(ctx, nil)
	if err != nil {
		return MonthList{}, err
	}
	sn, err := s.load(ctx, hh, nil)
	if err != nil {
		return MonthList{}, err
	}
	res := MonthList{Months: make([]MonthInfo, 0, len(sn.months))}
	for _, d := range sn.months {
		complete, missing, through, _ := sn.status(d.m)
		res.Months = append(res.Months, MonthInfo{Month: d.m.String(), Complete: complete, MissingAccountIDs: missing, CoveredThrough: through})
	}
	if m, ok := sn.defaultMonth(); ok {
		res.Default = m.String()
	}
	return res, nil
}

// pickMonth returns the requested month, else the default, else the current one.
func (s *Service) pickMonth(sn *snapshot, requested *string) (ym, error) {
	if requested != nil {
		return parseMonth(*requested)
	}
	if m, ok := sn.defaultMonth(); ok {
		return m, nil
	}
	return monthOf(s.now().In(time.Local)), nil
}
