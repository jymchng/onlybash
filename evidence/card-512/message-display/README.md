# A MessageDisplay hook

The built program in tmux at 100 and 60 columns, and with `-p`, with a stand-in
for the model. The hook takes asterisks and backquotes out and hides a made-up token.

* `while-*.txt`: the lines that are complete, while the answer is written.
* `done-*.txt`: the same look after the turn.
* `calls-100.txt`: what the hook got, one call for each batch of lines.
* `print-*.txt`: `-p` as text, JSON and stream-JSON; `calls-print-text.txt`: its one call.
