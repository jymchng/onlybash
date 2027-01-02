#!/bin/bash
# tm.sh BIN DIR: walk through the TUI in a tmux server of its own, print each screen, leave nothing running.
# SHOTS=FOLDER keeps every screen there: NN-name.txt (as read) and NN-name.ansi (with colours: cat it). COLS, ROWS: window size.
# The cleanup stops every process whose ONLYBASH_HOME is inside DIR: without DIR that would be everybody's. DIR is made anew.
no(){ echo "tm.sh: $1. Usage: tm.sh BIN DIR [STEPS]" >&2; exit 2; }
[ $# -ge 2 ] && [ -n "$1" ] && [ -n "$2" ] || no "BIN and DIR are needed"
BIN=$(realpath -e -- "$1" 2>/dev/null) && [ -f "$BIN" ] && [ -x "$BIN" ] || no "$1 is no program"
D=$(realpath -m -- "$2"); [[ "$D" =~ ^/[A-Za-z0-9._/-]+/[A-Za-z0-9._-]+$ ]] && [[ "$HOME/" != "$D"/* ]] || no "$D is no folder for this"
[ ! -e "$D" ] || [ -d "$D/home/.onlybash" -a -d "$D/proj" ] || no "$D was not made by this script"
L=ob-538-$$; P=$((20000+RANDOM%20000)); rm -rf $D; mkdir -p $D/home/.onlybash $D/proj; cd $D/proj; git init -q; echo 'package main' > main.go
cat > $D/home/.onlybash/settings.json <<J
{"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:$P/v1","model":"standin-1"}}}
J
python3 -I $(dirname "$0")/model.py $P $D/req.jsonl & S=$!
X="env -i PATH=$PATH TERM=xterm-256color LANG=C.UTF-8 HOME=$D/home ONLYBASH_HOME=$D/home/.onlybash"
t(){ tmux -L $L "$@"; }
trap '$X $BIN daemon stop >/dev/null 2>&1 || $X $BIN stop --all >/dev/null 2>&1; t kill-server 2>/dev/null; kill $S 2>/dev/null; p=$(grep -lz "^ONLYBASH_HOME=$D/" /proc/[0-9]*/environ 2>/dev/null | cut -d/ -f3); [ -z "$p" ] || { echo "left: $p, stopping"; kill $p; }' EXIT
N=0; keep(){ [ -n "${SHOTS:-}" ] || return 0; mkdir -p "$SHOTS"; N=$((N+1)); local f="$SHOTS/$(printf %02d $N)-$(tr -cs 'a-zA-Z0-9\n' - <<<"$1" | tr A-Z a-z | sed 's/^-//; s/-$//')"
  t capture-pane -p -t ${2:-0} > "$f.txt"; t capture-pane -e -p -t ${2:-0} > "$f.ansi"; }
see(){ keep "$1" ${2:-0}; echo "──── $1"; t capture-pane -p -t ${2:-0} | sed -e :a -e '/^\n*$/{$d;N;ba' -e '}'; }
wait_for(){ for i in $(seq 100); do t capture-pane -p -t ${2:-0} | grep -qF -- "$1" && return; sleep .2; done; echo "!! never saw: $1"; see "at that time" ${2:-0}; exit 1; }
t -f /dev/null new-session -d -x ${COLS:-100} -y ${ROWS:-30} "$X $BIN; echo EXIT \$?; sleep 60"
. ${3:-/dev/stdin}
