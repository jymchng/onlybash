kill $S; python3 -I $T/st.py $P $D/req & S=$!; sleep 1
mkdir -p $D/tmp; X="$X TMPDIR=$D/tmp"
p(){ echo "== -p $*"; (cd $D/proj; timeout 60 $X $BIN -p --permission-mode bypassPermissions "$@" 2>&1 | cut -c1-900); }
sch='{"type":"object","properties":{"a":{"type":"integer"}},"required":["a"]}'
p --output-format json --json-schema "$sch" 'PARENT late' | tr , '\n' | grep -E 'structured|result"|is_error|==|background|stopped'
p --output-format json --json-schema "$sch" 'PARENT early' | tr , '\n' | grep -E 'structured|result"|is_error|==|background|stopped'
echo "OUTSIDE-TEXT" > $D/out.txt; ln -s $D/out.txt $D/proj/link.txt; ln -s main.go $D/proj/inner.go; ln -s $D $D/proj/dirlink
p 'see @link.txt'; python3 -I $T/look.py $D/req OUTSIDE-TEXT 'a link to a place'
p 'see @dirlink/out.txt'; python3 -I $T/look.py $D/req OUTSIDE-TEXT 'a link to a place'
p 'see @inner.go'; python3 -I $T/look.py $D/req 'package main'
p --allowedTools "Read(/$D/out.txt)" 'see @link.txt'; python3 -I $T/look.py $D/req OUTSIDE-TEXT
p --allowedTools "Read(./link.txt)" 'see @link.txt'; python3 -I $T/look.py $D/req OUTSIDE-TEXT
python3 -I - $D/proj <<'P'
import zlib,struct,sys
d=sys.argv[1]
def c(t,b): return struct.pack('>I',len(b))+t+b+struct.pack('>I',zlib.crc32(t+b))
g=b'\x89PNG\r\n\x1a\n'+c(b'IHDR',struct.pack('>IIBBBBB',40,40,8,2,0,0,0))+c(b'IDAT',zlib.compress(b''.join(b'\0'+bytes([i*5,90,200]*40) for i in range(40))))+c(b'IEND',b'')
open(d+'/good.png','wb').write(g); open(d+'/cut.png','wb').write(g[:len(g)//2]); open(d+'/head.png','wb').write(g[:20])
b=bytearray(g); b[60]^=0xff; b[62]^=0xff; open(d+'/crc.png','wb').write(b); open(d+'/text.png','w').write('no picture')
P
for f in good cut head crc text; do for w in "see @$f.png" "view: $f.png"; do p "$w" | tail -1; python3 -I - $D/req <<'P'
import json,sys
r=[json.loads(l) for l in open(sys.argv[1])][-1]; a=json.dumps(r['messages']); print('   pictures in the request:',a.count('data:image'), '|', [str(m['content'])[-230:] for m in r['messages'] if m['role']=='tool' or '@' in str(m['content'])][-1:])
P
done; done
