package baseline

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestObserve(t *testing.T) {
	store := emptyStore()
	now := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	if !store.Observe("aa:bb:cc:dd:ee:ff", "192.168.1.2", "Camera", now) {
		t.Fatal("first observation should be new")
	}
	if store.Observe("AA:BB:CC:DD:EE:FF", "192.168.1.3", "Camera", now.Add(time.Hour)) {
		t.Fatal("second observation should not be new")
	}
	seen := store.Devices["aa:bb:cc:dd:ee:ff"]
	if seen.LastIP != "192.168.1.3" || !seen.FirstSeen.Equal(now) || seen.Name != "Camera" {
		t.Fatalf("stored device = %#v", seen)
	}
}

func TestObserveDoesNotMoveLastSeenBackwards(t *testing.T) {
	store := emptyStore()
	skewed := time.Date(2027, 1, 8, 12, 0, 0, 0, time.UTC)
	corrected := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	if !store.Observe("aa:bb:cc:dd:ee:ff", "192.168.1.2", "Camera", skewed) {
		t.Fatal("first observation should be new")
	}
	if store.Observe("aa:bb:cc:dd:ee:ff", "192.168.1.3", "Camera", corrected) {
		t.Fatal("second observation should not be new")
	}
	seen := store.Devices["aa:bb:cc:dd:ee:ff"]
	if !seen.LastSeen.Equal(skewed) || !seen.FirstSeen.Equal(skewed) {
		t.Fatalf("stored device = %#v, want first/last seen kept at the skewed time", seen)
	}
	if seen.LastIP != "192.168.1.3" {
		t.Fatalf("stored device = %#v, want last IP from the latest observation", seen)
	}
}

func TestFutureSeenTimesSurviveSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.json")
	skewed := time.Date(2027, 1, 8, 12, 0, 0, 0, time.UTC)
	corrected := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

	// A run with the clock skewed forward persists a future entry.
	store := emptyStore()
	store.Observe("aa:bb:cc:dd:ee:ff", "192.168.1.2", "Camera", skewed)
	if err := Save(path, store); err != nil {
		t.Fatal(err)
	}

	// After the clock is corrected the entry loads, the device is observed
	// again, and the rewritten history must still load: the future entry is
	// kept, not rejected as last_seen before first_seen.
	loaded, existed, err := Load(path)
	if err != nil || !existed {
		t.Fatalf("Load() existed=%v, err=%v; want accepted future entry", existed, err)
	}
	loaded.Observe("aa:bb:cc:dd:ee:ff", "192.168.1.3", "Camera", corrected)
	if err := Save(path, loaded); err != nil {
		t.Fatal(err)
	}
	reloaded, existed, err := Load(path)
	if err != nil || !existed {
		t.Fatalf("Load() after re-observation existed=%v, err=%v; want accepted", existed, err)
	}
	seen, ok := reloaded.Devices["aa:bb:cc:dd:ee:ff"]
	if !ok {
		t.Fatalf("Load() devices = %#v, want device entry kept", reloaded.Devices)
	}
	if !seen.FirstSeen.Equal(skewed) || !seen.LastSeen.Equal(skewed) || seen.LastIP != "192.168.1.3" {
		t.Fatalf("stored device = %#v, want skewed seen times kept and latest IP", seen)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "devices.json")
	store := emptyStore()
	store.Observe("aa:bb:cc:dd:ee:ff", "192.168.1.2", "Camera", time.Now().UTC())
	if err := Save(path, store); err != nil {
		t.Fatal(err)
	}
	loaded, existed, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !existed || len(loaded.Devices) != 1 || loaded.Version != 1 {
		t.Fatalf("Load() = %#v, existed=%v", loaded, existed)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("file mode = %o, want 600", info.Mode().Perm())
	}
}

func TestSaveSyncsParentsOfCreatedDirectories(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "a", "b", "c")
	path := filepath.Join(directory, "history.json")

	previousSyncDir := syncDirFunc
	var synced []string
	syncDirFunc = func(path string) {
		synced = append(synced, path)
	}
	t.Cleanup(func() { syncDirFunc = previousSyncDir })

	store := emptyStore()
	if err := Save(path, store); err != nil {
		t.Fatal(err)
	}
	want := []string{
		filepath.Join(root, "a", "b"),
		filepath.Join(root, "a"),
		root,
		directory,
	}
	if !reflect.DeepEqual(synced, want) {
		t.Fatalf("first Save() synced %v, want %v", synced, want)
	}

	synced = nil
	if err := Save(path, store); err != nil {
		t.Fatal(err)
	}
	want = []string{directory}
	if !reflect.DeepEqual(synced, want) {
		t.Fatalf("second Save() synced %v, want %v", synced, want)
	}
}

