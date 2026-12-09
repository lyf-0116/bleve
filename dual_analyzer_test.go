package bleve

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/blevesearch/bleve/v2/analysis/analyzer/keyword"
	"github.com/blevesearch/bleve/v2/analysis/analyzer/standard"
	"github.com/blevesearch/bleve/v2/mapping"
	"github.com/blevesearch/bleve/v2/search/query"
)

func dualAnalyzerMapping(indexAnalyzer, searchAnalyzer, fallbackAnalyzer string) *mapping.IndexMappingImpl {
	field := mapping.NewTextFieldMapping()
	field.Analyzer = fallbackAnalyzer
	field.IndexAnalyzer = indexAnalyzer
	field.SearchAnalyzer = searchAnalyzer

	im := NewIndexMapping()
	im.DefaultMapping.AddFieldMappingsAt("name", field)
	return im
}

func matchCount(t *testing.T, idx Index, field, text string) uint64 {
	t.Helper()

	q := query.NewMatchQuery(text)
	q.SetField(field)
	res, err := idx.Search(NewSearchRequest(q))
	if err != nil {
		t.Fatal(err)
	}
	return res.Total
}

func TestDualAnalyzerChainsSurviveReopen(t *testing.T) {
	tests := []struct {
		name             string
		indexAnalyzer    string
		searchAnalyzer   string
		fallbackAnalyzer string
		doc              string
		query            string
	}{
		{
			name:             "standard index and search",
			indexAnalyzer:    standard.Name,
			searchAnalyzer:   standard.Name,
			fallbackAnalyzer: keyword.Name,
			doc:              "new york",
			query:            "new",
		},
		{
			name:             "keyword index and search",
			indexAnalyzer:    keyword.Name,
			searchAnalyzer:   keyword.Name,
			fallbackAnalyzer: standard.Name,
			doc:              "new york",
			query:            "new york",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			indexPath := createTmpIndexPath(t)
			defer cleanupTmpIndexPath(t, indexPath)

			im := dualAnalyzerMapping(test.indexAnalyzer, test.searchAnalyzer, test.fallbackAnalyzer)
			idx, err := New(indexPath, im)
			if err != nil {
				t.Fatal(err)
			}
			if err = idx.Index("1", map[string]interface{}{"name": test.doc}); err != nil {
				t.Fatal(err)
			}

			if got := matchCount(t, idx, "name", test.query); got != 1 {
				t.Fatalf("before reopen: expected 1 match, got %d", got)
			}
			if err = idx.Close(); err != nil {
				t.Fatal(err)
			}

			idx, err = Open(indexPath)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if cerr := idx.Close(); cerr != nil {
					t.Fatal(cerr)
				}
			}()

			reopened := idx.Mapping().(*mapping.IndexMappingImpl)
			field := reopened.FieldMappingForPath("name")
			if field.IndexAnalyzer != test.indexAnalyzer {
				t.Fatalf("index analyzer not persisted: expected %q, got %q",
					test.indexAnalyzer, field.IndexAnalyzer)
			}
			if field.SearchAnalyzer != test.searchAnalyzer {
				t.Fatalf("search analyzer not persisted: expected %q, got %q",
					test.searchAnalyzer, field.SearchAnalyzer)
			}
			if got := matchCount(t, idx, "name", test.query); got != 1 {
				t.Fatalf("after reopen: expected 1 match, got %d", got)
			}
		})
	}
}

func TestDualAnalyzerChainsCanBeConfiguredIndependently(t *testing.T) {
	t.Run("index-only analyzer uses index chain", func(t *testing.T) {
		indexPath := createTmpIndexPath(t)
		defer cleanupTmpIndexPath(t, indexPath)

		im := dualAnalyzerMapping(keyword.Name, "", standard.Name)
		idx, err := New(indexPath, im)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if cerr := idx.Close(); cerr != nil {
				t.Fatal(cerr)
			}
		}()

		if err = idx.Index("1", map[string]interface{}{"name": "new york"}); err != nil {
			t.Fatal(err)
		}

		term := query.NewTermQuery("new york")
		term.SetField("name")
		res, err := idx.Search(NewSearchRequest(term))
		if err != nil {
			t.Fatal(err)
		}
		if res.Total != 1 {
			t.Fatalf("expected index chain to store the whole term, got %d matches", res.Total)
		}
	})

	t.Run("search-only analyzer uses search chain", func(t *testing.T) {
		indexPath := createTmpIndexPath(t)
		defer cleanupTmpIndexPath(t, indexPath)

		im := dualAnalyzerMapping("", keyword.Name, standard.Name)
		idx, err := New(indexPath, im)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if cerr := idx.Close(); cerr != nil {
				t.Fatal(cerr)
			}
		}()

		if err = idx.Index("1", map[string]interface{}{"name": "new york"}); err != nil {
			t.Fatal(err)
		}

		if got := matchCount(t, idx, "name", "new york"); got != 0 {
			t.Fatalf("expected search chain to analyze the whole query, got %d matches", got)
		}
	})
}

