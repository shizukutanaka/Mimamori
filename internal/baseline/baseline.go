package baseline

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
)

var ErrInvalidJSON = errors.New("invalid device history JSON")

var syncDirFunc = syncDir

type Seen struct {
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
	LastIP    string    `json:"last_ip"`
	Name      string    `json:"name,omitempty"`
}

type Store struct {
	Version   int             `json:"version"`
	Devices   map[string]Seen `json:"devices"`
	LastCheck time.Time       `json:"last_check"`
}

func emptyStore() Store {
	return Store{Version: 1, Devices: make(map[string]Seen)}
}

// MaxLoadBytes bounds the size of a history file Load will read. At
// MaxDevices entries with bounded display fields, a legitimate history is
// far smaller than 16MiB; anything larger would otherwise be parsed and
// normalized in full before MaxDevices could bound the result.
const MaxLoadBytes = 16 * 1024 * 1024

// MaxDevices bounds how many device histories Load keeps. A home or
// small-office network has tens to hundreds of devices, a few thousand
// at the extreme, so 10000 leaves orders of magnitude of headroom while
// keeping Load cheap: 10000 entries load in roughly 50ms, while an
// unbounded file grows linearly — a million entries (a 150MB file) take
// over 10 seconds and close to a gigabyte of allocation churn on every
// scan. A file over the cap did not come from ordinary use; it is
// corruption, another tool, or extreme address churn. Like the
// display-only fields above, the excess is repaired instead of
// rejecting the whole file and taking every device's history down with
// it: the most recently seen devices are kept, matching Prune's
// age-based view of which history matters.
const MaxDevices = 10000

func capDevices(devices map[string]Seen) map[string]Seen {
	if len(devices) <= MaxDevices {
		return devices
	}
	keys := make([]string, 0, len(devices))
	for key := range devices {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := devices[keys[i]], devices[keys[j]]
		if !a.LastSeen.Equal(b.LastSeen) {
			return a.LastSeen.After(b.LastSeen)
		}
		if !a.FirstSeen.Equal(b.FirstSeen) {
			return a.FirstSeen.Before(b.FirstSeen)
		}
		return keys[i] < keys[j]
	})
	kept := make(map[string]Seen, MaxDevices)
	for _, key := range keys[:MaxDevices] {
		kept[key] = devices[key]
	}
	return kept
}

// sanitizeStoredName brings a name read from disk up to the contract the
// write path already enforces: deviceName in main passes every resolved
// name through sanitizeName before Observe stores it, so a stored name
// never contains control characters, bidi controls, or zero-width
// characters, never has runs of whitespace, and is at most 64 runes. A
// name on disk that breaks the contract came from a hand edit, corruption,
// or another tool, and a legitimate resolved host name never contains
// those characters. Like last_ip, name is display-only history, so the
// value is repaired instead of rejecting the whole file: control
// characters are dropped, whitespace is collapsed, and the result is
// capped at 64 runes, exactly as the write path would have stored it.
func sanitizeStoredName(name string) string {
	filtered := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) ||
			r >= 0x200B && r <= 0x200D || r == 0xFEFF {
			return -1
		}
		return r
	}, name)
	joined := strings.Join(strings.Fields(filtered), " ")
	runes := []rune(joined)
	if len(runes) > 64 {
		return string(runes[:64])
	}
	return joined
}