func TestLoadMissingFile(t *testing.T) {
	store, existed, err := Load(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil || existed || store.Devices == nil {
		t.Fatalf("Load() = %#v, existed=%v, err=%v", store, existed, err)
	}
}

func TestLoadDistinguishesParseAndReadErrors(t *testing.T) {
	directory := t.TempDir()
	corruptPath := filepath.Join(directory, "corrupt.json")
	if err := os.WriteFile(corruptPath, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	_, existed, err := Load(corruptPath)
	if !existed || !errors.Is(err, ErrInvalidJSON) {
		t.Fatalf("corrupt Load() existed=%v, err=%v; want existed and parse error", existed, err)
	}

	_, existed, err = Load(directory)
	if err == nil || existed || errors.Is(err, ErrInvalidJSON) {
		t.Fatalf("directory Load() existed=%v, err=%v; want read error without existence", existed, err)
	}
}

func TestQuarantinePreservesPreviousBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.json")
	firstContents := []byte("first corrupt history")
	if err := os.WriteFile(path, firstContents, 0600); err != nil {
		t.Fatal(err)
	}
	firstBackup, err := Quarantine(path)
	if err != nil {
		t.Fatal(err)
	}
	if firstBackup != path+".corrupt" {
		t.Fatalf("first Quarantine() path = %q, want %q", firstBackup, path+".corrupt")
	}
	if err := os.WriteFile(path, []byte("second corrupt history"), 0600); err != nil {
		t.Fatal(err)
	}
	secondBackup, err := Quarantine(path)
	if err != nil {
		t.Fatal(err)
	}
	if secondBackup != path+".corrupt.1" {
		t.Fatalf("second Quarantine() path = %q, want %q", secondBackup, path+".corrupt.1")
	}

	got, err := os.ReadFile(firstBackup)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(firstContents) {
		t.Fatalf("first backup contents = %q, want %q", got, firstContents)
	}
	got, err = os.ReadFile(secondBackup)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "second corrupt history" {
		t.Fatalf("second backup contents = %q", got)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("original history still exists or stat failed: %v", err)
	}
}

func TestQuarantineFailsWhenBackupNamesAreExhausted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.json")
	original := []byte("corrupt history")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	for index := 0; index <= 99; index++ {
		backupPath := path + ".corrupt"
		if index > 0 {
			backupPath += "." + strconv.Itoa(index)
		}
		if err := os.WriteFile(backupPath, []byte("existing backup"), 0600); err != nil {
			t.Fatal(err)
		}
	}

	backupPath, err := Quarantine(path)
	if err == nil {
		t.Fatal("Quarantine() succeeded with all backup names occupied")
	}
	if backupPath != path+".corrupt.99" {
		t.Fatalf("Quarantine() path = %q, want final candidate %q", backupPath, path+".corrupt.99")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(original) {
		t.Fatalf("original contents = %q, want %q", got, original)
	}
}

func TestSaveKeepsSymlinkAndUpdatesTarget(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "real", "devices.json")
	if err := Save(target, Store{Version: 1, Devices: map[string]Seen{}}); err != nil {
		t.Fatalf("Save(target) error = %v", err)
	}
	link := filepath.Join(root, "devices.json")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	seen := Seen{FirstSeen: time.Unix(1, 0).UTC(), LastSeen: time.Unix(2, 0).UTC(), LastIP: "192.168.1.10"}
	if err := Save(link, Store{Version: 1, Devices: map[string]Seen{"aa:bb:cc:dd:ee:ff": seen}}); err != nil {
		t.Fatalf("Save(link) error = %v", err)
	}
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatalf("Lstat(link) error = %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("Save(link) replaced the symlink with a regular file")
	}
	loaded, _, err := Load(target)
	if err != nil {
		t.Fatalf("Load(target) error = %v", err)
	}
	if _, ok := loaded.Devices["aa:bb:cc:dd:ee:ff"]; !ok {
		t.Fatalf("Save(link) did not update the symlink target: %+v", loaded.Devices)
	}
}

func TestQuarantineKeepsSymlinkAndMovesTarget(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "real", "devices.json")
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "devices.json")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	backup, err := Quarantine(link)
	if err != nil {
		t.Fatalf("Quarantine(link) error = %v", err)
	}
	if want := target + ".corrupt"; backup != want {
		t.Fatalf("Quarantine(link) backup = %q, want %q", backup, want)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("Quarantine(link) removed or replaced the symlink: info=%v err=%v", info, err)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Quarantine(link) left the corrupt target in place: %v", err)
	}
	if err := Save(link, Store{Version: 1, Devices: map[string]Seen{}}); err != nil {
		t.Fatalf("Save(link) after quarantine error = %v", err)
	}
	if _, _, err := Load(target); err != nil {
		t.Fatalf("Load(target) after re-save error = %v", err)
	}
}

func TestObserveKeepsKnownNameWhenOnlyIPIsKnown(t *testing.T) {
	var store Store
	now := time.Now().UTC()
	store.Observe("aa:bb:cc:dd:ee:ff", "192.168.1.2", "Camera", now)
	store.Observe("aa:bb:cc:dd:ee:ff", "192.168.1.9", "192.168.1.9", now.Add(time.Hour))
	seen := store.Devices["aa:bb:cc:dd:ee:ff"]
	if seen.Name != "Camera" {
		t.Fatalf("Name = %q, want the earlier real name kept when this run only knows the IP", seen.Name)
	}
	if seen.LastIP != "192.168.1.9" {
		t.Fatalf("LastIP = %q, want the new IP", seen.LastIP)
	}
	store.Observe("aa:bb:cc:dd:ee:ff", "192.168.1.9", "Camera 2", now.Add(2*time.Hour))
	if seen := store.Devices["aa:bb:cc:dd:ee:ff"]; seen.Name != "Camera 2" {
		t.Fatalf("Name = %q, want a newly resolved real name to replace the old one", seen.Name)
	}
}

func TestLoadRejectsValidJSONOverSizeLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.json")
	data := make([]byte, MaxLoadBytes+1)
	for i := range data {
		data[i] = ' '
	}
	copy(data, `{"version":1,"devices":{}}`)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	_, existed, err := Load(path)
	if !existed || !errors.Is(err, ErrInvalidJSON) {
		t.Fatalf("Load() existed=%v, err=%v; want existed and ErrInvalidJSON", existed, err)
	}
	if !strings.Contains(err.Error(), "file size exceeds") {
		t.Fatalf("Load() error = %q, want the size limit named as the reason", err)
	}
}

