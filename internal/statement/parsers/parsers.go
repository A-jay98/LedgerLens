// Package parsers lists the statement parsers the app ships. Each parser
// task adds one line to All.
package parsers

import (
	"github.com/a-jay98/ledgerlens/internal/statement"
	"github.com/a-jay98/ledgerlens/internal/statement/amexca"
	"github.com/a-jay98/ledgerlens/internal/statement/ofx"
)

// All returns the registered parsers, most specific first.
func All() []statement.Parser {
	return []statement.Parser{amexca.New(), ofx.Parser{}}
}
