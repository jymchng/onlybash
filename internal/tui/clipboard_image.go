package tui

// ctrl+v puts a picture from the clipboard into the prompt as an [Image #N]
// token (PRD-073). The system's own tools read it, so nothing is linked in.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/runtime"
)

const (
	// clipboardWait bounds one ctrl+v: a clipboard's owner may never answer.
	clipboardWait = 8 * time.Second
	// keptPictures bounds the pasted pictures a terminal remembers, so that
	// ↑ can send one again.
	keptPictures = 20
)

const noPicture = "There is no picture or text in the clipboard."

// clipboardSystem is how the clipboard is reached; tests have their own.
type clipboardSystem struct {
	goos   string
	getenv func(string) string
	look   func(string) (string, error)
	// run returns a tool's output, at most limit bytes of it.
	run func(ctx context.Context, limit int, name string, args ...string) ([]byte, error)
}

var systemClipboard = clipboardSystem{goos: goruntime.GOOS, getenv: os.Getenv, look: exec.LookPath, run: runTool}

func runTool(ctx context.Context, limit int, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	data, rerr := io.ReadAll(io.LimitReader(out, int64(limit)+1))
	if len(data) > limit {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, errTooLarge
	}
	return data, errors.Join(rerr, cmd.Wait())
}

// errIsText: a clipboard that also holds plain text is pasted as text, as
// before; a spreadsheet offers a picture of its cells as well.
var errIsText = errors.New("the clipboard holds text")

var errTooLarge = errs.Errorf("the picture is larger than %d bytes", runtime.MaxPictureBytes)

//go:noinline
func (c clipboardSystem) wsl() bool { return c.goos == "linux" && c.getenv("WSL_DISTRO_NAME") != "" }

//go:noinline
func (c clipboardSystem) has(tool string) bool { _, err := c.look(tool); return err == nil }

// pasteKey reports whether key pastes: ctrl+v, and alt+v on Windows and WSL,
// whose terminals keep ctrl+v for themselves (Claude Code's keys).
func (c clipboardSystem) pasteKey(key string) bool {
	return key == "ctrl+v" || key == "alt+v" && (c.goos == "windows" || c.wsl())
}

// picture reads a picture from the clipboard. Without one, why says what is
// in the way, for a person to read.
func (c clipboardSystem) picture(ctx context.Context) (data []byte, why string) {
	ssh := c.getenv("SSH_CONNECTION") != "" || c.getenv("SSH_TTY") != ""
	screen := c.getenv("WAYLAND_DISPLAY") != "" || c.getenv("DISPLAY") != ""
	if ssh && (c.goos != "linux" || !screen) {
		return nil, "This is an SSH session: the clipboard is on the other computer. Copy the picture here (scp) and paste its full path."
	}
	var err error
	switch {
	case c.goos == "windows":
		data, err = c.powershell(ctx)
	case c.goos == "darwin":
		data, err = c.mac(ctx)
	default:
		data, why, err = c.linux(ctx, screen)
		if len(data) == 0 && !errors.Is(err, errIsText) && c.wsl() && c.has("powershell.exe") {
			data, err = c.powershell(ctx)
			why = ""
		}
	}
	switch {
	case ctx.Err() != nil:
		return nil, "The clipboard did not answer."
	case errors.Is(err, errTooLarge):
		return nil, errTooLarge.Error() + ". Copy a smaller part of it."
	case why != "":
		return nil, why
	case err != nil || len(data) == 0:
		return nil, noPicture
	}
	return data, ""
}

// readScript prints the clipboard's picture as PNG in base64.
const readScript = `Add-Type -AssemblyName System.Windows.Forms,System.Drawing
if ([Windows.Forms.Clipboard]::ContainsText()) { exit }
$i = [Windows.Forms.Clipboard]::GetImage()
if ($i) { $m = New-Object IO.MemoryStream; $i.Save($m, [Drawing.Imaging.ImageFormat]::Png); [Convert]::ToBase64String($m.ToArray()) }`

func (c clipboardSystem) powershell(ctx context.Context) ([]byte, error) {
	out, err := c.run(ctx, runtime.MaxPictureBytes/3*4+64, "powershell.exe", "-NoProfile", "-NonInteractive", "-STA", "-Command", readScript)
	if err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(string(bytes.TrimSpace(out)))
}

func (c clipboardSystem) mac(ctx context.Context) ([]byte, error) {
	info, err := c.run(ctx, 1<<20, "osascript", "-e", "clipboard info")
	if err != nil {
		return nil, err
	}
	// A file copied in Finder also offers a picture: its icon.
	if s := string(info); strings.Contains(s, "furl") || !strings.Contains(s, "PNGf") && !strings.Contains(s, "TIFF") {
		return nil, nil
	}
	for _, t := range []string{"utf8", "ut16", "string", "Unicode text"} {
		if strings.Contains(string(info), t) {
			return nil, errIsText
		}
	}
	if c.has("pngpaste") {
		return c.run(ctx, runtime.MaxPictureBytes, "pngpaste", "-")
	}
	out, err := c.run(ctx, 2*runtime.MaxPictureBytes+64, "osascript", "-e", "the clipboard as «class PNGf»")
	if err != nil {
		return nil, err
	}
	// It prints «data PNGf89504E47…».
	_, digits, _ := strings.Cut(string(out), "PNGf")
	digits, _, _ = strings.Cut(digits, "»")
	return hex.DecodeString(digits)
}