func TestLoadAcceptsFilesAtAndBelowSizeLimit(t *testing.T) {
	valid := []byte(`{"version":1,"devices":{}}`)
	tests := []struct {
		name string
		size int
	}{
		{name: "below limit", size: len(valid)},
		{name: "at limit", size: MaxLoadBytes},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data := make([]byte, test.size)
			copy(data, valid)
			for i := len(valid); i < len(data); i++ {
				data[i] = ' '
			}
			path := filepath.Join(t.TempDir(), "devices.json")
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			store, existed, err := Load(path)
			if err != nil || !existed {
				t.Fatalf("Load() existed=%v, err=%v; want valid history accepted", existed, err)
			}
			if store.Version != 1 || len(store.Devices) != 0 {
				t.Fatalf("Load() = %#v, want version 1 with an empty device map", store)
			}
		})
	}
}

func TestLoadRejectsTopLevelNull(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.json")
	if err := os.WriteFile(path, []byte(" \n\tnull\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_, existed, err := Load(path)
	if !existed || !errors.Is(err, ErrInvalidJSON) {
		t.Fatalf("Load() existed=%v, err=%v; want existed and ErrInvalidJSON", existed, err)
	}
}

func TestLoadAcceptsNullDevices(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.json")
	if err := os.WriteFile(path, []byte(`{"devices":null}`), 0600); err != nil {
		t.Fatal(err)
	}
	store, existed, err := Load(path)
	if err != nil || !existed || len(store.Devices) != 0 {
		t.Fatalf("Load() = %#v, existed=%v, err=%v; want an empty valid history", store, existed, err)
	}
}

func TestLoadNormalizesDeviceKeysForObserve(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.json")
	history := `{"version":1,"devices":{"AA:BB:CC:DD:EE:FF":{"first_seen":"2025-01-02T03:04:05Z","last_seen":"2025-01-02T04:05:06Z","last_ip":"192.168.1.2","name":"Camera"}}}`
	if err := os.WriteFile(path, []byte(history), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, existed, err := Load(path)
	if err != nil || !existed {
		t.Fatalf("Load() existed=%v, err=%v", existed, err)
	}
	if len(loaded.Devices) != 1 {
		t.Fatalf("Load() normalized history to %d devices, want 1", len(loaded.Devices))
	}
	if _, ok := loaded.Devices["aa:bb:cc:dd:ee:ff"]; !ok {
		t.Fatalf("Load() devices = %#v, want normalized lowercase key", loaded.Devices)
	}
	if loaded.Observe("AA:BB:CC:DD:EE:FF", "192.168.1.3", "Camera", time.Date(2025, 1, 3, 3, 4, 5, 0, time.UTC)) {
		t.Fatal("Observe() reported a normalized known device as new")
	}
	if len(loaded.Devices) != 1 {
		t.Fatalf("Observe() left %d devices, want 1", len(loaded.Devices))
	}
}

func TestLoadMergesDuplicateNormalizedDeviceKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.json")
	history := `{"version":1,"devices":{"AA:BB:CC:DD:EE:FF":{"first_seen":"2025-01-01T00:00:00Z","last_seen":"2025-01-02T00:00:00Z","last_ip":"192.168.1.2","name":"Old"},"aa:bb:cc:dd:ee:ff":{"first_seen":"2025-01-01T01:00:00Z","last_seen":"2025-01-03T00:00:00Z","last_ip":"192.168.1.3","name":"New"}}}`
	if err := os.WriteFile(path, []byte(history), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Devices) != 1 {
		t.Fatalf("Load() left %d devices, want 1 merged device", len(loaded.Devices))
	}
	got, ok := loaded.Devices["aa:bb:cc:dd:ee:ff"]
	if !ok {
		t.Fatalf("merged device missing normalized key: %#v", loaded.Devices)
	}
	wantFirst := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	wantLast := time.Date(2025, 1, 3, 0, 0, 0, 0, time.UTC)
	if !got.FirstSeen.Equal(wantFirst) || !got.LastSeen.Equal(wantLast) || got.LastIP != "192.168.1.3" || got.Name != "New" {
		t.Fatalf("merged device = %#v, want earliest FirstSeen %v and latest entry LastSeen %v", got, wantFirst, wantLast)
	}
}

func TestLoadDropsInvalidDeviceKeys(t *testing.T) {
	tests := []struct {
		name string
		key  string
	}{
		{name: "empty", key: ""},
		{name: "whitespace only", key: "   "},
		{name: "not a mac", key: "not-a-mac"},
		{name: "invalid hex", key: "zz:zz:zz:zz:zz:zz"},
		{name: "too few octets", key: "aa:bb:cc:dd:ee"},
		{name: "too many octets", key: "aa:bb:cc:dd:ee:ff:00"},
		{name: "mixed separators", key: "aa:bb-cc:dd:ee:ff"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "devices.json")
			history := `{"version":1,"devices":{"` + test.key + `":{"first_seen":"2025-01-02T03:04:05Z","last_seen":"2025-01-02T04:05:06Z","last_ip":"192.168.1.2"},"aa:bb:cc:dd:ee:ff":{"first_seen":"2025-01-02T03:04:05Z","last_seen":"2025-01-02T04:05:06Z","last_ip":"192.168.1.3"}}}`
			if err := os.WriteFile(path, []byte(history), 0600); err != nil {
				t.Fatal(err)
			}
			store, existed, err := Load(path)
			if err != nil || !existed {
				t.Fatalf("Load() existed=%v, err=%v; want the file accepted despite the bad key", existed, err)
			}
			if len(store.Devices) != 1 {
				t.Fatalf("Load() devices = %#v, want only the valid device kept", store.Devices)
			}
			if _, ok := store.Devices["aa:bb:cc:dd:ee:ff"]; !ok {
				t.Fatalf("Load() devices = %#v, want the valid device kept", store.Devices)
			}
		})
	}
}