func TestLegacyAnalyzerMappingStillUsesOneChain(t *testing.T) {
	im := NewIndexMapping()
	field := mapping.NewTextFieldMapping()
	field.Analyzer = keyword.Name
	im.DefaultMapping.AddFieldMappingsAt("name", field)

	serialized, err := json.Marshal(im)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(serialized), "index_analyzer") ||
		strings.Contains(string(serialized), "search_analyzer") {
		t.Fatalf("legacy mapping serialization changed: %s", serialized)
	}
	if !strings.Contains(string(serialized), `"analyzer":"keyword"`) {
		t.Fatalf("legacy analyzer serialization changed: %s", serialized)
	}

	indexPath := createTmpIndexPath(t)
	defer cleanupTmpIndexPath(t, indexPath)

	idx, err := New(indexPath, im)
	if err != nil {
		t.Fatal(err)
	}
	if err = idx.Index("1", map[string]interface{}{"name": "new york"}); err != nil {
		t.Fatal(err)
	}
	if got := matchCount(t, idx, "name", "new york"); got != 1 {
		t.Fatalf("expected legacy analyzer to match, got %d", got)
	}
	if err = idx.Close(); err != nil {
		t.Fatal(err)
	}

	idx, err = Open(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := idx.Close(); cerr != nil {
			t.Fatal(cerr)
		}
	}()

	reopened := idx.Mapping().(*mapping.IndexMappingImpl)
	reopenedField := reopened.FieldMappingForPath("name")
	if reopenedField.Analyzer != keyword.Name ||
		reopenedField.IndexAnalyzer != "" || reopenedField.SearchAnalyzer != "" {
		t.Fatalf("legacy analyzer changed after reopen: %+v", reopenedField)
	}
	if got := matchCount(t, idx, "name", "new york"); got != 1 {
		t.Fatalf("expected legacy analyzer to match after reopen, got %d", got)
	}
}

func TestDualAnalyzerTypoFailsValidation(t *testing.T) {
	for _, tc := range []struct {
		name           string
		indexAnalyzer  string
		searchAnalyzer string
	}{
		{name: "bad index analyzer", indexAnalyzer: "not_registered"},
		{name: "bad search analyzer", searchAnalyzer: "not_registered"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			im := dualAnalyzerMapping(tc.indexAnalyzer, tc.searchAnalyzer, standard.Name)
			if err := im.Validate(); err == nil {
				t.Fatal("expected invalid analyzer name to fail validation")
			}
		})
	}
}

func TestDualAnalyzerDocumentDefaults(t *testing.T) {
	im := NewIndexMapping()
	im.DefaultMapping.DefaultIndexAnalyzer = keyword.Name
	im.DefaultMapping.DefaultSearchAnalyzer = standard.Name
	im.DefaultMapping.AddFieldMappingsAt("name", mapping.NewTextFieldMapping())

	if got := im.IndexAnalyzerNameForPath("name"); got != keyword.Name {
		t.Fatalf("expected index default %q, got %q", keyword.Name, got)
	}
	if got := im.SearchAnalyzerNameForPath("name"); got != standard.Name {
		t.Fatalf("expected search default %q, got %q", standard.Name, got)
	}

	indexPath := createTmpIndexPath(t)
	defer cleanupTmpIndexPath(t, indexPath)

	idx, err := New(indexPath, im)
	if err != nil {
		t.Fatal(err)
	}
	if err = idx.Index("1", map[string]interface{}{"name": "new york"}); err != nil {
		t.Fatal(err)
	}

	if got := matchCount(t, idx, "name", "new york"); got != 0 {
		t.Fatalf("expected search default to analyze the query, got %d matches", got)
	}
	if err = idx.Close(); err != nil {
		t.Fatal(err)
	}

	idx, err = Open(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := idx.Close(); cerr != nil {
			t.Fatal(cerr)
		}
	}()
	if got := matchCount(t, idx, "name", "new york"); got != 0 {
		t.Fatalf("expected search default to survive reopen, got %d matches", got)
	}
}