func Load(path string) (Store, bool, error) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return emptyStore(), false, nil
	}
	if err != nil {
		return Store{}, false, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxLoadBytes+1))
	if err != nil {
		return Store{}, false, err
	}
	if len(data) > MaxLoadBytes {
		return Store{}, true, fmt.Errorf("%w: file size exceeds %d byte limit", ErrInvalidJSON, MaxLoadBytes)
	}
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return Store{}, true, fmt.Errorf("%w: top-level null", ErrInvalidJSON)
	}
	var store Store
	if err := json.Unmarshal(data, &store); err != nil {
		return Store{}, true, fmt.Errorf("%w: %v", ErrInvalidJSON, err)
	}
	if store.Version != 0 && store.Version != 1 {
		return Store{}, true, fmt.Errorf("%w: unsupported version %d", ErrInvalidJSON, store.Version)
	}
	if store.Devices == nil {
		store.Devices = make(map[string]Seen)
	} else {
		normalized := make(map[string]Seen, len(store.Devices))
		keys := make([]string, 0, len(store.Devices))
		for key := range store.Devices {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, originalKey := range keys {
			key := strings.ToLower(strings.TrimSpace(originalKey))
			if key == "" {
				return Store{}, true, fmt.Errorf("%w: empty device key", ErrInvalidJSON)
			}
			entry := store.Devices[originalKey]
			if entry.FirstSeen.IsZero() || entry.LastSeen.IsZero() {
				return Store{}, true, fmt.Errorf("%w: device %q has zero first_seen or last_seen", ErrInvalidJSON, key)
			}
			if entry.LastSeen.Before(entry.FirstSeen) {
				return Store{}, true, fmt.Errorf("%w: device %q has last_seen before first_seen", ErrInvalidJSON, key)
			}
			// last_ip is written from netip.Addr.String(), so anything that
			// does not parse as an IP address (a hand edit, corruption, or a
			// value planted by another tool) is treated as missing instead
			// of being carried forever. Unlike the timestamps above it is
			// display-only history, so a bad value must not reject the whole
			// file and take every other device's history down with it.
			if entry.LastIP != "" {
				if _, err := netip.ParseAddr(entry.LastIP); err != nil {
					entry.LastIP = ""
				}
			}
			entry.Name = sanitizeStoredName(entry.Name)
			existing, exists := normalized[key]
			if !exists || entry.LastSeen.After(existing.LastSeen) {
				if exists && existing.FirstSeen.Before(entry.FirstSeen) {
					entry.FirstSeen = existing.FirstSeen
				}
				normalized[key] = entry
				continue
			}
			if entry.FirstSeen.Before(existing.FirstSeen) {
				existing.FirstSeen = entry.FirstSeen
				normalized[key] = existing
			}
		}
		store.Devices = normalized
	}
	store.Devices = capDevices(store.Devices)
	if store.Version == 0 {
		store.Version = 1
	}
	return store, true, nil
}

func (s *Store) Observe(mac, ip, name string, now time.Time) (isNew bool) {
	if s.Devices == nil {
		s.Devices = make(map[string]Seen)
	}
	key := strings.ToLower(strings.TrimSpace(mac))
	seen, exists := s.Devices[key]
	if !exists {
		s.Devices[key] = Seen{
			FirstSeen: now,
			LastSeen:  now,
			LastIP:    ip,
			Name:      name,
		}
		return true
	}
	// LastSeen never moves backwards: a clock that was skewed forward when
	// the device was first observed leaves a future FirstSeen/LastSeen in
	// the history, and stamping the corrected (earlier) time here would
	// produce last_seen before first_seen, which Load rejects wholesale.
	// The current IP and name still reflect this observation.
	if now.After(seen.LastSeen) {
		seen.LastSeen = now
	}
	seen.LastIP = ip
	if name != "" && name != ip {
		seen.Name = name
	}
	s.Devices[key] = seen
	return false
}

// Save writes the store atomically next to path. When path is a symbolic link
// to an existing file, the link is kept and its target is replaced instead.
func Save(path string, store Store) error {
	path = followLinks(path)
	directory := filepath.Dir(path)
	var createdDirectories []string
	for current := directory; current != filepath.Dir(current); current = filepath.Dir(current) {
		_, err := os.Stat(current)
		if err == nil || !errors.Is(err, os.ErrNotExist) {
			break
		}
		createdDirectories = append(createdDirectories, current)
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	for _, created := range createdDirectories {
		syncDirFunc(filepath.Dir(created))
	}
	data, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(directory, ".devices-*.tmp")
	if err != nil {
		return err
	}
	tempPath := file.Name()
	defer os.Remove(tempPath)
	if err := file.Chmod(0600); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := renameReplace(tempPath, path); err != nil {
		return err
	}
	syncDirFunc(directory)
	return nil
}

func Quarantine(path string) (string, error) {
	path = followLinks(path)
	quarantinePath := path + ".corrupt"
	for index := 0; index <= 99; index++ {
		if index > 0 {
			quarantinePath = fmt.Sprintf("%s.corrupt.%d", path, index)
		}
		_, err := os.Lstat(quarantinePath)
		if err == nil {
			continue
		}
		if !errors.Is(err, os.ErrNotExist) {
			return quarantinePath, err
		}
		if err := os.Rename(path, quarantinePath); err != nil {
			return quarantinePath, err
		}
		return quarantinePath, nil
	}
	return quarantinePath, fmt.Errorf("all quarantine backup names are in use")
}

func DefaultPath() (string, error) {
	configDirectory, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(configDirectory, "Mimamori", "devices.json"), nil
}

// followLinks replaces a symbolic link in the last path element with its
// target so the atomic rename lands on the real file; parent directories are
// left as given. Dangling and overly deep links are written to as-is.
func followLinks(path string) string {
	for depth := 0; depth < 8; depth++ {
		info, err := os.Lstat(path)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			return path
		}
		target, err := os.Readlink(path)
		if err != nil {
			return path
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		path = target
	}
	return path
}
