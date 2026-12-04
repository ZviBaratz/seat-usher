package tenants

import (
	"encoding/json"
	"fmt"
)

// Document is the pool table as the JSON document a caller hands seat-usher.
//
// Every entry is the text the table holds, unsplit: one tenant's seats are one text of names with
// blanks between them, exactly as the shell's table writes them. The document is split here, by the
// one rule, so that no caller has to know it.
type Document struct {
	// Pools, Spill and Overflow map a tenant to its entry in each of the table's three lists.
	Pools    map[string]string `json:"pools"`
	Spill    map[string]string `json:"spill"`
	Overflow map[string]string `json:"overflow"`
	// Routes are `owner-pattern=tenant` entries, and PathRoutes `absolute-prefix=tenant` entries.
	Routes     []string `json:"routes"`
	PathRoutes []string `json:"path_routes"`
	// Default is the tenant of a directory no route matches, or empty for none.
	Default string `json:"default"`
	// Buckets are groups of seats that share one upstream limit, each one text of names.
	Buckets []string `json:"buckets"`
	// FlatPool is the pool of a machine with no table. Each element is one seat.
	FlatPool []string `json:"flat_pool"`
	// Rates is the gate's rate table, keyed "<model>:<effort>".
	Rates map[string]string `json:"rates"`
	// Resolution is the tenant a caller has already resolved for the directory, with its own
	// resolver, or nil for a caller that leaves the resolving to seat-usher. A caller that shares
	// its resolver with other tools hands the answer over whole, a refusal included, so that the
	// pick says what those tools say.
	Resolution *CallerResolution `json:"resolution"`
}

// CallerResolution is a resolver's answer as a caller hands it over in the pool table.
type CallerResolution struct {
	// Tenant is the tenant, or empty when the resolver chose none.
	Tenant string `json:"tenant"`
	// State is the resolver's state, such as `matched`, `default`, `none`, `bad-table` or
	// `git-error`, and Why its reason.
	State string `json:"state"`
	Why   string `json:"why"`
}

// CallerResolved is the resolution the caller handed over, and whether it handed one over.
func (d Document) CallerResolved() (Resolution, bool) {
	if d.Resolution == nil {
		return Resolution{}, false
	}
	return Resolution{Tenant: d.Resolution.Tenant, State: d.Resolution.State, Why: d.Resolution.Why}, true
}

// ParseDocument reads a pool table from its JSON text. A key the document does not know is
// ignored, so that an older seat-usher reads a newer caller's table.
func ParseDocument(text []byte) (Document, error) {
	var document Document
	if err := json.Unmarshal(text, &document); err != nil {
		return Document{}, fmt.Errorf("the pool table is not the JSON document seat-usher reads: %w", err)
	}
	return document, nil
}

// Table is the document's entries, each split into the seats it names.
func (d Document) Table() Table {
	table := Table{
		Pools:    splitEntries(d.Pools),
		Spill:    splitEntries(d.Spill),
		Overflow: splitEntries(d.Overflow),
		FlatPool: d.FlatPool,
	}
	for _, group := range d.Buckets {
		table.Buckets = append(table.Buckets, SplitEntry(group))
	}
	return table
}

// splitEntries splits every entry of one of the table's lists. A tenant whose entry names no seat
// keeps its key: an empty pool is a refusal of its own, and not "no entry".
func splitEntries(entries map[string]string) map[string][]string {
	split := make(map[string][]string, len(entries))
	for tenant, entry := range entries {
		split[tenant] = SplitEntry(entry)
	}
	return split
}
