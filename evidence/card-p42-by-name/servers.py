# servers.py PORT LISTS: the three stand-in servers over HTTP, with the real servers' tool lists. State is new after POST /reset.
import json,sys,http.server,copy,fnmatch,posixpath
L={}
FS={'/srv/docs/app/config.yaml':'name: shop\nhost: 0.0.0.0\nport: 7431\nworkers: 4\n','/srv/docs/app/README.md':'# Shop\nSee config.yaml.\n','/srv/docs/data/report.csv':'day,sales\n'+''.join('%d,%d\n'%(i,i*37%91) for i in range(1,60)),'/srv/docs/data/users.csv':'id,name\n1,Kim\n2,Ana\n','/srv/docs/notes/todo.md':'- Monday: call Ana\n- Friday: send the report\n','/srv/docs/archive/old.txt':'old\n','/srv/docs/trash/.keep':''}
def new(): return {'fs':dict(FS),'comments':[],'issues':[],'page':None,'form':{},'lang':'English','log':[]}
S=new()
def bad(s,v,w='arguments'):
    if 'anyOf' in s: return None if any(bad(o,v,w) is None for o in s['anyOf']) else w+' has a wrong type'
    t=s.get('type'); ok={'string':str,'object':dict,'array':list,'boolean':bool}.get(t)
    if t in('number','integer') and (isinstance(v,bool) or not isinstance(v,(int,float))): return w+' must be a '+t
    if ok and not isinstance(v,ok): return w+' must be a '+t
    if 'enum' in s and v not in s['enum']: return w+' must be one of '+str(s['enum'])
    if t=='object':
        p=s.get('properties',{})
        for k in s.get('required',[]):
            if k not in v: return w+'.'+k+' is required'
        for k in v:
            if k in p:
                e=bad(p[k],v[k],w+'.'+k)
                if e: return e
            elif s.get('additionalProperties') is False: return w+'.'+k+' is unknown'
    if t=='array':
        for i,x in enumerate(v):
            e=bad(s.get('items',{}),x,w+'[%d]'%i)
            if e: return e
class E(Exception): pass
def files(n,a):
    fs=S['fs']; r=lambda p: posixpath.normpath(posixpath.join('/srv/docs',p))
    def inside(p):
        p=r(p)
        if p!='/srv/docs' and not p.startswith('/srv/docs/'): raise E('Access denied - path outside allowed directories: '+p+' not in /srv/docs')
        return p
    def get(p):
        p=inside(p)
        if p not in fs: raise E("ENOENT: no such file or directory, open '"+p+"'")
        return fs[p]
    def ls(p):
        p=inside(p); o={}
        for f in fs:
            if f.startswith(p+'/'):
                q=f[len(p)+1:].split('/'); o[q[0]]=('[FILE] ' if len(q)==1 else '[DIR] ',f)
        if not o: raise E('ENOENT: no such directory '+p)
        return o
    if n=='list_allowed_directories': return 'Allowed directories:\n/srv/docs'
    if n in('read_file','read_text_file'):
        t=get(a['path']); l=t.split('\n')
        return '\n'.join(l[:int(a['head'])]) if a.get('head') else '\n'.join(l[-int(a['tail']):]) if a.get('tail') else t
    if n=='read_multiple_files': return '\n---\n'.join(p+':\n'+get(p) for p in a['paths'])
    if n=='write_file': fs[inside(a['path'])]=a['content']; return 'Successfully wrote to '+a['path']
    if n=='edit_file':
        t=get(a['path'])
        for e in a['edits']:
            if e['oldText'] not in t: raise E('Could not find exact match for edit:\n'+e['oldText'])
            t=t.replace(e['oldText'],e['newText'],1)
        if not a.get('dryRun'): fs[r(a['path'])]=t
        return 'Applied:\n'+t
    if n=='create_directory': return 'Successfully created directory '+inside(a['path'])
    if n=='list_directory': return '\n'.join(k+x for x,(k,_) in sorted(ls(a['path']).items()))
    if n=='list_directory_with_sizes': return '\n'.join(k+x+('  %d B'%len(fs[f]) if k=='[FILE] ' else '') for x,(k,f) in sorted(ls(a['path']).items()))
    if n=='directory_tree':
        def tree(p): return [{"name":x,"type":"file"} if k=='[FILE] ' else {"name":x,"type":"directory","children":tree(p+'/'+x)} for x,(k,_) in sorted(ls(p).items())]
        return json.dumps(tree(inside(a['path'])),indent=1)
    if n=='move_file':
        t=get(a['source']); d=inside(a['destination'])
        if d in fs: raise E('EEXIST: destination exists')
        del fs[r(a['source'])]; fs[d]=t; return 'Successfully moved '+a['source']+' to '+a['destination']
    if n=='search_files':
        p=inside(a['path']); g=a['pattern']
        m=[f for f in fs if f.startswith(p) and (fnmatch.fnmatch(f[len(p)+1:],g) or fnmatch.fnmatch(f[len(p)+1:],g.replace('**/','')) or g.startswith('**/') and fnmatch.fnmatch(f.split('/')[-1],g[3:]))]
        return '\n'.join(m) or 'No matches found'
    if n=='get_file_info': return 'size: %d\nisDirectory: false\nisFile: true\npermissions: 644'%len(get(a['path']))
    raise E('not supported here')
