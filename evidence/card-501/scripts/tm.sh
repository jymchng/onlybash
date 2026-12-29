# tm.sh: helpers for terminals. tmux server ob-501.
. /data/workspace/wt/tmp-501/env.sh
tm() { tmux -L ob-501 -f /dev/null "$@"; }
open() { n=$1; w=$2; shift 2; tm new-session -d -s $n -x $w -y ${LINES_:-40} "cd $D/repo && env -i PATH=$D/home/.local/bin:/usr/bin:/bin TERM=xterm-256color LANG=C.UTF-8 HOME=$D/home ONLYBASH_HOME=$D/ob ONLYBASH_SOCKET_DIR=$D/sock GIT_CONFIG_GLOBAL=/dev/null HTTPS_PROXY=http://127.0.0.1:$PP SSL_CERT_FILE=$T/ca.pem $EX $*; sleep 1000"; }
key() { n=$1; shift; tm send-keys -t $n -l "$*"; sleep .4; tm send-keys -t $n Enter; }
shot() { tm capture-pane -p -t $1 | sed 's/[ ]*$//' | cat -s; }
trust() { tm send-keys -t $1 Down; sleep .4; tm send-keys -t $1 Enter; sleep 3; }
