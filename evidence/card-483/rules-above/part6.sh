conf <<J
{"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:$P/v1","model":"standin-1"}}}
J
mkdir -p $D/.claude/rules $D/proj/src; printf -- '---\npaths: ["**/*.go"]\n---\nPrices are in cents.\n' > $D/.claude/rules/go.md; chmod go-w $D $D/.claude $D/.claude/rules $D/.claude/rules/go.md
printf 'package shop\n' > $D/proj/src/a.go; echo "# Shop" > $D/proj/CLAUDE.md
serve; $T new-session -d -x $C -y $ROWS "cd $D/proj && $X $BIN; sleep 600"; sleep 5; see 01-the-question
for i in 1 2 3; do $T capture-pane -p | grep -q 'Try "' && break; $T capture-pane -p | grep -q "Do you trust" && { $T send-keys Down Enter; sleep 3; see 01-the-question; continue; }; $T send-keys Down Enter; sleep 3; done; sleep 1
say 'run: cat src/a.go'; sleep 6; see 02-a-file-that-it-is-for
grep -o "Prices are in cents" $D/request.json | head -1 > $SHOTS/03-the-model-reads-it.txt
say "/memory"; sleep 3; see 04-memory
