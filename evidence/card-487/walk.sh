# walk.sh BIN SCENARIO COLUMNS SHOTS: runs SCENARIO (a shell file beside this one) with the program BIN in tmux, in a throwaway home, against api.py.
# Every capture goes to SHOTS as .txt and .ansi, with the folder named /tmp/demo.
EV=$(cd $(dirname $0); pwd); BIN=$1; C=$3; SHOTS=$4; ROWS=${ROWS:-40}; D=/tmp/demo; P=${P:-18487}; mkdir -p $SHOTS
T="tmux -L ob487"; $T kill-server 2>/dev/null; sleep 2; rm -rf /tmp/demo; mkdir -p $D/home/.onlybash $D/proj; cp $EV/api.py $D/api.py
X="env -i PATH=$PATH TERM=xterm-256color LANG=C.UTF-8 HOME=$D/home ONLYBASH_HOME=$D/home/.onlybash"
serve(){ python3 -I $D/api.py $P $1 & S=$!; }
conf(){ cat > $D/home/.onlybash/settings.json; }
start(){ $T new-session -d -x $C -y $ROWS "cd $D/proj && $X $BIN $*; sleep 600"; for i in $(seq 40); do $T capture-pane -p | grep -q "Do you trust\|Try \"" && break; sleep 0.5; done; if $T capture-pane -p | grep -q "Do you trust"; then $T send-keys Down Enter; fi; wait_for "Try \""; sleep 2; }
t(){ $T "$@"; }
say(){ $T send-keys -l "$1"; sleep 0.7; $T send-keys Enter; }
wait_for(){ for i in $(seq 60); do $T capture-pane -p | grep -qF -- "$1" && return; sleep 0.5; done; echo "NOT SEEN: $1"; $T capture-pane -p; }
shorten(){ sed "s#$D#/tmp/demo#g"; }
see(){ $T capture-pane -p | shorten > $SHOTS/$1.txt; $T capture-pane -pe | shorten > $SHOTS/$1.ansi; }
. $EV/$2
$T kill-server; [ -z "${S:-}" ] || kill $S; for p in $(pgrep -f "^$BIN"); do tr '\0' '\n' < /proc/$p/environ 2>/dev/null | grep -qx "HOME=$D/home" && kill $p; done; sleep 2; rm -rf /tmp/demo
