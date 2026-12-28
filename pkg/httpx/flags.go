package httpx

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"strings"
	"sync"
)

// Snapshot represents a loaded feature-flag configuration snapshot.
type Snapshot struct {
	Revision string          `json:"revision"`
	Flags    map[string]bool `json:"flags"`
}

// Flags loads and validates feature flags from an optional JSON file path.
type Flags struct {
	Path string
}

// Implemented lists all feature flags supported by this binary build.
var Implemented = map[string]bool{
	"agents.enabled": true, "agents.create": true, "agents.update": true, "agents.delete": true, "agents.discover": true,
	"agents.runtime.v3": true, "agents.tasks.execute": true,
	"auth.public_signup": false, "auth.password_reset": true, "im.dm.create": true, "im.group.create": true, "im.channel.create": true,
	"im.message.edit": true, "im.message.retract": true, "im.message.mentions": true, "im.typing.publish": true,
	"im.presence.publish": true, "im.attachments.upload": true, "im.reactions.create": true,
	"im.read_receipts.view": true, "im.notifications.configure": true, "im.marketplace.enabled": true,
	"im.announcements.publish": true,
	"im.messages.forward": true, "im.messages.pin": true, "im.messages.save": true,
	"im.unread.mark": true, "im.mentions.broadcast": true, "im.push.web": true,
}

var defaultEnabledWhenOmitted = map[string]bool{
	"im.announcements.publish": true,
	"im.push.web":              true,
}

type cachedFlagsEntry struct {
	info           os.FileInfo
	modTimeNano    int64
	size           int64
	revision       string
	immutableFlags map[string]bool
}

const maxCachedFlagPaths = 64

var (
	defaultImmutableFlags = buildDefaultFlags()
	closedImmutableFlags  = buildClosedFlags()

	flagsCacheMu sync.RWMutex
	flagsCache   = map[string]cachedFlagsEntry{}
)

func buildDefaultFlags() map[string]bool {
	out := make(map[string]bool, len(Implemented))
	for k, v := range Implemented {
		out[k] = v && k != "auth.public_signup" && !strings.HasPrefix(k, "agents.")
	}
	return out
}

func buildClosedFlags() map[string]bool {
	out := make(map[string]bool, len(Implemented))
	for k := range Implemented {
		out[k] = false
	}
	return out
}

func (f Flags) loadImmutable() (string, map[string]bool) {
	if f.Path == "" {
		return "default-v1", defaultImmutableFlags
	}
	info, err := os.Stat(f.Path)
	if err != nil {
		flagsCacheMu.Lock()
		delete(flagsCache, f.Path)
		flagsCacheMu.Unlock()
		return "invalid-flags", closedImmutableFlags
	}
	modNano := info.ModTime().UnixNano()
	size := info.Size()

	flagsCacheMu.RLock()
	entry, ok := flagsCache[f.Path]
	flagsCacheMu.RUnlock()
	if ok && os.SameFile(entry.info, info) && entry.modTimeNano == modNano && entry.size == size {
		return entry.revision, entry.immutableFlags
	}

	b, readErr := os.ReadFile(f.Path)
	var requested Snapshot
	if readErr != nil || json.Unmarshal(b, &requested) != nil || requested.Revision == "" || requested.Flags == nil {
		flagsCacheMu.Lock()
		delete(flagsCache, f.Path)
		flagsCacheMu.Unlock()
		return "invalid-flags", closedImmutableFlags
	}
	resolved := make(map[string]bool, len(Implemented))
	for k, v := range Implemented {
		flagVal, present := requested.Flags[k]
		if !present && defaultEnabledWhenOmitted[k] {
			flagVal = true
		}
		resolved[k] = v && flagVal
	}

	flagsCacheMu.Lock()
	if len(flagsCache) >= maxCachedFlagPaths {
		clear(flagsCache)
	}
	flagsCache[f.Path] = cachedFlagsEntry{
		info:           info,
		modTimeNano:    modNano,
		size:           size,
		revision:       requested.Revision,
		immutableFlags: resolved,
	}
	flagsCacheMu.Unlock()
	return requested.Revision, resolved
}

// Load reads and intersects the feature-flag file with Implemented capabilities, failing closed on error.
// The returned Flags map is always a fresh copy safe for callers to mutate.
func (f Flags) Load() Snapshot {
	rev, flags := f.loadImmutable()
	return Snapshot{
		Revision: rev,
		Flags:    maps.Clone(flags),
	}
}

// Enabled checks whether a single capability flag is enabled without allocating a snapshot copy.
func (f Flags) Enabled(key string) bool {
	_, flags := f.loadImmutable()
	return flags[key]
}

// Validate checks that a configured FEATURE_FLAGS_FILE can be loaded cleanly.
func (f Flags) Validate() error {
	if f.Path != "" {
		rev, _ := f.loadImmutable()
		if rev == "invalid-flags" {
			return fmt.Errorf("FEATURE_FLAGS_FILE is missing or invalid")
		}
	}
	return nil
}
