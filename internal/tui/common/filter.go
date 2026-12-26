package common

import (
	"strings"

	"github.com/charmbracelet/bubbles/list"
)

// SubstringFilter matches items whose FilterValue contains the filter term
// as a literal, case-insensitive substring, preserving the original item
// order (like list.UnsortedFilter) rather than sorting by match quality.
//
// bubbles' default and "unsorted" filters both use sahilm/fuzzy, which
// matches a query's letters anywhere in the target text as long as they
// appear in order — e.g. "widget" fuzzy-matches any title that happens to
// contain a w, then later an i, a d, a g, an e, and a t, in order, however
// far apart. With DefaultFilter that noise sinks
// to the bottom via its relevance sort and goes mostly unnoticed; once a
// screen switches to UnsortedFilter to preserve board order, those same
// weak matches surface anywhere in the list and look unrelated to what was
// typed. A literal substring match is what a typed filter query actually
// means to a user.
func SubstringFilter(term string, targets []string) []list.Rank {
	term = strings.ToLower(term)
	var ranks []list.Rank
	for i, target := range targets {
		if strings.Contains(strings.ToLower(target), term) {
			ranks = append(ranks, list.Rank{Index: i})
		}
	}
	return ranks
}
