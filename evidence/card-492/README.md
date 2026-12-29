# Card #492: Amazon Bedrock

The real program (tmux) against a stand-in of Bedrock written from AWS's public
documentation. There was **no AWS account**. `.txt` is the screen as text, `.ansi` with colours
(`cat` it). Paths are shortened to `/work`.

| Files | What they show |
| --- | --- |
| `01-model-list` | `/model` with AWS credentials only: the inference profiles of the region, newest first; no name is in the program |
| `02-a-turn` | an answer by way of the signed request and AWS's event stream |
| `03-no-access`, `04-clock` | an account without access to the model; a clock that is wrong |
| `05-signing-in`, `06-signed-in` | the session is over: `awsAuthRefresh` runs, its address and code are shown, the turn goes on |
| `07-signing-in`, `08-signed-in` | the same at 60 columns |
| `09-commands` | `-p`, `config providers`, `doctor`, and the sentences for quota, wrong region, an expired session and an unknown profile; no key is on the disk outside `~/.aws` |
