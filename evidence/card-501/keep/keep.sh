# keep.sh VERSION: a newer version noted something about a conversation ("colour"); then VERSION works on and saves.
. /data/workspace/wt/tmp-501/env.sh
mk keep; put $1; rm -rf $D/repo/.git; echo "== v0.8.$1"; ob -p one </dev/null; ob stop </dev/null
python3 -I - $D/ob/daemon/state.json <<'P'
import json, sys
p = sys.argv[1]; s = json.load(open(p))
for x in s['sessions']: x['colour'] = {'name': 'teal'}
s['fields'] = 'newer'; s = {'version': s.pop('version'), **s}
open(p, 'w').write(json.dumps(s, separators=(',', ':')))
P
ob -p two --continue </dev/null; ob stop </dev/null
python3 -Ic 'import json,sys
for x in json.load(open(sys.argv[1]))["sessions"]: print("colour after saving:", x.get("colour", "gone"))' $D/ob/daemon/state.json
printf '{"provider":"standin","someNewKey":true,%s\n' "$(cut -c23- $D/ob/settings.json)" > $D/ob/s2; mv $D/ob/s2 $D/ob/settings.json; ob -p three </dev/null 2>&1 | head -3
endd; rm -rf $D
