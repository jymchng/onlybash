#!/bin/bash
# bench.sh STEPS: "the other computer" is a second OnlyBash here with a home and a token of its own; both have the stand-in model.
T=/data/workspace/wt/tmp-525; BIN=${BIN:-/var/tmp/ob-round/bin-525/onlybash}; HB=${HB:-$BIN}; L=ob-525; D=$T/w; P=$((21000+RANDOM%4000)); Q=$((P+4001))
tmux -L $L kill-server 2>/dev/null; rm -rf $D; mkdir -p $D/home/.onlybash $D/there/.onlybash $D/there/proj $D/proj
python3 -I $T/st.py $P 127.0.0.1 $D/req & S=$!
J='"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:'$P'/v1","model":"standin-1"}}'
echo "{$J}" > $D/there/.onlybash/settings.json; echo "{$J}" > $D/home/.onlybash/settings.json
TOK=$(python3 -c 'import secrets;print(secrets.token_hex(16))')
X="env -i PATH=$PATH TERM=xterm-256color LANG=C.UTF-8 HOME=$D/home ONLYBASH_HOME=$D/home/.onlybash ${ENVS:-}"
Y="env -i PATH=$PATH LANG=C.UTF-8 HOME=$D/there ONLYBASH_HOME=$D/there/.onlybash ONLYBASH_API_TOKEN=$TOK ONLYBASH_API_ADDR=127.0.0.1:$Q"
serve(){ (cd $D/there/proj; exec $Y $HB server) > $D/there.log 2>&1 & B=$!; for i in $(seq 100); do curl -s -o /dev/null http://127.0.0.1:$Q/healthz && return; sleep .2; done; echo "no server"; tail -5 $D/there.log; }
api(){ curl -s -H 'Content-Type: application/json' -H "Authorization: Bearer $TOK" "$@"; }
q(){ (cd $D/proj; timeout ${W:-60} $X $BIN "$@" </dev/null 2>&1); }
t(){ tmux -L $L "$@"; }
trap "exit 1" TERM; trap '$X $BIN daemon stop >/dev/null 2>&1; t kill-server 2>/dev/null; kill $S $B 2>/dev/null; sleep 1; p=$(grep -lz "^ONLYBASH_HOME=$D/" /proc/[0-9]*/environ 2>/dev/null | cut -d/ -f3); [ -z "$p" ] || { echo "left: $p"; kill $p; }' EXIT
keep(){ [ -n "${SHOTS:-}" ] || return 0; mkdir -p "$SHOTS"; local f="$SHOTS/$1-${COLS:-100}"; t capture-pane -p -t a | sed "s#$D#/tmp/x#g" > "$f.txt"; t capture-pane -e -p -t a | sed "s#$D#/tmp/x#g" > "$f.ansi"; }
see(){ keep "$1"; echo "──── $1"; t capture-pane -p -t a | grep -v '^ *$'; }
wait_for(){ for i in $(seq ${2:-100}); do t capture-pane -p -t a | grep -qF -- "$1" && return; sleep .2; done; echo "!! never saw: $1"; see "at-that-time"; return 1; }
open(){ t -f /dev/null new-session -d -s a -x ${COLS:-100} -y ${ROWS:-40} "cd $D/proj; $X $BIN $*; echo EXIT \$?; sleep 600"; }
s(){ t send-keys -t a -l "$1"; sleep .7; t send-keys -t a Enter; }
paste(){ printf %s "$1" > $D/clip; t load-buffer -b f $D/clip; t paste-buffer -p -b f -t a; sleep .7; }
trust(){ wait_for "I trust" 60 && { sleep 1.5; t send-keys -t a Down; sleep 1; t send-keys -t a Enter; }; wait_for "for agents" 150; sleep 1; }
serve
cat > $D/set.py <<'P'
import json,sys
p=sys.argv[1]; d=json.load(open(p)); d['hosts']={'gpu':{'url':sys.argv[2],'allowSpawn':True,'defaultProjectDir':sys.argv[3]}}; json.dump(d,open(p,'w'))
P
. $T/$1
