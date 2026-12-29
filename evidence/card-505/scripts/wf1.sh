. /tmp/walk/tm.sh
echo ok > $T/mode; mk wf1; putb; ob trust </dev/null >/dev/null 2>&1; mkdir -p $D/home/.claude/workflows
cat > $D/home/.claude/workflows/walk.js <<'X'
export const meta = { name: 'walk', description: 'walks', phases: [{ title: 'Read' }, { title: 'Sort' }] }
phase('Read')
const a = await parallel([1,2,3].map(i => () => agent('drip ' + (i*4) + ' part ' + i, { label: 'p' + i })))
phase('Sort')
return await agent('sort: ' + JSON.stringify(a))
X
EX="ONLYBASH_MAX_RETRY_WAIT_MS=2000"
open g 100 onlybash --permission-mode bypassPermissions; sleep 4; trust g; shot g | tail -8
: > st.log; key g /walk; sleep 1; tm send-keys -t g Enter; sleep 7; shot g | tail -14; cat st.log
case $1 in kill) kill9;; *) echo $1 > $T/mode;; esac
sleep 14; echo "== after $1"; shot g | tail -30; echo ok > $T/mode; : > st.log
sleep 5; key g "drip 1 go on"; sleep 8; echo "== next prompt"; shot g | tail -24; cat st.log | cut -c1-400
grep -o 'workflow[^"]\{0,300\}' $D/ob/data/sessions/*/memory/transcript.json | tail -4 | cut -c1-600
tm kill-session -t g; endd