func TestLoadDropsNonUnicastDeviceKeys(t *testing.T) {
	tests := []struct {
		name string
		key  string
	}{
		{name: "broadcast", key: "ff:ff:ff:ff:ff:ff"},
		{name: "multicast", key: "01:00:5e:00:00:01"},
		{name: "all zero", key: "00:00:00:00:00:00"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "devices.json")
			history := `{"version":1,"devices":{"` + test.key + `":{"first_seen":"2025-01-02T03:04:05Z","last_seen":"2025-01-02T04:05:06Z","last_ip":"192.168.1.2"},"aa:bb:cc:dd:ee:ff":{"first_seen":"2025-01-02T03:04:05Z","last_seen":"2025-01-02T04:05:06Z","last_ip":"192.168.1.3"}}}`
			if err := os.WriteFile(path, []byte(history), 0600); err != nil {
				t.Fatal(err)
			}
			store, existed, err := Load(path)
			if err != nil || !existed {
				t.Fatalf("Load() existed=%v, err=%v; want the file accepted despite the non-unicast key", existed, err)
			}
			if len(store.Devices) != 1 {
				t.Fatalf("Load() devices = %#v, want only the valid unicast device kept", store.Devices)
			}
			if _, ok := store.Devices["aa:bb:cc:dd:ee:ff"]; !ok {
				t.Fatalf("Load() devices = %#v, want the valid unicast device kept", store.Devices)
			}
		})
	}
}

func TestLoadNormalizesMACNotationVariantsIntoOneDevice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.json")
	history := `{"version":1,"devices":{"aa-bb-cc-dd-ee-ff":{"first_seen":"2025-01-01T00:00:00Z","last_seen":"2025-01-02T00:00:00Z","last_ip":"192.168.1.2","name":"Hyphen"},"aabb.ccdd.eeff":{"first_seen":"2025-01-01T01:00:00Z","last_seen":"2025-01-03T00:00:00Z","last_ip":"192.168.1.3","name":"Dot"},"AA:BB:CC:DD:EE:FF":{"first_seen":"2025-01-01T02:00:00Z","last_seen":"2025-01-04T00:00:00Z","last_ip":"192.168.1.4","name":"Upper"},"aa:bb:cc:dd:ee:ff":{"first_seen":"2025-01-01T03:00:00Z","last_seen":"2025-01-05T00:00:00Z","last_ip":"192.168.1.5","name":"Canonical"}}}`
	if err := os.WriteFile(path, []byte(history), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, existed, err := Load(path)
	if err != nil || !existed {
		t.Fatalf("Load() existed=%v, err=%v", existed, err)
	}
	if len(loaded.Devices) != 1 {
		t.Fatalf("Load() left %d devices, want the notation variants merged into 1", len(loaded.Devices))
	}
	got, ok := loaded.Devices["aa:bb:cc:dd:ee:ff"]
	if !ok {
		t.Fatalf("merged device missing canonical key: %#v", loaded.Devices)
	}
	wantFirst := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	wantLast := time.Date(2025, 1, 5, 0, 0, 0, 0, time.UTC)
	if !got.FirstSeen.Equal(wantFirst) || !got.LastSeen.Equal(wantLast) || got.LastIP != "192.168.1.5" || got.Name != "Canonical" {
		t.Fatalf("merged device = %#v, want earliest FirstSeen and latest canonical entry", got)
	}
}

func TestLoadPreservesCanonicalDeviceKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.json")
	history := `{"version":1,"devices":{"aa:bb:cc:dd:ee:ff":{"first_seen":"2025-01-02T03:04:05Z","last_seen":"2025-01-02T04:05:06Z","last_ip":"192.168.1.2","name":"Camera"},"02:00:00:00:00:01":{"first_seen":"2025-02-03T04:05:06Z","last_seen":"2025-02-03T05:06:07Z","last_ip":"192.168.1.3","name":"Laptop"}}}`
	if err := os.WriteFile(path, []byte(history), 0600); err != nil {
		t.Fatal(err)
	}
	store, existed, err := Load(path)
	if err != nil || !existed {
		t.Fatalf("Load() existed=%v, err=%v", existed, err)
	}
	if len(store.Devices) != 2 {
		t.Fatalf("Load() devices = %#v, want both canonical devices kept", store.Devices)
	}
	for _, key := range []string{"aa:bb:cc:dd:ee:ff", "02:00:00:00:00:01"} {
		if _, ok := store.Devices[key]; !ok {
			t.Fatalf("Load() devices = %#v, want canonical key %q kept", store.Devices, key)
		}
	}
}

