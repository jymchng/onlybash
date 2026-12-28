conf <<J
{"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:$P/v1","model":"standin-1"}},"permissions":{"defaultMode":"bypassPermissions"},"skipDangerousModePermissionPrompt":true,"autoCompactTokens":100000}
J
for f in a b c d e f g; do echo "old $f" > $D/proj/$f.go; done
serve; start
say "run: for f in a.go b.go c.go d.go e.go f.go g.go; do echo x >> \$f; done"; sleep 5
say "run: sed -i s/old/new/ a.go b.go c.go"; sleep 4; say "run: sed -i s/old/new/ d.go e.go f.go g.go"; sleep 4
say "/compact"; sleep 6; see 01-compacted
t send-keys C-o; sleep 2; see 02-the-summary-with-the-files; t send-keys Escape; sleep 1
say "go on"; sleep 4
python3 -I - $D/request.json > $SHOTS/03-what-the-model-reads.txt <<'P'
import json,sys
print("\n--\n".join(m["role"]+": "+str(m["content"]) for m in json.load(open(sys.argv[1])) if m["role"]!="system"))
P
echo 99000 > $D/tokens; touch $D/loop; seq 9000 > $D/proj/big.log
say "read big.log"; sleep 25; see 04-compaction-that-does-not-help
