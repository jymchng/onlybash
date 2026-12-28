package web

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
)

const (
	codeLife   = 5 * time.Minute
	deviceIdle = 7 * 24 * time.Hour
	deviceLife = 30 * 24 * time.Hour
	maxDevices = 50
	maxCodes   = 20
	// seenEvery is how exactly the file tells when a device was last used.
	seenEvery = 10 * time.Minute
)

// Devices are the browsers that are signed in, and the codes that let one
// more in, in a file that `onlybash web` and `onlybash web devices` share. It
// has hashes only: who reads it cannot sign in with it.
type Devices struct {
	path string
	now  func() time.Time

	mu    sync.Mutex
	file  devicesFile
	stamp fs.FileInfo // of the file that was read
}

// Device is one browser that is signed in.
type Device struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Cookie  string    `json:"cookie"` // SHA-256, as Key
	Key     string    `json:"key"`
	Created time.Time `json:"created"`
	Seen    time.Time `json:"seen"`
}

type code struct {
	Hash    string    `json:"hash"`
	Expires time.Time `json:"expires"`
}

type devicesFile struct {
	Codes   []code   `json:"codes,omitempty"`
	Devices []Device `json:"devices,omitempty"`
	// Address is where the server that was started last is reached.
	Address string `json:"address,omitempty"`
}

// OpenDevices is the list kept below home, OnlyBash's folder.
func OpenDevices(home string) *Devices {
	return &Devices{path: filepath.Join(home, "web", "devices.json"), now: time.Now}
}

func (d *Devices) over(v *Device, now time.Time) bool {
	return now.Sub(v.Seen) > deviceIdle || now.Sub(v.Created) > deviceLife
}

// secret is 160 random bits.
func secret() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b) // it does not fail: crypto/rand ends the program instead
	return base32.StdEncoding.EncodeToString(b)
}

func hashed(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func same(hash, s string) bool {
	return subtle.ConstantTimeCompare([]byte(hash), []byte(hashed(s))) == 1
}

// load reads the file when it changed. The caller holds mu.
func (d *Devices) load() error {
	fi, err := os.Stat(d.path)
	if errors.Is(err, fs.ErrNotExist) {
		d.file, d.stamp = devicesFile{}, nil
		return nil
	}
	if err == nil && d.stamp != nil && os.SameFile(fi, d.stamp) && fi.ModTime().Equal(d.stamp.ModTime()) && fi.Size() == d.stamp.Size() {
		return nil
	}
	var b []byte
	if err == nil {
		b, err = disk.ReadRegular(d.path, 1<<20)
	}
	var f devicesFile
	if err == nil {
		err = json.Unmarshal(b, &f)
	}
	if err != nil {
		d.file, d.stamp = devicesFile{}, nil // nobody is signed in by a file that cannot be read
		return errs.Errorf("the list of devices: %w", err)
	}
	d.file, d.stamp = f, fi
	return nil
}

// change applies fn to what the file says now, alone among all processes.
func (d *Devices) change(fn func(f *devicesFile, now time.Time) error) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(d.path), 0o700); err != nil {
		return errs.Errorf("the list of devices: %w", disk.Explain(err))
	}
	unlock, err := d.lock()
	if err != nil {
		return err
	}
	defer unlock()
	d.stamp = nil
	if err := d.load(); err != nil {
		return err
	}
	now := d.now()
	f := devicesFile{Address: d.file.Address, Codes: slices.Clone(d.file.Codes), Devices: slices.Clone(d.file.Devices)}
	f.Codes = slices.DeleteFunc(f.Codes, func(c code) bool { return !now.Before(c.Expires) })
	f.Devices = slices.DeleteFunc(f.Devices, func(v Device) bool { return d.over(&v, now) })
	if err := fn(&f, now); err != nil {
		return err
	}
	b, err := json.MarshalIndent(f, "", " ")
	if err != nil {
		return err
	}
	if err := disk.Replace(d.path, append(b, '\n'), 0o600); err != nil {
		return errs.Errorf("the list of devices: %w", disk.Explain(err))
	}
	d.file, d.stamp = f, nil
	return nil
}

func (d *Devices) lock() (func(), error) {
	path := d.path + ".lock"
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_ = f.Close()
			return func() { _ = disk.Remove(path) }, nil
		}
		if fi, serr := os.Stat(path); serr == nil && time.Since(fi.ModTime()) > 30*time.Second {
			_ = os.Remove(path) // of a program that was killed
		}
		if time.Now().After(end) {
			return nil, errs.Errorf("the list of devices is in use: %w", err)
		}
	}
}