func TestLoadRejectsDeviceEntriesWithZeroSeenTimes(t *testing.T) {
	tests := []struct {
		name      string
		entryJSON string
		wantValid bool
	}{
		{name: "null entry", entryJSON: `null`},
		{name: "empty entry", entryJSON: `{}`},
		{name: "missing first seen", entryJSON: `{"last_seen":"2025-01-02T04:05:06Z","last_ip":"192.168.1.2"}`},
		{name: "missing last seen", entryJSON: `{"first_seen":"2025-01-02T03:04:05Z","last_ip":"192.168.1.2"}`},
		{name: "valid entry", entryJSON: `{"first_seen":"2025-01-02T03:04:05Z","last_seen":"2025-01-02T04:05:06Z","last_ip":"192.168.1.2"}`, wantValid: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "devices.json")
			history := `{"version":1,"devices":{"aa:bb:cc:dd:ee:ff":` + test.entryJSON + `}}`
			if err := os.WriteFile(path, []byte(history), 0600); err != nil {
				t.Fatal(err)
			}
			store, existed, err := Load(path)
			if test.wantValid {
				if err != nil || !existed {
					t.Fatalf("Load() existed=%v, err=%v; want accepted device entry", existed, err)
				}
				seen, ok := store.Devices["aa:bb:cc:dd:ee:ff"]
				if !ok || seen.FirstSeen.IsZero() || seen.LastSeen.IsZero() {
					t.Fatalf("Load() device = %#v, ok=%v; want non-zero seen times", seen, ok)
				}
				return
			}
			if !existed || !errors.Is(err, ErrInvalidJSON) {
				t.Fatalf("Load() existed=%v, err=%v; want existed and ErrInvalidJSON", existed, err)
			}
		})
	}
}

func TestLoadRejectsDeviceEntryWithLastSeenBeforeFirstSeen(t *testing.T) {
	tests := []struct {
		name      string
		firstSeen string
		lastSeen  string
		wantValid bool
	}{
		{name: "last seen before first seen", firstSeen: "2025-01-03T00:00:00Z", lastSeen: "2025-01-02T00:00:00Z"},
		{name: "first seen equals last seen", firstSeen: "2025-01-02T00:00:00Z", lastSeen: "2025-01-02T00:00:00Z", wantValid: true},
		{name: "last seen after first seen", firstSeen: "2025-01-02T00:00:00Z", lastSeen: "2025-01-03T00:00:00Z", wantValid: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "devices.json")
			history := `{"version":1,"devices":{"aa:bb:cc:dd:ee:ff":{"first_seen":"` + test.firstSeen + `","last_seen":"` + test.lastSeen + `","last_ip":"192.168.1.2"}}}`
			if err := os.WriteFile(path, []byte(history), 0600); err != nil {
				t.Fatal(err)
			}
			store, existed, err := Load(path)
			if test.wantValid {
				if err != nil || !existed {
					t.Fatalf("Load() existed=%v, err=%v; want accepted device entry", existed, err)
				}
				if _, ok := store.Devices["aa:bb:cc:dd:ee:ff"]; !ok {
					t.Fatalf("Load() devices = %#v, want device entry", store.Devices)
				}
				return
			}
			if !existed || !errors.Is(err, ErrInvalidJSON) {
				t.Fatalf("Load() existed=%v, err=%v; want existed and ErrInvalidJSON", existed, err)
			}
		})
	}
}

func TestLoadAcceptsFutureSeenTimes(t *testing.T) {
	// A future seen time is a clock-skew artifact, not an impossible state:
	// unlike a reversed pair it must not reject the whole history.
	path := filepath.Join(t.TempDir(), "devices.json")
	history := `{"version":1,"devices":{"aa:bb:cc:dd:ee:ff":{"first_seen":"2999-01-02T00:00:00Z","last_seen":"2999-01-03T00:00:00Z","last_ip":"192.168.1.2"}}}`
	if err := os.WriteFile(path, []byte(history), 0600); err != nil {
		t.Fatal(err)
	}
	store, existed, err := Load(path)
	if err != nil || !existed {
		t.Fatalf("Load() existed=%v, err=%v; want accepted future entry", existed, err)
	}
	if _, ok := store.Devices["aa:bb:cc:dd:ee:ff"]; !ok {
		t.Fatalf("Load() devices = %#v, want device entry kept", store.Devices)
	}
}

func TestLoadClearsMalformedLastIP(t *testing.T) {
	tests := []struct {
		name   string
		lastIP string // JSON-encoded value for last_ip, including quotes
		want   string
	}{
		{name: "ipv4", lastIP: `"192.168.1.2"`, want: "192.168.1.2"},
		{name: "ipv6", lastIP: `"2001:db8::1"`, want: "2001:db8::1"},
		{name: "ipv6 with zone", lastIP: `"fe80::1%eth0"`, want: "fe80::1%eth0"},
		{name: "missing", lastIP: `""`, want: ""},
		{name: "not an ip", lastIP: `"not-an-ip"`, want: ""},
		{name: "octet out of range", lastIP: `"192.168.1.256"`, want: ""},
		{name: "trailing space", lastIP: `"192.168.1.2 "`, want: ""},
		{name: "control characters", lastIP: `"192.168.1.2\u001b[31m\nFAKE-ROW\u202e"`, want: ""},
		{name: "very long", lastIP: `"` + strings.Repeat("9", 100000) + `"`, want: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "devices.json")
			history := `{"version":1,"devices":{"aa:bb:cc:dd:ee:ff":{"first_seen":"2025-01-02T03:04:05Z","last_seen":"2025-01-02T04:05:06Z","last_ip":` + test.lastIP + `,"name":"Camera"}}}`
			if err := os.WriteFile(path, []byte(history), 0600); err != nil {
				t.Fatal(err)
			}
			store, existed, err := Load(path)
			if err != nil || !existed {
				t.Fatalf("Load() existed=%v, err=%v; want the file accepted despite the last_ip value", existed, err)
			}
			seen, ok := store.Devices["aa:bb:cc:dd:ee:ff"]
			if !ok {
				t.Fatalf("Load() devices = %#v, want device entry kept", store.Devices)
			}
			if seen.LastIP != test.want {
				t.Fatalf("Load() LastIP = %q, want %q", seen.LastIP, test.want)
			}
			if seen.Name != "Camera" || seen.FirstSeen.IsZero() || seen.LastSeen.IsZero() {
				t.Fatalf("Load() device = %#v, want the rest of the entry untouched", seen)
			}
		})
	}
}

