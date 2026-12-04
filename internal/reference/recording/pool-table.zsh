#!/usr/bin/env zsh
# Prints the pool table the picker sees in this environment, as the JSON document seat-usher reads.
# It declares and sources as the picker's own layer does when it loads, so what it prints is what
# the picker reads: an entry is the text the table holds, unsplit. $1 is the jq to encode with.
emulate -L zsh
jq_program=$1

(( ${+CLAUDE_ACCOUNT_POOL} )) || typeset -ga CLAUDE_ACCOUNT_POOL=()
typeset -ga CLAUDE_TENANT_ROUTES CLAUDE_TENANT_PATH_ROUTES CLAUDE_TENANT_BUCKETS
typeset -gA CLAUDE_TENANT_POOL CLAUDE_TENANT_OVERFLOW CLAUDE_TENANT_SPILL
: "${CLAUDE_TENANT_DEFAULT=}"
tenants_file=${CLAUDE_TENANTS_FILE:-$HOME/.config/claude-tenants.zsh}
[[ -r $tenants_file ]] && source $tenants_file >/dev/null 2>&1
typeset -gA CLAUDE_PICK_RATES

json_list() {
  (( $# )) || { print -r -- '[]'; return 0 }
  printf '%s\0' "$@" | $jq_program -cRs 'split("\u0000")[:-1]'
}
json_map() {
  (( $# )) || { print -r -- '{}'; return 0 }
  printf '%s\0' "$@" | $jq_program -cRs 'split("\u0000")[:-1] as $flat
    | [range(0; $flat | length; 2) | {key: $flat[.], value: $flat[. + 1]}] | from_entries'
}

$jq_program -cn \
  --argjson pools       "$(json_map "${(@kv)CLAUDE_TENANT_POOL}")" \
  --argjson spill       "$(json_map "${(@kv)CLAUDE_TENANT_SPILL}")" \
  --argjson overflow    "$(json_map "${(@kv)CLAUDE_TENANT_OVERFLOW}")" \
  --argjson routes      "$(json_list "${CLAUDE_TENANT_ROUTES[@]}")" \
  --argjson path_routes "$(json_list "${CLAUDE_TENANT_PATH_ROUTES[@]}")" \
  --arg     default     "$CLAUDE_TENANT_DEFAULT" \
  --argjson buckets     "$(json_list "${CLAUDE_TENANT_BUCKETS[@]}")" \
  --argjson flat_pool   "$(json_list "${CLAUDE_ACCOUNT_POOL[@]}")" \
  --argjson rates       "$(json_map "${(@kv)CLAUDE_PICK_RATES}")" \
  '{pools: $pools, spill: $spill, overflow: $overflow, routes: $routes, path_routes: $path_routes,
    default: $default, buckets: $buckets, flat_pool: $flat_pool, rates: $rates}'