// pictureTypes are the formats a model takes, in the order they are asked for.
var pictureTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}

func (c clipboardSystem) linux(ctx context.Context, screen bool) (data []byte, why string, err error) {
	tools := []struct{ name, pkg, env string }{{"wl-paste", "wl-clipboard", "WAYLAND_DISPLAY"}, {"xclip", "xclip", "DISPLAY"}}
	missing, found, other := "", false, ""
	for _, t := range tools {
		if c.getenv(t.env) == "" {
			continue
		}
		if !c.has(t.name) {
			if missing == "" {
				missing = t.pkg
			}
			continue
		}
		found = true
		list, get := []string{"--list-types"}, []string{"--no-newline", "--type"}
		if t.name == "xclip" {
			list, get = []string{"-selection", "clipboard", "-o", "-t", "TARGETS"}, []string{"-selection", "clipboard", "-o", "-t"}
		}
		out, lerr := c.run(ctx, 1<<20, t.name, list...)
		if lerr != nil {
			continue // an empty clipboard
		}
		types := strings.Fields(string(out))
		if slices.ContainsFunc(types, func(t string) bool {
			return strings.HasPrefix(t, "text/plain") || t == "UTF8_STRING" || t == "STRING" || t == "TEXT"
		}) {
			return nil, "", errIsText
		}
		for _, want := range pictureTypes {
			if slices.Contains(types, want) {
				data, err = c.run(ctx, runtime.MaxPictureBytes, t.name, append(get, want)...)
				return data, "", err
			}
		}
		for _, have := range types {
			if strings.HasPrefix(have, "image/") {
				other = have
			}
		}
	}
	switch {
	case other != "":
		return nil, "The picture in the clipboard is " + other + "; PNG, JPEG, GIF and WebP work.", nil
	case !found && missing != "" && !c.wsl():
		return nil, "Pasting a picture needs " + missing + ": " + c.install(missing), nil
	case !screen && !c.wsl():
		return nil, "There is no desktop here, so there is no clipboard. Write the picture's full path instead.", nil
	}
	return nil, "", nil
}

// install is the command that installs pkg on this system.
func (c clipboardSystem) install(pkg string) string {
	for _, m := range []struct{ tool, line string }{
		{"apt-get", "sudo apt install "}, {"dnf", "sudo dnf install "}, {"pacman", "sudo pacman -S "},
		{"zypper", "sudo zypper install "}, {"apk", "sudo apk add "}, {"nix-env", "nix-env -iA nixpkgs."},
	} {
		if c.has(m.tool) {
			return m.line + pkg
		}
	}
	return "install it with your package manager"
}

// clipboardMsg is what ctrl+v found: a picture, a text, or why there is none.
type clipboardMsg struct {
	picture []byte
	text    string
	why     string
	// before is the row up to the cursor when the key was pressed.
	before string
}

// pasteClipboard is ctrl+v: the clipboard's picture, else its text.
func (m *model) pasteClipboard() tea.Cmd {
	if m.pasting {
		return nil
	}
	m.pasting = true
	m.toast, m.toastUntil = i18n.T("Pasting…"), time.Now().Add(clipboardWait)
	rs := []rune(m.input.Value())
	before := string(rs[:min(m.input.Position(), len(rs))])
	sys, remote := systemClipboard, m.opts.RemoteServer
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), clipboardWait)
		defer cancel()
		msg := clipboardMsg{before: before}
		if msg.picture, msg.why = sys.picture(ctx); msg.picture != nil {
			if err := runtime.CheckImage(msg.picture); err != nil {
				msg.picture, msg.why = nil, i18n.F("The picture cannot be sent: %s.", err)
			} else if remote {
				msg.picture, msg.why = nil, i18n.T("A picture can be pasted only when OnlyBash's daemon runs on this computer. Copy it there and paste its full path.")
			}
			return msg
		}
		if text, err := readClipboard(); err == nil && text != "" {
			msg.text = text
		}
		return msg
	}
}

// pictureNotice shows why above the prompt, or in the conversation when one
// row would cut it: its end says what to do.
func (m *model) pictureNotice(why string) {
	if m.width > 0 && utf8.RuneCountInString(why) > m.width-2 {
		m.history = append(m.history, m.errorLine(why))
		return
	}
	m.toast, m.toastUntil = why, time.Now().Add(8*time.Second)
}

