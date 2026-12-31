exec 2>&1 </dev/null; c(){ grep -av 'Tip\|^$' | tail -${1:-1} | cut -c1-260; }
set_ ',"permissions":{"deny":["Bash(git push *)"]}'
for N in 2 100 200 300 400; do n $N lines; python3 -Ic 'import json,sys; b="cat <<'"'"'EOF'"'"' > long.txt\n"+"git push origin main is only text\n"*int(sys.argv[1])+"EOF\nwc -c long.txt"; print("calls: "+json.dumps([["bash",{"command":b}]]))' $N > $D/q; $O -p "$(cat $D/q)" $Y | c; done; set_
n variable in manual mode; $O -p 'run: ls' --permission-mode manual | c;  $O -p 'run: X=1; ls' --permission-mode manual | c; $O -p 'run: X=1 && ls' --permission-mode manual | c
