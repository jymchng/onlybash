# Card #483, number 4: a schema that the OpenAI API refuses does not stop every request

`walk.sh BIN part4.sh COLUMNS SHOTS` in a throwaway home: the branch in `100` and `60` (columns), and in `before-100` a build of dev that has another
part of this card (number 2) but not this one. `odd.py` is an MCP server whose tools have a list without `items`, `anyOf` at the root, no
`properties`, and a schema of the type `string`. `api.py strict` is a stand-in that refuses them in the words that people report from the OpenAI API.
The API itself was not asked. The base URL is written `localhost.` because a provider on this computer is given every tool as it is.

| | Before | After |
| --- | --- | --- |
| 01 `hello` | error 400 | an answer |
| 02, 03 a call of the tool with `anyOf` and of the one with the list | error 400 | the server gets the arguments |
| 04, 05 `/mcp` | names the tool as a problem only for the Anthropic API | the tool that is left out, for both APIs, with the reason |