func TestLoadClearsMalformedLastIPWithoutTouchingOtherDevices(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.json")
	history := `{"version":1,"devices":{"aa:bb:cc:dd:ee:ff":{"first_seen":"2025-01-02T03:04:05Z","last_seen":"2025-01-02T04:05:06Z","last_ip":"not-an-ip"},"12:22:33:44:55:66":{"first_seen":"2025-02-03T04:05:06Z","last_seen":"2025-02-03T05:06:07Z","last_ip":"192.168.1.3"}}}`
	if err := os.WriteFile(path, []byte(history), 0600); err != nil {
		t.Fatal(err)
	}
	store, existed, err := Load(path)
	if err != nil || !existed {
		t.Fatalf("Load() existed=%v, err=%v; want the file accepted", existed, err)
	}
	if len(store.Devices) != 2 {
		t.Fatalf("Load() devices = %#v, want both entries kept", store.Devices)
	}
	if got := store.Devices["aa:bb:cc:dd:ee:ff"].LastIP; got != "" {
		t.Fatalf("Load() malformed LastIP = %q, want cleared", got)
	}
	if got := store.Devices["12:22:33:44:55:66"].LastIP; got != "192.168.1.3" {
		t.Fatalf("Load() valid LastIP = %q, want preserved", got)
	}
	// The cleared value must not come back on the next save.
	out := filepath.Join(t.TempDir(), "saved.json")
	if err := Save(out, store); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "not-an-ip") {
		t.Fatalf("Save() wrote back the malformed last_ip: %s", data)
	}
}

func TestLoadSanitizesStoredName(t *testing.T) {
	tests := []struct {
		name string // test case name
		json string // JSON-encoded value for name, including quotes
		want string
	}{
		{name: "plain", json: `"Camera"`, want: "Camera"},
		{name: "japanese", json: `"リビングのカメラ"`, want: "リビングのカメラ"},
		{name: "symbols", json: `"Bob's Camera (2F) #3"`, want: "Bob's Camera (2F) #3"},
		{name: "missing", json: `""`, want: ""},
		{name: "escape sequence", json: `"Camera\u001b[31mRED"`, want: "Camera[31mRED"},
		{name: "newline forged row", json: `"Camera\n  10.0.0.9  aa:bb:cc:dd:ee:99  Forged"`, want: "Camera 10.0.0.9 aa:bb:cc:dd:ee:99 Forged"},
		{name: "carriage return", json: `"Camera\rHIDDEN"`, want: "CameraHIDDEN"},
		{name: "tab", json: `"Living\tRoom"`, want: "LivingRoom"},
		{name: "bidi override", json: `"Camera\u202eREV"`, want: "CameraREV"},
		{name: "zero width", json: `"Cam\u200bera"`, want: "Camera"},
		{name: "byte order mark", json: `"\ufeffCamera"`, want: "Camera"},
		{name: "only controls", json: `"\u001b\u202e\n"`, want: ""},
		{name: "whitespace collapsed", json: `"  Living   Room  "`, want: "Living Room"},
		{name: "very long", json: `"` + strings.Repeat("A", 100000) + `"`, want: strings.Repeat("A", 64)},
		{name: "long japanese capped by runes", json: `"` + strings.Repeat("あ", 100) + `"`, want: strings.Repeat("あ", 64)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "devices.json")
			history := `{"version":1,"devices":{"aa:bb:cc:dd:ee:ff":{"first_seen":"2025-01-02T03:04:05Z","last_seen":"2025-01-02T04:05:06Z","last_ip":"192.168.1.2","name":` + test.json + `}}}`
			if err := os.WriteFile(path, []byte(history), 0600); err != nil {
				t.Fatal(err)
			}
			store, existed, err := Load(path)
			if err != nil || !existed {
				t.Fatalf("Load() existed=%v, err=%v; want the file accepted despite the name value", existed, err)
			}
			seen, ok := store.Devices["aa:bb:cc:dd:ee:ff"]
			if !ok {
				t.Fatalf("Load() devices = %#v, want device entry kept", store.Devices)
			}
			if seen.Name != test.want {
				t.Fatalf("Load() Name = %q, want %q", seen.Name, test.want)
			}
			if seen.LastIP != "192.168.1.2" || seen.FirstSeen.IsZero() || seen.LastSeen.IsZero() {
				t.Fatalf("Load() device = %#v, want the rest of the entry untouched", seen)
			}
		})
	}
}

func TestLoadSanitizesStoredNameWithoutTouchingOtherDevices(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.json")
	history := `{"version":1,"devices":{"aa:bb:cc:dd:ee:ff":{"first_seen":"2025-01-02T03:04:05Z","last_seen":"2025-01-02T04:05:06Z","last_ip":"192.168.1.2","name":"Camera\u001b[31m\nForged"},"12:22:33:44:55:66":{"first_seen":"2025-02-03T04:05:06Z","last_seen":"2025-02-03T05:06:07Z","last_ip":"192.168.1.3","name":"Laptop"}}}`
	if err := os.WriteFile(path, []byte(history), 0600); err != nil {
		t.Fatal(err)
	}
	store, existed, err := Load(path)
	if err != nil || !existed {
		t.Fatalf("Load() existed=%v, err=%v; want the file accepted", existed, err)
	}
	if len(store.Devices) != 2 {
		t.Fatalf("Load() devices = %#v, want both entries kept", store.Devices)
	}
	if got := store.Devices["aa:bb:cc:dd:ee:ff"].Name; got != "Camera[31mForged" {
		t.Fatalf("Load() hostile Name = %q, want sanitized %q", got, "Camera[31mForged")
	}
	if got := store.Devices["12:22:33:44:55:66"].Name; got != "Laptop" {
		t.Fatalf("Load() valid Name = %q, want preserved", got)
	}
	// The sanitized value is what the next save writes back; the raw
	// escape must not come back.
	out := filepath.Join(t.TempDir(), "saved.json")
	if err := Save(out, store); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "\\u001b") || strings.Contains(string(data), "\u001b") {
		t.Fatalf("Save() wrote back the escape character: %s", data)
	}
}

