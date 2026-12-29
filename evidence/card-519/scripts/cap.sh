# cap.sh before|after: the captures of the evidence folder
O=ev/$1; mkdir -p $O
cat > m3.sh <<'X'
key g "/tasks"; sleep 1.5; for i in $(seq 16); do shot g | grep -q "❯ ● a0:" && break; tm send-keys -t g Down; sleep .3; done; tm send-keys -t g x; sleep 3; echo "== a0 stopped with x"; shot g | tail -22; tm send-keys -t g Escape; sleep 1
key g "/usage"; sleep 2; echo "== /usage"; shot g | sed -n '/^ *Session/,/^ *Turns/p'
X
for W in 100 60; do
 rm -rf w/w5${W}limit w/w5${W}none; timeout 130 bash w5.sh $W limit > $O/limit-$W.txt 2>&1;  MORE=m3.sh timeout 130 bash w5.sh $W none > $O/agents-$W.txt 2>&1; bash stop.sh >/dev/null 2>&1
done; echo done > $O/end
