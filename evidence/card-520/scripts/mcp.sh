(cd $D/project; $B mcp add --transport http notes http://127.0.0.1:18521/mcp >/dev/null 2>&1; $B mcp list | clean)
for W in 100 60; do
 rm -f $D/mcp/down; open; P=3 say "/mcp"; cap 1-connected; key Escape
 touch $D/mcp/down; P=4 say "my notes"; cap 2-lost
 P=2 say "/mcp"; cap 3-first-tries; key Escape; sleep 45
 P=3 say "/mcp"; cap 4-retrying; P=2 key Down; P=2 key Enter; cap 5-its-page; key Escape; key Escape
 rm -f $D/mcp/down; sleep 65; P=3 say "/mcp"; cap 6-back
done