func TestLoadRejectsUnsupportedVersion(t *testing.T) {
	for _, version := range []int{2, 999, -1} {
		t.Run(strconv.Itoa(version), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "devices.json")
			history := `{"version":` + strconv.Itoa(version) + `,"devices":{}}`
			if err := os.WriteFile(path, []byte(history), 0600); err != nil {
				t.Fatal(err)
			}
			_, existed, err := Load(path)
			if !existed || !errors.Is(err, ErrInvalidJSON) {
				t.Fatalf("Load() existed=%v, err=%v; want existed and ErrInvalidJSON", existed, err)
			}
		})
	}
}

func TestLoadAcceptsSupportedAndLegacyVersions(t *testing.T) {
	tests := []struct {
		name        string
		versionJSON string
		wantVersion int
	}{
		{name: "legacy zero", versionJSON: `,"version":0`, wantVersion: 1},
		{name: "current", versionJSON: `,"version":1`, wantVersion: 1},
		{name: "legacy missing", versionJSON: ``, wantVersion: 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "devices.json")
			history := `{"devices":{}` + test.versionJSON + `}`
			if err := os.WriteFile(path, []byte(history), 0600); err != nil {
				t.Fatal(err)
			}
			store, existed, err := Load(path)
			if err != nil || !existed {
				t.Fatalf("Load() existed=%v, err=%v; want accepted history", existed, err)
			}
			if store.Version != test.wantVersion {
				t.Fatalf("Load() version = %d, want %d", store.Version, test.wantVersion)
			}
		})
	}
}

func deviceKey(i int) string {
	return fmt.Sprintf("aa:bb:cc:%02x:%02x:%02x", (i>>16)&0xff, (i>>8)&0xff, i&0xff)
}

func TestLoadCapsDeviceCountKeepingMostRecent(t *testing.T) {
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	store := emptyStore()
	total := MaxDevices + 100
	for i := 0; i < total; i++ {
		// Device i was last seen i minutes after the base time, so the
		// oldest 100 devices are exactly the excess over the cap.
		at := base.Add(time.Duration(i) * time.Minute)
		store.Devices[deviceKey(i)] = Seen{FirstSeen: at, LastSeen: at, LastIP: "192.168.1.1"}
	}
	data, err := json.Marshal(store)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "devices.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	loaded, existed, err := Load(path)
	if err != nil || !existed {
		t.Fatalf("Load() existed=%v, err=%v; want the over-cap file accepted, not rejected", existed, err)
	}
	if len(loaded.Devices) != MaxDevices {
		t.Fatalf("Load() kept %d devices, want the cap of %d", len(loaded.Devices), MaxDevices)
	}
	for i := 0; i < 100; i++ {
		if _, ok := loaded.Devices[deviceKey(i)]; ok {
			t.Fatalf("Load() kept oldest device %d, want the oldest excess dropped", i)
		}
	}
	for i := 100; i < total; i++ {
		if _, ok := loaded.Devices[deviceKey(i)]; !ok {
			t.Fatalf("Load() dropped recent device %d, want the most recent %d kept", i, MaxDevices)
		}
	}
}

