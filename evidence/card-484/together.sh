#!/bin/bash
# together.sh BINARY WORKDIR SHOTS phone|desk [proxy]: the built program in tmux, with a stand-in for the model, and the
# page of `onlybash web` in Chromium: together.mjs. PLAYWRIGHT=path/to/playwright-core/index.mjs. With "proxy", nginx
# (docker, nginx:alpine-slim) stands in front with TLS. NEXT=another build: the program is replaced by it on the way.
# Nothing is left running.
# The cleanup stops every process whose ONLYBASH_HOME is inside WORKDIR, which is made anew.
[ $# -ge 4 ] && [ -f "$1" ] && [ -n "$2" ] || { echo "usage: together.sh BINARY WORKDIR SHOTS phone|desk [proxy]" >&2; exit 2; }
D=$(realpath -m -- "$2"); [[ "$D" =~ ^/[A-Za-z0-9._/-]+/[A-Za-z0-9._-]+$ ]] && [[ "$HOME/" != "$D"/* ]] && { [ ! -e "$D" ] || [ -d "$D/home/.onlybash" -a -d "$D/proj" ]; } || { echo "together.sh: $D is no folder for this" >&2; exit 2; }
HERE=$(cd "$(dirname "$0")" && pwd); SHOTS=$3; WHICH=$4; L=ob-484; P=$((20000+RANDOM%20000)); W=$((P+1)); S=$((P+2))
rm -rf "$D"; mkdir -p "$D/home/.onlybash" "$D/proj" "$SHOTS"; cp "$1" "$D/onlybash"; cd "$D/proj"; git init -q
git checkout -q -b "x<script>document.title='owned'</script>"; echo '# demo' > README.md
cat > "$D/home/.onlybash/settings.json" <<J
{"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:$P/v1","model":"standin-1"}},
 "mcpServers":{"door":{"command":"python3","args":["-I","$HERE/door.py"]}},
 "hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"sh $D/hook.sh"}]}]}}
J
cat > "$D/hook.sh" <<J
[ ! -e "$D/yes" ] || echo '{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"allow"}}'
J
python3 -I "$HERE/model.py" $P "$HERE/attack.md" & MODEL=$!
X="env -i PATH=$PATH TERM=xterm-256color LANG=C.UTF-8 HOME=$D/home ONLYBASH_HOME=$D/home/.onlybash"
t(){ tmux -L $L "$@"; }
end(){ $X "$D/onlybash" stop >/dev/null 2>&1; t kill-server 2>/dev/null; kill $MODEL 2>/dev/null; docker rm -f ob-card-484 >/dev/null 2>&1
  for p in $(grep -lz "^ONLYBASH_HOME=$D/" /proc/[0-9]*/environ 2>/dev/null | cut -d/ -f3); do kill $p 2>/dev/null; done; rm -f "$D/onlybash"; }
trap end EXIT
H=$($X "$D/onlybash" hooks list | sed -n 's/^Hash: //p' | head -1); $X "$D/onlybash" hooks approve --user --hash "$H" >/dev/null || exit 1
ARGS="--addr 127.0.0.1:$W"; BASE=http://127.0.0.1:$W
if [ "$5" = proxy ]; then
  BASE=https://onlybash.test:$S; ARGS="$ARGS --behind-proxy $BASE"
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 -subj /CN=onlybash.test -keyout "$D/key.pem" -out "$D/cert.pem" 2>/dev/null; chmod 644 "$D/key.pem"
  # The part in "location" is the one of docs/web.md.
  cat > "$D/nginx.conf" <<J
events {}
http { access_log off; server {
  listen 127.0.0.1:$S ssl; http2 on; server_name onlybash.test;
  ssl_certificate /c/cert.pem; ssl_certificate_key /c/key.pem;
  location / { proxy_pass http://127.0.0.1:$W; proxy_set_header Host \$http_host; }
} }
J
  docker run -d --name ob-card-484 --network host -v "$D/nginx.conf:/etc/nginx/nginx.conf:ro" -v "$D/cert.pem:/c/cert.pem:ro" -v "$D/key.pem:/c/key.pem:ro" nginx:alpine-slim >/dev/null || exit 1
fi
t -f /dev/null new-session -d -x 100 -y 40 "$X $D/onlybash --permission-mode manual; sleep 600"
t new-window -d "$X bash --norc"; t new-window -d "$X bash --norc"
for w in 1 2; do t send-keys -t $w "PS1='\$ '; PATH=$D:\$PATH; clear" Enter; done
for i in $(seq 50); do t capture-pane -p -t 0 | grep -q 'I trust' && break; sleep .2; done; sleep 1; t send-keys -t 0 Down; sleep .3; t send-keys -t 0 Enter
t send-keys -t 1 "onlybash web $ARGS" Enter
BASE=$BASE TMUX_L=$L BIN="$D/onlybash" PROJ="$D/proj" NEXT=$NEXT WEBARGS="$ARGS" node "$HERE/together.mjs" "$SHOTS" "$WHICH"
