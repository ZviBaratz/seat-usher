#!/usr/bin/env zsh
# Stands where the picker's command stands in a copy of its test table. It notes what the command
# was asked (arguments, environment, the fixture HOME as it was at that moment), runs the real
# command, notes what it answered, and hands the answer back unchanged.
#
# @CAPTURE@, @PICKER@, @JQ@ and @TABLE_DUMP@ are filled in by the recorder.
emulate -L zsh
zmodload zsh/datetime

capture_root=@CAPTURE@
picker=@PICKER@
real_jq=@JQ@
table_dump=@TABLE_DUMP@
# How far into a second a run may start. A run takes a fraction of a second, so one that starts
# early in a second reads one clock value throughout, and its record can be replayed at that value.
latest_start_fraction=0.20
ledger_name=.pick-ledger

integer case_number=1
[[ -r $capture_root/last-case ]] && case_number=$(( $(<$capture_root/last-case) + 1 ))
print -r -- $case_number > $capture_root/last-case
case_dir=$capture_root/case-${(l:4::0:)case_number}
mkdir -p $case_dir

(( $# )) && printf '%s\0' "$@" > $case_dir/arguments
: >> $case_dir/arguments
env -0 > $case_dir/environment
print -rn -- $PWD > $case_dir/working-directory
command -v jq > $case_dir/jq-path 2>/dev/null

# The machine is unmeasured unless the row brings its own readings: a record must not hold the
# load of the machine it was recorded on.
if [[ -z ${CLAUDE_PICK_PROC_ROOT:-} ]]; then
  export CLAUDE_PICK_PROC_ROOT=$capture_root/machine-with-no-readings
  mkdir -p $CLAUDE_PICK_PROC_ROOT
fi
print -rn -- $CLAUDE_PICK_PROC_ROOT > $case_dir/machine-root

cp -a -- $HOME $case_dir/home
[[ -d $CLAUDE_PICK_PROC_ROOT ]] && cp -a -- $CLAUDE_PICK_PROC_ROOT $case_dir/machine
tenants_file=${CLAUDE_TENANTS_FILE:-$HOME/.config/claude-tenants.zsh}
[[ -r $tenants_file ]] && cp -a -- $tenants_file $case_dir/tenants-file
builder=${DOTFILES_ROOT:-$HOME/.dotfiles}/scripts/claude-account-dirs.sh
[[ -e $builder ]] && cp -a -- $builder $case_dir/builder
zsh $table_dump $real_jq > $case_dir/pool-table.json 2> $case_dir/pool-table.stderr

while (( EPOCHREALTIME - EPOCHSECONDS > latest_start_fraction )); do sleep 0.02; done
integer clock_before=$EPOCHSECONDS
zsh $picker "$@" > $case_dir/stdout 2> $case_dir/stderr
integer exit_code=$?
integer clock_after=$EPOCHSECONDS
print -r -- "$clock_before $clock_after $exit_code" > $case_dir/result

ledger=${CLAUDE_ACCOUNT_DIRS_ROOT:-$HOME/.local/state/claude-account-dirs}/$ledger_name
[[ -e $ledger ]] && cp -a -- $ledger $case_dir/ledger-after

cat $case_dir/stdout
cat $case_dir/stderr >&2
exit $exit_code
