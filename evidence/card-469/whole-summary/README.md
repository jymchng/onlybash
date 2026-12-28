# A request that is too long, with a real model

The built program with a real model behind a proxy that writes down each request; a throwaway project and home. The path of the folder is replaced by `/tmp/demo`. Card #469.

The proxy refuses a request above a size as Anthropic does, with
"prompt is too long: N tokens > M maximum" and HTTP 400.

* `too-long.txt`: with `-p` (limit 11,500), in a subagent, and on the fallback model
  `gw-small` (limit 11,000) while `gw-big` answers 529. Each time the conversation
  is summarised once (`"trigger": "overflow"`), sent again and answered.
* The unit tests of this pull request show what happens to a summary that is cut
  off; no reply of the real model reached the limit (its summaries had 692 to
  2,672 tokens).
