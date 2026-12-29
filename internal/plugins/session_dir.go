package plugins

// What --plugin-dir takes besides a plugin's folder, as Claude Code's
// documentation has it: a .zip of one, and a folder that holds several.

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
)

// archiveKept is how long an unpacked archive stays after it was last given.
const archiveKept = 30 * 24 * time.Hour

// SessionDirs are the plugin folders that a --plugin-dir names. A .zip is
// unpacked below cache, in a folder named after its content: a conversation
// that is resumed later finds it there.
func SessionDirs(given, cache string) ([]string, error) {
	info, err := os.Stat(given)
	switch {
	case err != nil:
		return nil, errs.Errorf("%s: no such folder or .zip archive", given)
	case info.IsDir():
		return severalPlugins(given), nil
	case !strings.EqualFold(filepath.Ext(given), ".zip"):
		return nil, errs.Errorf("%s is neither a folder nor a .zip archive", given)
	case info.Size() > MaxBytes:
		return nil, errs.Errorf("%s is larger than %d MiB", given, MaxBytes>>20)
	}
	if err := folderName(archiveName(given)); err != nil {
		return nil, errs.Errorf("%s: %w", given, err)
	}
	dir, err := unzip(given, cache)
	if err != nil {
		return nil, errs.Errorf("%s: %w", given, err)
	}
	return severalPlugins(dir), nil
}

// parts are what makes a folder a plugin.
var parts = []string{".claude-plugin", ".codex-plugin", portableManifest, "skills", "commands", "agents", "hooks", "output-styles", "workflows", "themes", "monitors", "bin",
	"SKILL.md", ".mcp.json", ".lsp.json"}

// severalPlugins are the plugins in the folders of dir, or dir itself when it
// is one, or holds none.
func severalPlugins(dir string) []string {
	has := func(p ...string) bool {
		_, err := os.Stat(filepath.Join(append([]string{dir}, p...)...))
		return err == nil
	}
	if slices.ContainsFunc(parts, func(p string) bool { return has(p) }) {
		return []string{dir}
	}
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		if n := e.Name(); !strings.HasPrefix(n, ".") && (has(n, filepath.FromSlash(claudeManifest)) || has(n, filepath.FromSlash(codexManifest))) {
			out = append(out, filepath.Join(dir, n))
		}
	}
	if out == nil {
		return []string{dir}
	}
	return out
}

// archiveName is the folder an archive is unpacked in, and the plugin's name
// when it says none.
func archiveName(archive string) string {
	return strings.TrimSuffix(filepath.Base(archive), filepath.Ext(archive))
}

// folderName refuses what names no folder of its own: "", "." and ".." would be
// the cache itself or the folder above, taken for the unpacked plugin. What
// Windows reads as a device or as another name is refused everywhere, so that
// an archive works on every system or on none.
func folderName(name string) error {
	device, _, _ := strings.Cut(strings.ToUpper(name), ".")
	device = strings.TrimRight(device, " ")
	number := strings.TrimPrefix(strings.TrimPrefix(device, "COM"), "LPT")
	switch {
	case strings.Trim(name, ". ") == "":
		return errs.Errorf("the archive's name without .zip is the name of the plugin's folder, and %q cannot be one: rename the archive", name)
	case strings.HasSuffix(name, "."), strings.HasSuffix(name, " "):
		return errs.Errorf("the archive's name without .zip is the name of the plugin's folder, and %q ends with a dot or a space, which Windows drops: rename the archive", name)
	case slices.Contains([]string{"CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$"}, device),
		number != device && slices.Contains([]string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "¹", "²", "³"}, number),
		!filepath.IsLocal(name):
		return errs.Errorf("the archive's name without .zip is the name of the plugin's folder, and %q is a device on Windows: rename the archive", name)
	}
	return nil
}

// unzip unpacks the archive once and returns the folder with its content. Only
// plain files and folders are taken, and none outside that folder.
func unzip(archive, cache string) (string, error) {
	f, err := os.Open(archive)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	size, err := io.Copy(h, io.LimitReader(f, MaxBytes+1))
	if err != nil {
		return "", err
	}
	name := archiveName(archive)
	top := filepath.Join(cache, hex.EncodeToString(h.Sum(nil))[:24])
	dir := filepath.Join(top, name)
	if _, err := os.Stat(dir); err != nil {
		zr, err := zip.NewReader(f, size)
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(cache, 0o700); err != nil {
			return "", err
		}
		tmp, err := os.MkdirTemp(cache, ".new-")
		if err != nil {
			return "", err
		}
		defer func() { _ = os.RemoveAll(tmp) }()
		if err := unpackAll(zr, filepath.Join(tmp, name)); err != nil {
			return "", err
		}
		// Another start may have been quicker: then its folder stays.
		if err := os.MkdirAll(top, 0o700); err != nil {
			return "", err
		}
		if err := disk.Rename(filepath.Join(tmp, name), dir); err != nil {
			if _, there := os.Stat(dir); there != nil {
				return "", err
			}
		}
	}
	now := time.Now()
	_ = os.Chtimes(top, now, now)
	dropOldArchives(cache, now)
	return onlyFolder(dir), nil
}

func unpackAll(zr *zip.Reader, dir string) error {
	return unpackInto(zr, dir, &room{files: MaxFiles, bytes: MaxBytes})
}

// room is what may still be unpacked.
type room struct {
	files int
	bytes int64
}

func unpackInto(zr *zip.Reader, dir string, left *room) error {
	if left.files -= len(zr.File); left.files < 0 {
		return errs.Errorf("more than %d files", MaxFiles)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	for _, f := range zr.File {
		p := path.Clean(strings.ReplaceAll(f.Name, "\\", "/"))
		if !filepath.IsLocal(filepath.FromSlash(p)) {
			return errs.Errorf("%q leads out of the archive", f.Name)
		}
		mode := f.Mode()
		if mode.IsDir() || strings.HasSuffix(f.Name, "/") {
			if err := root.MkdirAll(filepath.FromSlash(p), 0o700); err != nil {
				return err
			}
			continue
		}
		if !mode.IsRegular() {
			continue // a link: a plugin's folder is read without them, too
		}
		if err := root.MkdirAll(filepath.FromSlash(path.Dir(p)), 0o700); err != nil {
			return err
		}
		n, err := unpackFile(root, f, filepath.FromSlash(p), 0o600|mode.Perm()&0o100, max(left.bytes, 0))
		left.bytes -= n
		if err != nil {
			return err
		}
	}
	return nil
}

func unpackFile(root *os.Root, f *zip.File, to string, mode os.FileMode, left int64) (int64, error) {
	in, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer func() { _ = in.Close() }()
	out, err := root.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, io.LimitReader(in, left+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > left {
		err = errs.Errorf("more than %d MiB unpacked", MaxBytes>>20)
	}
	return n, err
}

// onlyFolder goes into the one folder that many archives hold.
func onlyFolder(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || !entries[0].IsDir() || slices.Contains(parts, entries[0].Name()) {
		return dir
	}
	return filepath.Join(dir, entries[0].Name())
}

func dropOldArchives(cache string, now time.Time) {
	entries, _ := os.ReadDir(cache)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && now.Sub(info.ModTime()) > archiveKept {
			_ = os.RemoveAll(filepath.Join(cache, e.Name()))
		}
	}
}
