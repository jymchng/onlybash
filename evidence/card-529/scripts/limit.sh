# /rate-limit-options: a wait is ended and started again by hand.
for W in 100 60; do open; say "I am limited by the rate"; cap 1-waits; key Escape; cap 2-cancelled; say "/rate-limit-options"; cap 3-menu; key Enter; cap 4-waits-again; say "/rate-limit-options"; cap 5-menu-while-waiting; key Escape; P=1 say "/exit"; done