func (m *model) applyClipboard(msg clipboardMsg) tea.Cmd {
	m.pasting = false
	m.toast = ""
	switch {
	case msg.text != "":
		m.notePaste(normalizePaste(msg.text))
		return m.typeText([]rune(msg.text))
	case msg.picture != nil && m.shellMode:
		msg.why = i18n.T("A shell command takes no picture.")
		fallthrough
	case msg.picture == nil:
		m.pictureNotice(msg.why)
		return nil
	}
	if m.pictures == nil {
		m.pictures = map[int][]byte{}
	}
	m.pictureSeq++
	m.pictures[m.pictureSeq] = msg.picture
	delete(m.pictures, m.pictureSeq-keptPictures)
	// Where the cursor was: more may have been typed meanwhile.
	v, at := m.input.Value(), m.input.Position()
	rest, ok := strings.CutPrefix(v, msg.before)
	if !ok {
		rs := []rune(v)
		at = min(at, len(rs))
		msg.before, rest = string(rs[:at]), string(rs[at:])
	}
	m.setLiveLine(msg.before+imageToken(m.pictureSeq), rest)
	m.input.SetCursor(m.input.Position() + max(0, at-utf8.RuneCountInString(msg.before)))
	return nil
}

var imageTokenRE = lazyregexp.New(`\[Image #(\d+)\]`)

//go:noinline
func imageToken(id int) string { return fmt.Sprintf("[Image #%d]", id) }

// picturesIn are the ids of the pasted pictures whose tokens are in text. A
// token typed by hand, with no picture behind it, is text.
func (m *model) picturesIn(text string) []int {
	var ids []int
	for _, sub := range imageTokenRE.FindAllStringSubmatch(text, -1) {
		if id, err := strconv.Atoi(sub[1]); err == nil && id > 0 && id <= m.pictureSeq && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// takesPictures says why a command cannot be given the pictures in args.
func (m *model) takesPictures(name, args string) error {
	if len(m.picturesIn(args)) == 0 || name == "/plan" || slices.ContainsFunc(m.skillCmds, func(c slashCommand) bool { return c.Name == name }) {
		return nil
	}
	return errs.Errorf("%s takes no picture; delete the %s token, or send it as a prompt", name, imageToken(m.picturesIn(args)[0]))
}

// handOver writes the pictures of a prompt where the daemon takes them from,
// after it has made sure that the model can see. It returns the files' names,
// one per line. The daemon deletes them; undo does if it was never told.
func handOver(ctx context.Context, c *client.Client, session, agent string, ids []int, pictures [][]byte) (names string, undo func(), err error) {
	undo = func() {}
	for i, data := range pictures {
		if data == nil {
			return "", undo, errs.Errorf("%s is no longer kept; paste it again", imageToken(ids[i]))
		}
	}
	if name := blindModel(ctx, c, session, agent); name != "" {
		return "", undo, errs.Errorf("the model %s cannot see pictures, so nothing was sent; choose another with /model, or press ↑ and delete %s", name, imageToken(ids[0]))
	}
	return keepPictures(pictures)
}

// keepPictures is the writing part of handOver.
func keepPictures(pictures [][]byte) (names string, undo func(), err error) {
	dir := config.PastedImagesDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", func() {}, errs.Errorf("keep the pasted picture: %w", err)
	}
	config.SweepPastedImages()
	var made []string
	undo = func() {
		for _, n := range made {
			_ = os.Remove(filepath.Join(dir, n))
		}
	}
	for _, data := range pictures {
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			undo()
			return "", undo, err
		}
		name := hex.EncodeToString(b)
		made = append(made, name)
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			undo()
			return "", undo, errs.Errorf("keep the pasted picture: %w", err)
		}
	}
	return strings.Join(made, "\n"), undo, nil
}

// blindModel is the conversation's model when it is known to take no
// pictures, else "". Not knowing is no reason to hold a prompt back: a
// refusal is handled when it comes (PRD-073, section 5).
func blindModel(ctx context.Context, c *client.Client, session, agent string) string {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	provider, name := conversationModel(ctx, c, session, agent)
	cat, err := c.FindModels(ctx, "off")
	if err != nil {
		return ""
	}
	if provider == "" {
		provider = cat.Provider
	}
	if name == "" && provider == cat.Provider {
		name = cat.Model
	}
	for _, p := range cat.Providers {
		if p.Name == provider && slices.Contains(p.NoVision, name) {
			return name
		}
	}
	return ""
}

// conversationModel is the model the next turn runs on, as the server says.
func conversationModel(ctx context.Context, c *client.Client, session, agent string) (provider, name string) {
	if session != "" {
		if s, err := c.GetSession(ctx, session); err == nil {
			provider, name = s.Provider, s.Model
		}
	}
	if name == "" && agent != "" {
		if ag, err := c.GetAgent(ctx, agent); err == nil {
			provider, name = ag.Provider, ag.Model
		}
	}
	return provider, name
}
