package tenants

import (
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// States a resolver leaves a pick in.
const (
	// StateNone means no tenant: there is no table at all, or nothing in it matched and it names
	// no default.
	StateNone = "none"
	// StateBadTable means the table itself is unusable. That is a fix in the table, not a retry.
	StateBadTable = "bad-table"
	// StateMatched means a route matched, and StateDefault that the table's default was taken.
	StateMatched = "matched"
	StateDefault = "default"
	// StateGitError means git could not be asked about the directory, so no tenant was chosen.
	StateGitError = "git-error"
)

// Characters a table may use.
const (
	seatNameCharacters     = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_.-"
	ownerPatternCharacters = seatNameCharacters + "?*"
	// spaceCharacters are what the shell's `[[:space:]]` matches.
	spaceCharacters = " \t\n\v\f\r"
	// routeSeparator separates a route's pattern from its tenant, and homePrefix starts a path
	// under the caller's home directory.
	routeSeparator = "="
	homePrefix     = "~"
)

// Why no owner route decided, by what the directory's remotes came to.
const (
	whyNotARepository = "not a git repository — no remote to route on"
	whyNoRemotes      = "git repository with no remotes — nothing to route on"
	whyNoRouteMatched = "no route matched any remote"
	// noGitMessage stands for the message of a git that failed and printed nothing.
	noGitMessage = "(no message)"
)

// Resolve says which tenant a directory belongs to: by the owner of one of its GitHub remotes,
// then by its place, then by the table's default.
//
// A table that is unusable resolves nothing, whatever the directory: a typo in one entry must not
// become "every seat". A directory git cannot be asked about resolves nothing either. Only a
// directory with no GitHub remote may be decided by its place: a remote that matched no route has
// already answered "the default tenant", and the path table must not overrule it.
func (d Document) Resolve(directory, home string, readRemotes func(directory string) Remotes) Resolution {
	if state, why := d.fault(home); state != "" {
		return Resolution{State: state, Why: why}
	}
	remotes := readRemotes(directory)
	if remotes.State == RemotesGitError {
		fault := remotes.Fault
		if fault == "" {
			fault = noGitMessage
		}
		return Resolution{State: StateGitError, Why: fmt.Sprintf(
			"git could not read '%s' — the remote is UNKNOWN, so no tenant was selected: %s", directory, fault)}
	}
	whyNoRoute := whyNoRouteMatched
	switch remotes.State {
	case RemotesNoRepository:
		whyNoRoute = whyNotARepository
	case RemotesNone:
		whyNoRoute = whyNoRemotes
	}

	for _, entry := range d.Routes {
		pattern, tenant, _ := strings.Cut(entry, routeSeparator)
		for _, remote := range remotes.List {
			if remote.Owner == "" {
				continue
			}
			// The table's validation leaves a pattern nothing but name characters and the two
			// wildcards, so it is always a well-formed one.
			if isMatch, _ := path.Match(strings.ToLower(pattern), strings.ToLower(remote.Owner)); isMatch {
				return Resolution{Tenant: tenant, State: StateMatched, Why: fmt.Sprintf(
					"remote '%s' owner '%s' matches route '%s'", remote.Name, remote.Owner, pattern)}
			}
		}
	}

	hasGitHubRemote := false
	for _, remote := range remotes.List {
		if remote.Kind == RemoteOnGitHub {
			hasGitHubRemote = true
			break
		}
		if remote.Kind == RemoteUnparsable {
			// A GitHub URL nobody can read is still a GitHub remote.
			hasGitHubRemote = true
			whyNoRoute = fmt.Sprintf("remote '%s' looks like GitHub but its URL could not be parsed — not routed by path", remote.Name)
			break
		}
	}
	if !hasGitHubRemote {
		resolvedDirectory := resolvedPath(directory)
		for _, entry := range d.PathRoutes {
			prefix, tenant, _ := strings.Cut(entry, routeSeparator)
			// A match is by whole path component, with both sides' links followed.
			resolvedPrefix := resolvedPath(expandHome(prefix, home))
			if resolvedDirectory == resolvedPrefix || strings.HasPrefix(resolvedDirectory, resolvedPrefix+"/") {
				return Resolution{Tenant: tenant, State: StateMatched, Why: fmt.Sprintf("%s — under path route '%s'", whyNoRoute, prefix)}
			}
		}
	}
	if d.Default != "" {
		return Resolution{Tenant: d.Default, State: StateDefault, Why: whyNoRoute + " — CLAUDE_TENANT_DEFAULT"}
	}
	return Resolution{State: StateNone, Why: whyNoRoute + ", and CLAUDE_TENANT_DEFAULT is unset"}
}

// fault says whether the whole table is usable, before any lookup: `none` when nothing is
// configured, `bad-table` with the entry at fault, and an empty state for a usable table.
//
// Where two entries are at fault the first by tenant name is the one named.
func (d Document) fault(home string) (state, why string) {
	if len(d.Routes) == 0 && len(d.PathRoutes) == 0 && len(d.Pools) == 0 && d.Default == "" {
		return StateNone, ""
	}
	for _, entry := range d.Routes {
		pattern, tenant, hasSeparator := strings.Cut(entry, routeSeparator)
		if !hasSeparator || pattern == "" || tenant == "" {
			return StateBadTable, fmt.Sprintf("CLAUDE_TENANT_ROUTES entry is not 'owner-pattern=tenant': '%s'", entry)
		}
		if strings.Trim(pattern, ownerPatternCharacters) != "" {
			return StateBadTable, fmt.Sprintf("CLAUDE_TENANT_ROUTES owner pattern may only contain letters, digits, - _ . and the * ? wildcards: '%s'", pattern)
		}
	}
	for _, entry := range d.PathRoutes {
		prefix, tenant, hasSeparator := strings.Cut(entry, routeSeparator)
		if !hasSeparator || prefix == "" || tenant == "" {
			return StateBadTable, fmt.Sprintf("CLAUDE_TENANT_PATH_ROUTES entry is not 'absolute-prefix=tenant': '%s'", entry)
		}
		isUnderHome := prefix == homePrefix || strings.HasPrefix(prefix, homePrefix+"/")
		if !isUnderHome && strings.HasPrefix(prefix, homePrefix) {
			return StateBadTable, fmt.Sprintf("CLAUDE_TENANT_PATH_ROUTES prefix '%s' is a named directory (~user); write the absolute path", prefix)
		}
		if !strings.HasPrefix(expandHome(prefix, home), "/") {
			return StateBadTable, fmt.Sprintf("CLAUDE_TENANT_PATH_ROUTES prefix must be an absolute path (a leading ~/ is expanded): '%s'", prefix)
		}
	}

	var named []string
	for _, entry := range d.Routes {
		_, tenant, _ := strings.Cut(entry, routeSeparator)
		named = append(named, tenant)
	}
	for _, entry := range d.PathRoutes {
		_, tenant, _ := strings.Cut(entry, routeSeparator)
		named = append(named, tenant)
	}
	named = append(named, sortedTenants(d.Overflow)...)
	named = append(named, sortedTenants(d.Spill)...)
	named = append(named, d.Default)
	for _, tenant := range named {
		if tenant == "" {
			continue
		}
		if strings.Trim(d.Pools[tenant], spaceCharacters) == "" {
			return StateBadTable, fmt.Sprintf("tenant '%s' is named by a route, the default, an overflow or a spill entry but has no CLAUDE_TENANT_POOL entry", tenant)
		}
	}
	for _, entries := range []map[string]string{d.Pools, d.Overflow, d.Spill} {
		for _, tenant := range sortedTenants(entries) {
			for _, seat := range SplitEntry(entries[tenant]) {
				if strings.Trim(seat, seatNameCharacters) != "" {
					return StateBadTable, fmt.Sprintf("pool member '%s' may only contain letters, digits, - _ and .", seat)
				}
			}
		}
	}
	return "", ""
}

// sortedTenants is the tenants one of the table's lists names, in order.
func sortedTenants(entries map[string]string) []string {
	tenants := make([]string, 0, len(entries))
	for tenant := range entries {
		tenants = append(tenants, tenant)
	}
	sort.Strings(tenants)
	return tenants
}

// expandHome turns a leading `~` or `~/` into the caller's home directory.
func expandHome(path, home string) string {
	if path == homePrefix || strings.HasPrefix(path, homePrefix+"/") {
		return home + strings.TrimPrefix(path, homePrefix)
	}
	return path
}

// resolvedPath is a path made absolute, with its links followed where it exists.
func resolvedPath(path string) string {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	if resolved, err := filepath.EvalSymlinks(absolute); err == nil {
		return resolved
	}
	return absolute
}
