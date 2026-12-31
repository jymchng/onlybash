# screen.sh anthropic|openai [COLUMNS] [SETTINGS]: a conversation in the terminal with all that costs money beside the turns; what the screens say of
# it, what the status line's command gets, and the bill.
. "$(dirname "$0")/env.sh"; W=${2:-100}; L="tmux -L ob-526 -f /dev/null"; $L kill-server 2>/dev/null
mk tui-$1 $1 "${3-,\"statusLine\":{\"type\":\"command\",\"command\":\"cat > $T/tui-$1/status.json\"}}"; ob trust </dev/null >/dev/null 2>&1
EXTRA=${EXTRA:-ONLYBASH_TITLE_MODEL=small-1}
$L new-session -d -s w -x $W -y 45 "cd $D/repo && env -i PATH=/usr/bin:/bin TERM=xterm-256color LANG=C.UTF-8 HOME=$D/home ONLYBASH_HOME=$D/ob ONLYBASH_SOCKET_DIR=$D/s $EXTRA $BIN --permission-mode bypassPermissions; sleep 1000"
shot() { $L capture-pane -p -t w | sed 's/[ ]*$//' | cat -s; }
waitfor() { for i in $(seq ${2:-40}); do shot | grep -q "$1" && return; sleep .5; done; echo "(never showed: $1)"; }
key() { printf %s "$*" | $L load-buffer -; $L paste-buffer -p -t w; sleep .6; $L send-keys -t w Enter; }
say() { sleep 1.5; echo "── $1"; [ -s $D/status.json ] && python3 -Ic 'import json,sys;c=json.load(open(sys.argv[1]));print("status line $%.6f, context %s of %s" % (c["cost"]["total_cost_usd"],c["context_window"]["used_tokens"],c["context_window"]["total_input_tokens"]))' $D/status.json; bill $2; }
usage() { key /usage; sleep 1.5; echo "── /usage"; shot | tail -${1:-30}; $L send-keys -t w Escape; sleep .5; }
waitfor "⏵⏵\|trust this"; shot | grep -q "trust this" && { sleep 2; $L send-keys -t w Down; sleep 1; $L send-keys -t w Enter; }
waitfor "⏵⏵"; sleep 1
. "$(dirname "$0")/${WALK:-walk}.sh"
$L kill-server 2>/dev/null; endd
