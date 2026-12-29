# pictures and files; HB may be an older program
python3 - $D/home/.onlybash/settings.json http://127.0.0.1:$Q $D/there/proj $TOK <<'P'
import json,sys
p=sys.argv[1]; d=json.load(open(p)); d['remoteHosts']={'gpu':{'url':sys.argv[2],'token':sys.argv[4],'allowSpawn':True,'defaultProjectDir':sys.argv[3]}}; json.dump(d,open(p,'w'))
P
q remote test gpu | head -3
q -p --permission-mode bypassPermissions 'tool: spawn_session {"prompt":"hello from here","host":"gpu","name":"demo","notify":false}' | cut -c1-200
printf 'The plan is to ship on Friday.\n' > "$D/proj/plan (new).txt"
mkdir -p $D/bin; python3 - $D/pic.png <<'P'
import struct,sys,zlib
def c(t,d): return struct.pack('>I',len(d))+t+d+struct.pack('>I',zlib.crc32(t+d))
open(sys.argv[1],'wb').write(b'\x89PNG\r\n\x1a\n'+c(b'IHDR',struct.pack('>IIBBBBB',64,64,8,2,0,0,0))+c(b'IDAT',zlib.compress((b'\0'+b'\x20\x90\xd0'*64)*64))+c(b'IEND',b''))
P
printf '#!/bin/sh\ncase "$*" in *TARGETS*) echo image/png;; *) cat %s;; esac\n' $D/pic.png > $D/bin/xclip; chmod +x $D/bin/xclip
X="${X/PATH=/PATH=$D/bin:} DISPLAY=:97"
open attach gpu:demo; wait_for "for agents" 100; sleep 1
t send-keys -t a C-v; sleep 3; see "${PRE}01-picture-pasted"
s "What is in the picture? "; sleep 5
paste "'$D/proj/plan (new).txt'"; s " what does it say?"; sleep 5; see "${PRE}02-picture-and-file-sent"
echo "── there:"; (cd $D/there/.onlybash; find received pasted sessions -type f 2>/dev/null | grep 'received\|pasted\|image')
[ -n "$PRE" ] || s "run: cat $D/there/.onlybash/received/*/plan*"; [ -n "$PRE" ] || sleep 5; [ -n "$PRE" ] || see "${PRE}03-the-agent-reads-it"
