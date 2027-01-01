# pictures and files; HB may be an older program
python3 - $D/home/.onlybash/settings.json http://127.0.0.1:$Q $D/there/proj $TOK <<'P'
import json,sys
p=sys.argv[1]; d=json.load(open(p)); d['remoteHosts']={'gpu':{'url':sys.argv[2],'token':sys.argv[4],'allowSpawn':True,'defaultProjectDir':sys.argv[3]}}; d['permissions']={'deny':['Read(./secrets/**)']}; json.dump(d,open(p,'w'))
P
q remote test gpu | head -3
q -p --permission-mode bypassPermissions 'tool: spawn_session {"prompt":"hello from here","host":"gpu","name":"demo","notify":false}' | cut -c1-200
F="$D/proj/plan (new).txt"; printf 'The plan is to ship on Friday.\n' > "$F"
mkdir -p $D/bin $D/proj/secrets; echo pw > $D/proj/secrets/db.txt; ln -s "$F" $D/proj/notes.txt
python3 - $D/pic.png <<'P'
import struct,sys,zlib
def c(t,d): return struct.pack('>I',len(d))+t+d+struct.pack('>I',zlib.crc32(t+d))
open(sys.argv[1],'wb').write(b'\x89PNG\r\n\x1a\n'+c(b'IHDR',struct.pack('>IIBBBBB',64,64,8,2,0,0,0))+c(b'IDAT',zlib.compress((b'\0'+b'\x20\x90\xd0'*64)*64))+c(b'IEND',b''))
P
printf '#!/bin/sh\ncase "$*" in *TARGETS*) echo image/png;; *) cat %s;; esac\n' $D/pic.png > $D/bin/xclip; chmod +x $D/bin/xclip
X="${X/PATH=/PATH=$D/bin:} DISPLAY=:97"
clear(){ t send-keys -t a C-u; sleep .5; }
open attach gpu:demo; wait_for "for agents" 100; sleep 1
t send-keys -t a C-v; sleep 3; see "${PRE}01-picture-pasted"
s "What is in the picture? "; sleep 5
paste "'$F'"; sleep 2; [ -n "$PRE" ] || see 02-the-file-before-enter
s " what does it say?"; sleep 5; see "${PRE}03-picture-and-file-sent"
if [ -z "$PRE" ]; then
  s "run: cat $D/there/.onlybash/received/*/plan*"; sleep 5; see 04-the-agent-reads-it
  paste "$D/proj/notes.txt"; sleep 2; see 05-a-link-says-where-it-leads; clear
  paste "$D/proj/secrets/db.txt"; sleep 2; see 06-a-deny-rule-keeps-it-here; clear
  paste "/proc/self/environ"; sleep 2; see 07-system-files-stay-here; clear
  paste "'$F'"; sleep 2; echo changed > "$F"; s " and now?"; sleep 5; see 08-changed-after-it-was-shown
  t send-keys -t a -l "read $D/proj/notes.txt"; sleep 1; t send-keys -t a Enter; sleep 5; see 09-a-typed-path-is-text
  paste "$D/home/.onlybash/settings.json"; sleep 2; see 10-onlybashs-own-files-stay-here; clear
  mkdir -p $D/home/.ssh; echo key > $D/home/.ssh/id_rsa; echo public > $D/home/.ssh/id_rsa.pub
  python3 -c 'import json,sys; p=sys.argv[1]; d=json.load(open(p)); d["sandbox"]={"mode":"workspace-write"}; json.dump(d,open(p,"w"))' $D/home/.onlybash/settings.json
  paste "$D/home/.ssh/id_rsa"; sleep 2; clear; paste "$D/home/.ssh/id_rsa.pub"; sleep 2; see 11-with-the-sandbox-on-a-private-key-stays-here; clear
fi
echo "── there:"; (cd $D/there/.onlybash; find received pasted sessions -type f 2>/dev/null | grep 'received\|pasted\|image')
