# With tm.sh; HERE is this folder.
wait_for "Yes, I trust"; sleep 1; t send-keys Down; sleep 1; t send-keys Enter; wait_for "auto mode on"; sleep 1
kill $S; python3 -I $HERE/rec.py $P $D/requests & S=$!; sleep 1; cd $D/proj; T=$HERE
k(){ t send-keys "$@"; sleep .5; }; say(){ t send-keys -l "$1"; sleep .4; }
sh_(){ echo "#### $1"; t capture-pane -p -t 0 | grep -v '^ *$' | grep -v '██\|╚═\|BASH-POW' | tail -${2:-9} | cut -c1-110; }
say "hello there"; k Enter; wait_for "Hello from"; sleep 1.5
say "! echo from-the-shell"; k Enter; sleep 2; sh_ "! line" 12
say "! ech"; k Tab; sleep .7; sh_ "! Tab from earlier lines" 5; k C-u; k Escape; k C-u
say "a draft"; k Escape; k Escape; sh_ "Esc Esc clears" 4; k Up; sh_ "up brings it back" 4; k C-u
k Escape; k Escape; sh_ "Esc Esc opens rewind" 12; k Escape
say ":rock"; sleep .5; sh_ "emoji" 8; k Escape; k C-u; k C-u
say "stash me"; k C-s; sh_ "ctrl+s" 5; k C-s; sh_ "ctrl+s back" 5; k C-u
say "?"; sh_ "?" 14; k Escape
say "@ma"; sleep .7; sh_ "@" 6; k Escape; k C-u
k BTab; sh_ "shift+tab" 2; k BTab; sh_ "again" 2; k BTab; sh_ "again" 2; k BTab; k BTab; sh_ "again" 2
say "one two"; k C-l; sh_ "ctrl+l" 4; k C-u
say "keep"; k C-c; sh_ "ctrl+c on a draft" 4; k C-d; sh_ "ctrl+d once" 4; k C-d; sleep 1; sh_ "ctrl+d twice" 6
X2="$X $BIN"
$X2 mcp add t -- python3 -I $T/mcp.py; $X2 mcp list; $X2 mcp get t; 
o(){ echo "== $*"; : > $D/requests; $X2 "$@" </dev/null 2>&1 | cut -c1-300; }
o -p --permission-mode bypassPermissions 'call: mcp__t__echo {"x":"1"}'
o -p --permission-mode bypassPermissions 'call: mcp_resources {"server":"t"}'
o -p --permission-mode bypassPermissions 'call: mcp_resources {"server":"t","uri":"mem://a"}'
o -p '/mcp__t__ask'
o -p --allowedTools 'mcp__t__*' --permission-mode dontAsk 'call: mcp__t__echo {"x":"2"}'
$X2 mcp remove t; $X2 mcp list
o agents --json; o daemon status; o respawn
o -p --permission-mode bypassPermissions 'call: web_fetch {"url":"http://127.0.0.1:1/x","prompt":"p"}'
