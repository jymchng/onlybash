# A long conversation, opened again a day later: its times are set back while no daemon runs.
# Start with an empty DEMO.
run make -p "a long one"
endd
python3 -I - "$D/ob" <<'P'
import datetime,os,re,sys
def back(m): t=datetime.datetime.fromisoformat(m.group(1)); return (t-datetime.timedelta(hours=30)).isoformat()+(m.group(2) or '')
for d,_,fs in os.walk(sys.argv[1]):
    for f in fs:
        if f.startswith('state.json') or f in('events.jsonl','transcript.json','turn-context.json'):
            p=os.path.join(d,f); s=open(p).read(); open(p,'w').write(re.sub(r'(20\d\d-\d\d-\d\dT\d\d:\d\d:\d\d)(\.\d+)?',back,s))
P
for W in 60 100; do open --continue; sleep 2; cap 1-offered; [ $W = 60 ] && key Escape && cap 2-all-of-it; [ $W = 100 ] && P=4 key Enter && cap 2-from-a-summary; P=1 say "/exit"; endd; done
W=100; open --continue; cap 3-not-again; P=1 say "/exit"
