# web.py send CODE|- STATE ID TEXT: signs in once, then sends a message to conversation ID through `onlybash web`; prints the answer.
import json, sys, urllib.request, urllib.error, uuid, time
code, state, sid, text = sys.argv[1:5]; base = 'http://127.0.0.1:8081'
def call(path, body=None, cookie='', key=''):
    h = {'X-OnlyBash-Web': key, 'Origin': base, 'Sec-Fetch-Site': 'same-origin'}
    if cookie: h['Cookie'] = cookie
    if body is not None: h['Content-Type'] = 'application/json'
    r = urllib.request.Request(base + path, None if body is None else json.dumps(body).encode(), h)
    try:
        with urllib.request.urlopen(r, timeout=60) as a: return a.status, a.read().decode(), a.headers.get('Set-Cookie', '')
    except urllib.error.HTTPError as e: return e.code, e.read().decode(), ''
    except Exception as e: return 0, repr(e), ''
if code != '-':
    st, b, c = call('/web/sign-in', {'code': code}, key='x'); json.dump({'cookie': c.split(';')[0], 'key': json.loads(b)['key']}, open(state, 'w'))
s = json.load(open(state)); t = time.time()
st, b, _ = call(f'/web/sessions/{sid}/send', {'text': text, 'id': uuid.uuid4().hex}, s['cookie'], s['key'])
print(f'browser: {text!r}: HTTP {st} after {time.time()-t:.0f} s {b[:200]}')
