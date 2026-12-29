# Installing and updating OnlyBash on a host (card #508)

A throwaway container reached over SSH, a stand-in model, and a local folder with the archives,
the checksums and the real `install.sh` in place of the network (`curl` in the container gives the
files of that folder). The test bench is that of `evidence/card-498-attach`.

| File | What it shows |
|---|---|
| `01-install.txt` | `onlybash remote add gpu --ssh gpu --install`, then `remote test`: the installer of the pinned version runs there, checks the checksum, and the host is ready in 4.7 s. The three addresses are what it asked for |
| `02-update-in-a-turn.txt` | the whole run: v0.8.902 is installed there while a turn of v0.8.901 runs |
| `03-after-the-turn` | the turn ended with its answer, a message sent into it with `onlybash msg` was read, and then the daemon there switched |
| `04-the-next-prompt` | the open terminal goes on with v0.8.902 there |
| `before.txt` | the end of the same run before the change: `gpu` stays on v0.8.901, also after this computer connects anew |

The pictures are there as `.txt` and `.ansi`, 100 and 60 columns wide.
