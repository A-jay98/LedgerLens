package statement_test

import (
	"testing"

	"github.com/a-jay98/ledgerlens/internal/statement"
)

type fake struct {
	id    string
	score float64
}

func (f fake) ID() string                                          { return f.id }
func (fake) Version() int                                          { return 1 }
func (f fake) Detect(statement.Document) float64                   { return f.score }
func (fake) Parse(statement.Document) (statement.Statement, error) { return statement.Statement{}, nil }

func TestRegistryBest(t *testing.T) {
	r := statement.NewRegistry(fake{"a", 0.3}, fake{"b", 0.9}, fake{"c", 0.9})
	p, s := r.Best(statement.Document{})
	if p == nil || p.ID() != "b" || s != 0.9 {
		t.Fatalf("Best = %v, %v; want b (first of the ties), 0.9", p, s)
	}
	if p, s := statement.NewRegistry(fake{"a", 0.49}).Best(statement.Document{}); p != nil || s != 0.49 {
		t.Fatalf("below threshold: %v, %v", p, s)
	}
	if p, _ := statement.NewRegistry().Best(statement.Document{}); p != nil {
		t.Fatal("empty registry must report unknown layout")
	}
	if _, ok := r.ByID("c"); !ok {
		t.Fatal("ByID")
	}
}