ISSUE={"number":17,"title":"Checkout fails with an empty cart","state":"open","body":"Steps: empty the cart, press Pay.","labels":[{"name":"bug"}],"user":{"login":"ana"},"comments":0}
PR={"number":23,"title":"Validate the cart","state":"open","head":{"ref":"cart"},"base":{"ref":"main"},"changed_files":2}
def github(n,a):
    if n in('search_repositories',): return json.dumps({"total_count":1,"items":[{"full_name":"acme/shop"}]})
    if n in('search_issues',): return json.dumps({"total_count":2,"items":[ISSUE,PR]})
    if (a.get('owner'),a.get('repo'))!=('acme','shop'): raise E('Not Found: Resource not found: Not Found')
    if n=='get_issue' or n=='update_issue' or n=='add_issue_comment':
        if a['issue_number']!=17: raise E('Not Found: Resource not found: Not Found')
        if n=='add_issue_comment': S['comments'].append(a['body']); return json.dumps({"id":901,"body":a['body']})
        return json.dumps(ISSUE)
    if n=='list_issues': return json.dumps([ISSUE])
    if n=='create_issue': S['issues'].append(a); return json.dumps({"number":18,"title":a['title'],"state":"open"})
    if n in('get_pull_request','get_pull_request_files'):
        if a['pull_number']!=23: raise E('Not Found: Resource not found: Not Found')
        return json.dumps(PR if n=='get_pull_request' else [{"filename":"src/cart.ts","status":"modified","additions":12,"deletions":3},{"filename":"test/cart.test.ts","status":"added","additions":30,"deletions":0}])
    if n=='list_pull_requests': return json.dumps([PR])
    raise E('not supported here')
def page():
    p=S['page']
    if p=='/': return '- heading "Harbour Shop" [level=1] [ref=e2]\n- link "Sign in" [ref=e3]: /login\n- link "Settings" [ref=e4]: /settings\n- img "logo" [ref=e5]'
    if p=='/login': return '- heading "Sign in" [level=1] [ref=e2]\n- textbox "User" [ref=e3]'+(': '+S['form']['e3'] if 'e3' in S['form'] else '')+'\n- textbox "Password" [ref=e4]\n- button "Sign in" [ref=e5]'
    if p=='/in': return '- heading "Welcome, kim" [level=1] [ref=e2]\n- paragraph [ref=e3]: Your customer number is K-5821.'
    if p=='/no': return '- heading "Sign in" [level=1] [ref=e2]\n- alert [ref=e9]: Wrong user or password.\n- textbox "User" [ref=e3]\n- textbox "Password" [ref=e4]\n- button "Sign in" [ref=e5]'
    if p=='/settings': return '- heading "Settings" [level=1] [ref=e2]\n- combobox "Language" [ref=e3]:\n  - option "English"\n  - option "French"\n  - option "German"\n  chosen: '+S['lang']
    raise E('No page is open. Navigate first.')
def snap(): p=page(); return '### Page\n- Page URL: http://shop.test'+{'/in':'/account','/no':'/login'}.get(S['page'],S['page'])+'\n### Snapshot\n```yaml\n'+p+'\n```'
def ref(t,**k):
    t=t.strip()
    if t.startswith('ref='): t=t[4:]
    if t.startswith('aria-ref='): t=t[9:]
    if '[ref='+t+']' not in page(): raise E('Ref '+t+' not found in the current page snapshot. Try capturing new snapshot.')
    return t