func TestSaveCapsDeviceCountBeforeWriting(t *testing.T) {
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	store := emptyStore()
	total := MaxDevices + 100
	for i := 0; i < total; i++ {
		at := base.Add(time.Duration(i) * time.Minute)
		store.Devices[deviceKey(i)] = Seen{FirstSeen: at, LastSeen: at, LastIP: "192.168.1.1"}
	}
	path := filepath.Join(t.TempDir(), "devices.json")
	if err := Save(path, store); err != nil {
		t.Fatal(err)
	}
	if len(store.Devices) != total {
		t.Fatalf("Save() mutated the input store to %d devices, want %d", len(store.Devices), total)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var written Store
	if err := json.Unmarshal(data, &written); err != nil {
		t.Fatal(err)
	}
	if len(written.Devices) != MaxDevices {
		t.Fatalf("Save() wrote %d devices, want the cap of %d before Load", len(written.Devices), MaxDevices)
	}
	for i := 0; i < 100; i++ {
		if _, ok := written.Devices[deviceKey(i)]; ok {
			t.Fatalf("Save() wrote oldest device %d, want the oldest excess dropped", i)
		}
	}
	for i := 100; i < total; i++ {
		if _, ok := written.Devices[deviceKey(i)]; !ok {
			t.Fatalf("Save() dropped recent device %d, want the most recent %d kept", i, MaxDevices)
		}
	}

	loaded, existed, err := Load(path)
	if err != nil || !existed {
		t.Fatalf("Load() existed=%v, err=%v; want the capped saved history accepted", existed, err)
	}
	if !reflect.DeepEqual(loaded, written) {
		t.Fatalf("Load() after Save() did not preserve the capped written history")
	}
}

func TestCapDevicesToSizeMatchesBruteForce(t *testing.T) {
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	store := emptyStore()
	for i := 0; i < 8; i++ {
		key := fmt.Sprintf("key%d%s", i, strings.Repeat("k", (i*i*13)%31))
		at := base.Add(time.Duration(i) * time.Minute)
		store.Devices[key] = Seen{
			FirstSeen: at,
			LastSeen:  at,
			LastIP:    "192.168.1.1",
			Name:      strings.Repeat("n", (i*17)%23),
		}
	}
	full, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	empty := store
	empty.Devices = map[string]Seen{}
	emptyData, err := json.MarshalIndent(empty, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	keys := deviceKeysByRecency(store.Devices)
	for maxBytes := len(emptyData); maxBytes < len(full); maxBytes++ {
		got, err := capDevicesToSize(store, len(full), maxBytes)
		if err != nil {
			t.Fatal(err)
		}
		best := 0
		for count := 0; count <= len(keys); count++ {
			candidate := store
			candidate.Devices = keepDevices(store.Devices, keys[:count])
			data, err := json.MarshalIndent(candidate, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if len(data) <= maxBytes {
				best = count
			}
		}
		want := keepDevices(store.Devices, keys[:best])
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("capDevicesToSize(maxBytes=%d) kept %d devices, want %d", maxBytes, len(got), len(want))
		}
	}
}

func TestSaveRewritesAcceptedLargeHistoryWithinLoadLimit(t *testing.T) {
	at := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	store := emptyStore()
	const zoneLength = 1550
	lastIP := "fe80::1%" + strings.Repeat("z", zoneLength)
	for i := 0; i < MaxDevices; i++ {
		store.Devices[deviceKey(i)] = Seen{FirstSeen: at, LastSeen: at.Add(time.Duration(i) * time.Second), LastIP: lastIP}
	}
	compact, err := json.Marshal(store)
	if err != nil {
		t.Fatal(err)
	}
	if len(compact) > MaxLoadBytes {
		t.Fatalf("compact input is %d bytes, over the %d byte limit; adjust zoneLength", len(compact), MaxLoadBytes)
	}

	path := filepath.Join(t.TempDir(), "devices.json")
	if err := os.WriteFile(path, compact, 0600); err != nil {
		t.Fatal(err)
	}
	loaded, existed, err := Load(path)
	if err != nil || !existed {
		t.Fatalf("Load() existed=%v, err=%v; want the compact large history accepted", existed, err)
	}
	if len(loaded.Devices) != MaxDevices {
		t.Fatalf("Load() kept %d devices, want %d", len(loaded.Devices), MaxDevices)
	}
	if err := Save(path, loaded); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() > MaxLoadBytes {
		t.Fatalf("Save() rewrote the accepted history as %d bytes, over the %d byte load limit", info.Size(), MaxLoadBytes)
	}
	rewritten, existed, err := Load(path)
	if err != nil || !existed {
		t.Fatalf("Load() after Save() existed=%v, err=%v; want the rewritten history accepted", existed, err)
	}
	if len(rewritten.Devices) == 0 || len(rewritten.Devices) == MaxDevices {
		t.Fatalf("Save() kept %d devices, want a partial most-recent subset below %d", len(rewritten.Devices), MaxDevices)
	}
	if _, ok := rewritten.Devices[deviceKey(0)]; ok {
		t.Fatal("Save() kept the oldest device when the accepted history did not fit the load size limit")
	}
	if _, ok := rewritten.Devices[deviceKey(MaxDevices-1)]; !ok {
		t.Fatal("Save() dropped the most recently seen device when reducing the history to the load size limit")
	}
}

func TestLoadKeepsDevicesAtExactlyTheCap(t *testing.T) {
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	store := emptyStore()
	for i := 0; i < MaxDevices; i++ {
		at := base.Add(time.Duration(i) * time.Minute)
		store.Devices[deviceKey(i)] = Seen{FirstSeen: at, LastSeen: at, LastIP: "192.168.1.1"}
	}
	path := filepath.Join(t.TempDir(), "devices.json")
	if err := Save(path, store); err != nil {
		t.Fatal(err)
	}
	loaded, existed, err := Load(path)
	if err != nil || !existed {
		t.Fatalf("Load() existed=%v, err=%v; want the file accepted", existed, err)
	}
	if len(loaded.Devices) != MaxDevices {
		t.Fatalf("Load() kept %d devices, want all %d at exactly the cap", len(loaded.Devices), MaxDevices)
	}
}

func TestMaxGeneratedHistoryFitsLoadLimitAndRoundTrips(t *testing.T) {
	at := time.Date(9999, 12, 31, 23, 59, 59, 999999999, time.UTC)
	name := strings.Repeat("<", 64)
	store := Store{Version: 1, Devices: make(map[string]Seen, MaxDevices), LastCheck: at}
	for i := 0; i < MaxDevices; i++ {
		n := i + 1
		key := fmt.Sprintf("00:00:00:%02x:%02x:%02x", (n>>16)&0xff, (n>>8)&0xff, n&0xff)
		store.Devices[key] = Seen{FirstSeen: at, LastSeen: at, LastIP: "192.168.255.255", Name: name}
	}

	path := filepath.Join(t.TempDir(), "devices.json")
	if err := Save(path, store); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() > MaxLoadBytes {
		t.Fatalf("Save() wrote %d bytes for the maximum generated history, over the %d byte load limit", info.Size(), MaxLoadBytes)
	}

	loaded, existed, err := Load(path)
	if err != nil || !existed {
		t.Fatalf("Load() existed=%v, err=%v; want the maximum generated history accepted", existed, err)
	}
	if len(loaded.Devices) != MaxDevices {
		t.Fatalf("Load() kept %d devices, want all %d", len(loaded.Devices), MaxDevices)
	}
	if !reflect.DeepEqual(loaded, store) {
		t.Fatalf("Load() after Save() did not preserve the maximum generated history")
	}
}