// NewCode is a code for one more device.
func (d *Devices) NewCode() (string, error) {
	c := secret()
	return c, d.change(func(f *devicesFile, now time.Time) error {
		if len(f.Codes) >= maxCodes {
			f.Codes = f.Codes[1:]
		}
		f.Codes = append(f.Codes, code{Hash: hashed(c), Expires: now.Add(codeLife)})
		return nil
	})
}

// Serving notes that the server is reached at address.
func (d *Devices) Serving(address string) error {
	return d.change(func(f *devicesFile, _ time.Time) error {
		f.Address = address
		return nil
	})
}

// Ended notes that the server at address ended.
func (d *Devices) Ended(address string) error {
	return d.change(func(f *devicesFile, _ time.Time) error {
		if f.Address == address { // another one may have started since
			f.Address = ""
		}
		return nil
	})
}

// Address is where the server is reached, "" when none runs.
func (d *Devices) Address() (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	err := d.load()
	return d.file.Address, err
}

var errBadCode = errors.New("this address is not good any more: it works once, for five minutes. For a new one: onlybash web link")

// signIn uses up a code. The two secrets are for the browser, and are kept
// nowhere else.
func (d *Devices) signIn(given, name string) (v Device, cookie, key string, err error) {
	d.mu.Lock()
	err = d.load()
	known := slices.ContainsFunc(d.file.Codes, func(c code) bool { return same(c.Hash, given) })
	d.mu.Unlock()
	if err != nil {
		return v, "", "", err
	}
	if !known { // without a lock and a write: anybody can come here
		return v, "", "", errBadCode
	}
	cookie, key = secret(), secret()
	err = d.change(func(f *devicesFile, now time.Time) error {
		i := slices.IndexFunc(f.Codes, func(c code) bool { return same(c.Hash, given) })
		if i < 0 {
			return errBadCode
		}
		f.Codes = slices.Delete(f.Codes, i, i+1)
		if len(f.Devices) >= maxDevices {
			return errs.Errorf("%d devices are signed in, which is the most; sign one out: onlybash web devices revoke ID", maxDevices)
		}
		v = Device{ID: strings.ToLower(secret()[:8]), Name: name, Cookie: hashed(cookie), Key: hashed(key), Created: now, Seen: now}
		f.Devices = append(f.Devices, v)
		return nil
	})
	return v, cookie, key, err
}

// find is the device with both secrets.
func (d *Devices) find(cookie, key string) (Device, bool) {
	if cookie == "" || key == "" {
		return Device{}, false
	}
	d.mu.Lock()
	err := d.load()
	now := d.now()
	i := slices.IndexFunc(d.file.Devices, func(v Device) bool { return same(v.Cookie, cookie) && same(v.Key, key) })
	if err != nil || i < 0 || d.over(&d.file.Devices[i], now) {
		d.mu.Unlock()
		return Device{}, false
	}
	v := d.file.Devices[i]
	d.mu.Unlock()
	if now.Sub(v.Seen) > seenEvery {
		_ = d.change(func(f *devicesFile, now time.Time) error {
			for i := range f.Devices {
				if f.Devices[i].ID == v.ID {
					f.Devices[i].Seen = now
				}
			}
			return nil
		})
	}
	return v, true
}

// signedIn reports whether the device is still on the list.
func (d *Devices) signedIn(id string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.load() != nil {
		return false
	}
	now := d.now()
	return slices.ContainsFunc(d.file.Devices, func(v Device) bool { return v.ID == id && !d.over(&v, now) })
}

// List is who is signed in, the oldest first.
func (d *Devices) List() ([]Device, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	err := d.load()
	now := d.now()
	return slices.DeleteFunc(slices.Clone(d.file.Devices), func(v Device) bool { return d.over(&v, now) }), err
}

// Revoke signs out the device id, or "all" of them, and takes back the codes
// that nobody used yet. It returns how many were signed out.
func (d *Devices) Revoke(id string) (n int, err error) { return d.drop(id, true) }

// forget signs out the device id, which asked for it.
func (d *Devices) forget(id string) (n int, err error) { return d.drop(id, false) }

func (d *Devices) drop(id string, codes bool) (n int, err error) {
	err = d.change(func(f *devicesFile, _ time.Time) error {
		before := len(f.Devices)
		f.Devices = slices.DeleteFunc(f.Devices, func(v Device) bool { return codes && id == "all" || v.ID == id })
		if n = before - len(f.Devices); codes {
			f.Codes = nil
		}
		return nil
	})
	return n, err
}
