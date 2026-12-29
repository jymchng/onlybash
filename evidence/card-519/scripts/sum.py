import json,sys,collections
D=sys.argv[1]; L=[json.loads(l) for l in open(D+'/st/log')]
ok=[l for l in L if l['code']==200]; bad=[l for l in L if l['code']!=200]
print("requests",len(L),"ok",len(ok),"refused",len(bad),"most at once",max([l['flying'] for l in ok] or [0]),"first..last",L[0]['t'],L[-1]['t'],"tokens",sum((l['step'] or {}).get('tok',100) for l in ok if not l['side']))
c=collections.Counter(int(l['t']-L[0]['t']) for l in L); r=collections.Counter(int(l['t']-L[0]['t']) for l in bad)
print("per second (all/refused):",' '.join(f"{s}:{c[s]}/{r[s]}" for s in sorted(c)))
for l in L:
    if l['name']=='main' or l['name']=='?': print(l['t'],l['name'],l['code'],l['side'] and 'side' or '',repr(l['last'][:int(sys.argv[2]) if len(sys.argv)>2 else 160]))
