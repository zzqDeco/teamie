package httpx

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUnsupportedCapabilitiesRemainOffAndBadReloadFailsClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "flags.json")
	if e := os.WriteFile(path, []byte(`{"revision":"one","flags":{"auth.public_signup":true,"im.message.edit":true,"im.attachments.upload":true,"im.presence.publish":true,"im.threads.create":true}}`), 0600); e != nil {
		t.Fatal(e)
	}
	f := Flags{Path: path}
	s := f.Load()
	if s.Revision != "one" || s.Flags["auth.public_signup"] || !s.Flags["im.message.edit"] || !s.Flags["im.attachments.upload"] || !s.Flags["im.presence.publish"] || s.Flags["im.dm.create"] {
		t.Fatal("flags do not intersect implementation")
	}
	if _, exists := s.Flags["im.threads.create"]; exists {
		t.Fatal("removed threads flag unexpectedly appeared in capabilities")
	}
	for _, key := range []string{"agents.enabled", "agents.create", "agents.update", "agents.delete", "agents.discover"} {
		if s.Flags[key] || (Flags{}).Load().Flags[key] {
			t.Fatalf("missing v1 flag unexpectedly enables %s", key)
		}
	}
	if e := os.WriteFile(path, []byte(`bad`), 0600); e != nil {
		t.Fatal(e)
	}
	for _, enabled := range f.Load().Flags {
		if enabled {
			t.Fatal("bad reload enabled writes")
		}
	}
}

func TestPrivateContextFlagDoesNotBecomeBrowserCapability(t *testing.T) {
	path := filepath.Join(t.TempDir(), "flags.json")
	if err := os.WriteFile(path, []byte(`{"revision":"context-engineering-v1","flags":{"agents.enabled":true,"agents.context.v1":true,"agents.runtime.v3":true,"agents.tasks.execute":true}}`), 0600); err != nil {
		t.Fatal(err)
	}
	f := Flags{Path: path}
	loaded := f.Load()
	for _, priv := range []string{"agents.context.v1", "agents.runtime.v3", "agents.tasks.execute"} {
		if _, exists := loaded.Flags[priv]; exists {
			t.Fatalf("private execution flag %q entered public browser capabilities", priv)
		}
	}
	if !f.Enabled("agents.runtime.v3") || !f.Enabled("agents.tasks.execute") {
		t.Fatal("internal execution flags must remain queryable via Enabled()")
	}
	if (Flags{}).Enabled("agents.runtime.v3") || (Flags{}).Enabled("agents.tasks.execute") {
		t.Fatal("internal execution flags must default to false when no flag file is configured")
	}
	if !loaded.Flags["agents.enabled"] {
		t.Fatal("filtering private flags changed the ordinary Agent capability")
	}
	if !loaded.Flags["im.announcements.publish"] {
		t.Fatal("expected im.announcements.publish to default on when omitted from valid older flag files")
	}
	if !loaded.Flags["im.push.web"] {
		t.Fatal("expected im.push.web to default on when omitted from valid older flag files")
	}
	if err := os.WriteFile(path, []byte(`{"revision":"announcements-off","flags":{"im.announcements.publish":false,"im.push.web":false}}`), 0600); err != nil {
		t.Fatal(err)
	}
	disabled := (Flags{Path: path}).Load()
	if disabled.Flags["im.announcements.publish"] {
		t.Fatal("expected explicit im.announcements.publish=false to disable announcement publishing")
	}
	if disabled.Flags["im.push.web"] {
		t.Fatal("expected explicit im.push.web=false to disable web push")
	}
}

func TestDefaultFeatureFlagsEnableIMCollaborationCapabilities(t *testing.T) {
	defaultPath := filepath.Join("..", "..", "deploy", "feature-flags.default.json")
	loaded := (Flags{Path: defaultPath}).Load()
	if loaded.Revision != "im-collab-v3" {
		t.Fatalf("expected revision im-collab-v3, got %q", loaded.Revision)
	}
	for _, key := range []string{
		"im.messages.forward",
		"im.messages.pin",
		"im.messages.save",
		"im.unread.mark",
		"im.mentions.broadcast",
		"im.push.web",
	} {
		if !loaded.Flags[key] {
			t.Fatalf("expected %s enabled in default feature flags", key)
		}
		if !(Flags{}).Load().Flags[key] {
			t.Fatalf("expected %s enabled in built-in default snapshot", key)
		}
	}
}

func TestFlagsCacheIsolatesMutationsAndFailsClosedOnChangeOrDelete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "flags.json")
	if err := os.WriteFile(path, []byte(`{"revision":"v1","flags":{"im.dm.create":true,"im.group.create":true}}`), 0600); err != nil {
		t.Fatal(err)
	}
	f := Flags{Path: path}

	// Mutating the returned Load() map must never corrupt cached state or Enabled().
	snap := f.Load()
	if !snap.Flags["im.dm.create"] || !f.Enabled("im.dm.create") {
		t.Fatal("expected im.dm.create to be enabled initially")
	}
	snap.Flags["im.dm.create"] = false
	if !f.Load().Flags["im.dm.create"] || !f.Enabled("im.dm.create") {
		t.Fatal("mutating Load().Flags corrupted cached flag state")
	}

	// Built-in default snapshot must also clone on Load().
	defSnap := (Flags{}).Load()
	defSnap.Flags["im.dm.create"] = false
	if !(Flags{}).Load().Flags["im.dm.create"] || !(Flags{}).Enabled("im.dm.create") {
		t.Fatal("mutating default Load().Flags corrupted built-in default state")
	}

	// Atomic file replacement (same size possible, new inode) must reload immediately.
	tmpPath := path + ".next"
	if err := os.WriteFile(tmpPath, []byte(`{"revision":"v2","flags":{"im.dm.create":false,"im.group.create":true}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		t.Fatal(err)
	}
	if f.Enabled("im.dm.create") || f.Load().Revision != "v2" {
		t.Fatalf("expected atomic rename reload to v2 with im.dm.create=false, got rev=%q enabled=%v", f.Load().Revision, f.Enabled("im.dm.create"))
	}

	// Corrupting the file must immediately fail closed.
	if err := os.WriteFile(path, []byte(`{bad json`), 0600); err != nil {
		t.Fatal(err)
	}
	if f.Enabled("im.group.create") || f.Load().Revision != "invalid-flags" {
		t.Fatal("expected corrupted flags file to fail closed immediately")
	}

	// Deleting the file after a valid load must fail closed immediately.
	if err := os.WriteFile(path, []byte(`{"revision":"v3","flags":{"im.group.create":true}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if !f.Enabled("im.group.create") {
		t.Fatal("expected v3 reload to re-enable im.group.create")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if f.Enabled("im.group.create") || f.Load().Revision != "invalid-flags" {
		t.Fatal("expected deleted flags file to fail closed immediately")
	}
}
