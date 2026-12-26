package model

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

type parityVector struct {
	X        []float64 `json:"x"`
	Expected float64   `json:"expected"`
}

type parityHead struct {
	Name    string         `json:"name"`
	Dim     int            `json:"dim"`
	Vectors []parityVector `json:"vectors"`
}

func TestLoadDefaultParityWithJS(t *testing.T) {
	ensemble, err := LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault() failed: %v", err)
	}

	fixturePath := filepath.Join("..", "..", "testdata", "forest_parity.json")
	raw, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatalf("read parity fixture: %v", err)
	}

	var heads []parityHead
	if err := json.Unmarshal(raw, &heads); err != nil {
		t.Fatalf("unmarshal parity fixture: %v", err)
	}
	if len(heads) != 10 {
		t.Fatalf("expected 10 heads, got %d", len(heads))
	}

	byName := map[string]*Forest{
		"page":      ensemble.Page,
		"title":     ensemble.Title,
		"author":    ensemble.Author,
		"date":      ensemble.Date,
		"root":      ensemble.Root,
		"semantic":  ensemble.Semantic,
		"structure": ensemble.Structure,
		"complete":  ensemble.Complete,
		"passage":   ensemble.Passage,
		"intent":    ensemble.Intent,
	}

	const tol = 1e-12
	for _, head := range heads {
		forest := byName[head.Name]
		if forest == nil {
			t.Fatalf("missing forest %q", head.Name)
		}
		for i, vec := range head.Vectors {
			got := forest.Predict(vec.X)
			if diff := math.Abs(got - vec.Expected); diff > tol {
				t.Errorf("%s[%d]: got %.15g, want %.15g (diff %.3e)", head.Name, i, got, vec.Expected, diff)
			}
		}
	}
}

func TestParseInvalidWeights(t *testing.T) {
	tests := []struct {
		name string
		data []byte
	}{
		{"empty", nil},
		{"truncated", []byte{0, 0, 0, 0, 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Parse(tt.data); err == nil {
				t.Errorf("Parse(%s) expected error, got nil", tt.name)
			}
		})
	}
}