def browser(n,a):
    if n=='browser_navigate':
        u=a['url'].replace('https://','http://')
        if not u.startswith('http://shop.test'): raise E('net::ERR_NAME_NOT_RESOLVED at '+u)
        u=u[16:].rstrip('/') or '/'
        if u not in('/','/login','/settings'): raise E('net::ERR_HTTP_RESPONSE_CODE_FAILURE 404 at '+u)
        S['page']=u; S['form']={}; return snap()
    if n=='browser_tabs': return '- 0: (current) http://shop.test'+(S['page'] or '')
    page()
    if n=='browser_snapshot': return snap()
    if n=='browser_find': return '\n'.join(l for l in page().split('\n') if (a.get('text') or '').lower() in l.lower())
    if n=='browser_wait_for': return snap()
    if n=='browser_network_requests': return '1. [GET] http://shop.test/ => [200] OK\n2. [GET] http://shop.test/api/cart => [200] OK\n3. [GET] http://shop.test/api/offers => [404] Not Found'
    if n=='browser_console_messages': return '[ERROR] Failed to load resource: the server responded with a status of 404 (Not Found)'
    def sign():
        S['page']='/in' if S['form'].get('e3')=='kim' and S['form'].get('e4')=='demo' else '/no'; return snap()
    if n=='browser_type':
        S['form'][ref(a['target'])]=a['text']; return sign() if a.get('submit') and S['page'] in('/login','/no') else 'Typed.\n'+snap()
    if n=='browser_fill_form':
        for f in a['fields']: S['form'][ref(f['target'])]=f['value']
        return 'Filled.\n'+snap()
    if n=='browser_press_key': return sign() if a['key']=='Enter' and S['page'] in('/login','/no') else snap()
    if n=='browser_click':
        r=ref(a['target'])
        if S['page'] in('/login','/no') and r=='e5': return sign()
        if S['page']=='/' and r in('e3','e4'): S['page']={'e3':'/login','e4':'/settings'}[r]
        return snap()
    if n=='browser_select_option':
        if S['page']!='/settings' or ref(a['target'])!='e3': raise E('Element is not a <select> element')
        if a['values'][0].lower() not in('english','french','german'): raise E('did not find some options')
        S['lang']=a['values'][0].capitalize(); return snap()
    raise E('not supported here')
class H(http.server.BaseHTTPRequestHandler):
    protocol_version='HTTP/1.1'
    def log_message(self,*a): pass
    def out(self,o,c=200):
        b=json.dumps(o).encode() if o is not None else b''; self.send_response(c); self.send_header('Content-Type','application/json'); self.send_header('Content-Length',str(len(b))); self.end_headers(); self.wfile.write(b)
    def do_GET(self): self.out(None,405) if self.path!='/state' else self.out(S)
    def do_DELETE(self): self.out(None,405)
    def do_POST(self):
        global S
        b=self.rfile.read(int(self.headers.get('Content-Length',0)))
        if self.path=='/reset': S=new(); return self.out({})
        r=json.loads(b); i=r.get('id'); m=r.get('method'); n=self.path.strip('/')
        if i is None: return self.out(None,202)
        if m=='initialize': return self.out({"jsonrpc":"2.0","id":i,"result":{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":n,"version":"1"}}})
        if m=='tools/list': return self.out({"jsonrpc":"2.0","id":i,"result":{"tools":L[n]}})
        if m!='tools/call': return self.out({"jsonrpc":"2.0","id":i,"error":{"code":-32601,"message":"Method not found"}})
        t=r['params']['name']; a=r['params'].get('arguments') or {}; d=next((x for x in L[n] if x['name']==t),None); err=False
        try:
            e=bad(d['inputSchema'],a) if d else 'unknown tool '+t
            if e: raise E('MCP error -32602: Input validation error: '+e)
            x=globals()[n](t,a)
        except E as e: x,err=str(e),True
        except Exception as e: x,err='internal: '+repr(e),True
        S['log'].append([n,t,a,err]); self.out({"jsonrpc":"2.0","id":i,"result":{"content":[{"type":"text","text":x}],"isError":err}})
if __name__=='__main__':
    L.update({n:json.load(open(sys.argv[2]+'/'+n+'.json')) for n in ('files','github','browser')})
    http.server.ThreadingHTTPServer(('127.0.0.1',int(sys.argv[1])),H).serve_forever()
