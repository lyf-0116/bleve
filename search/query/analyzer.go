package query

import "github.com/blevesearch/bleve/v2/mapping"

type searchAnalyzerMapping interface {
	SearchAnalyzerNameForPath(path string) string
}

func analyzerNameForSearch(m mapping.IndexMapping, field string) string {
	if sam, ok := m.(searchAnalyzerMapping); ok {
		return sam.SearchAnalyzerNameForPath(field)
	}
	return m.AnalyzerNameForPath(field)
}
