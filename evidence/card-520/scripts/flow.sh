for W in 100 60; do
 open; P=4 say "run the flow"; cap 0-question; key Enter; sleep 5
 P=2 say "/workflows"; cap 1-run; key Enter; key Down; P=2 key Enter; cap 2-agent; P=1 key Enter; cap 3-whole; key j; key j; cap 4-scrolled
 key Left; key Up; P=2 key Enter; sleep 4; cap 5-ended-agent
done
