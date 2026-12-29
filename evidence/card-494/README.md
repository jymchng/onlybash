# Card #494: the browser UI in every browser

* `next.md`: what a person on a phone misses next, in what order. A proposal; nothing of it is built.
* `TestAlwaysSaysThatItLoads-01-slow.png`: the server does not answer the sign-in. Before, the page said "Signing in…" and no more.
* `TestFilesThatDoNotCome-01-did-not-load.png`: a file of the page does not come, after three tries. Before, the page stayed empty.
* `TestSignOutThatFails-01-still-signed-in.png`: a sign-out that the server could not write down. Before, the page said "You are signed out".
* `firefox-second-tap.png`, `webkit-second-tap.png`: a permission request at 390 px in the two other browsers.
* `walk-firefox.txt`, `walk-webkit.txt`: the walk of `evidence/card-484/together.mjs` with Playwright's Firefox 162 and WebKit 27.2
  on Linux, by hand, once, with another browser started in `together.mjs`. For each picture
  in WebKit Playwright puts a style of its own into the page, which the policy refuses with a message (an empty page with the same
  policy shows the same); the walk leaves out that one message per picture. WebKit on Linux is not Safari on an iPhone. The walk in
  Firefox was made before the change to signing out.

The walk in Chrome runs in CI: `TestBrowserUI` in `test/e2e`.

The empty page of card #484 (1 of about 22 sign-ins) did not come again by itself. What was found by holding back one file at a
time: the first word on the page waited for the style sheet and for a chain of ten scripts, and a script that failed said nothing.
