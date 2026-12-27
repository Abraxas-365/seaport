package connector

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Abraxas-365/seaport/internal/hosting"
)

// homes is a slot's volumes and its image's home, as Hosted finds them.
type homes struct {
	t   *testing.T
	cfg HostedConfig
}

func newHomes(t *testing.T, harness string) homes {
	return homes{t, HostedConfig{Harness: harness, Home: t.TempDir(), State: t.TempDir(), HomeImage: t.TempDir()}}
}

func (h homes) write(root, name, v string) {
	h.t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(v), 0o644); err != nil {
		h.t.Fatal(err)
	}
}

func (h homes) has(name, want string) {
	h.t.Helper()
	raw, err := os.ReadFile(filepath.Join(h.cfg.Home, name))
	if err != nil || string(raw) != want {
		h.t.Fatalf("~/%s = %q (%v), want %q", name, raw, err, want)
	}
}

func (h homes) gone(name string) {
	h.t.Helper()
	if _, err := os.Lstat(filepath.Join(h.cfg.Home, name)); !os.IsNotExist(err) {
		h.t.Fatalf("~/%s is still there (%v)", name, err)
	}
}

// start is what Hosted does with the home of a persistent slot.
func (h homes) start() {
	h.t.Helper()
	kept, err := syncHome(h.cfg)
	if err != nil {
		h.t.Fatal(err)
	}
	if err := linkState(h.cfg); err != nil {
		h.t.Fatal(err)
	}
	if err := linkHomeWork(h.cfg, kept); err != nil {
		h.t.Fatal(err)
	}
}

// A persistent home keeps everything the agent does in it, and takes what a
// new image changes.
func TestSyncHome(t *testing.T) {
	h := newHomes(t, hosting.HarnessRness)
	img := h.cfg.HomeImage
	for name, v := range map[string]string{".bashrc": "v1", ".profile": "v1", "edited": "v1", "removed": "v1",
		"dropped/tool": "v1", ".rness/init.lua": "v1", ".rness/skills/old/SKILL.md": "v1"} {
		h.write(img, name, v)
	}
	if err := os.Symlink(".bashrc", filepath.Join(img, "link")); err != nil {
		t.Fatal(err)
	}
	// Docker fills a new volume with the image's home, modes included.
	for _, root := range []string{img, h.cfg.Home} {
		h.write(root, "readonly", "v1")
		if err := os.Chmod(filepath.Join(root, "readonly"), 0o444); err != nil {
			t.Fatal(err)
		}
	}
	h.start()
	h.has(".bashrc", "v1")
	h.has("link", "v1")
	h.gone("readonly.seaport-old")

	h.write(h.cfg.Home, "work/app/main.go", "wip")
	h.write(h.cfg.Home, ".ssh/config", "mine")
	h.write(h.cfg.Home, "Downloads/report.pdf", "pdf")
	h.write(h.cfg.Home, ".profile", "mine")
	h.write(h.cfg.Home, "edited", "mine")
	h.write(h.cfg.Home, "new", "mine")
	h.write(h.cfg.Home, ".rness/init.lua", "mine")
	h.write(h.cfg.Home, ".rness/plans/p.md", "plan")
	h.write(h.cfg.Home, ".rness/sessions/S/log", "events")
	if err := os.Remove(filepath.Join(h.cfg.Home, "removed")); err != nil {
		t.Fatal(err)
	}

	check := func() {
		t.Helper()
		h.has("work/app/main.go", "wip")
		h.has(".ssh/config", "mine")
		h.has("Downloads/report.pdf", "pdf")
		h.has(".profile", "mine")
		h.has(".rness/plans/p.md", "plan")
		h.has(".rness/sessions/S/log", "events")
	}
	// The same image again: the agent's home as it left it, but the
	// harness's configuration, which is the image's.
	h.start()
	check()
	h.has("edited", "mine")
	h.has(".rness/init.lua", "v1")

	// A new image.
	h.write(img, ".bashrc", "v2")
	h.write(img, "edited", "v2")
	h.write(img, "new", "v2")
	h.write(img, ".rness/init.lua", "v2")
	for _, name := range []string{"dropped", ".rness/skills/old"} {
		if err := os.RemoveAll(filepath.Join(img, name)); err != nil {
			t.Fatal(err)
		}
	}
	h.start()
	check()
	h.has(".bashrc", "v2")
	h.gone(".bashrc.seaport-old")
	h.has("edited", "v2")
	h.has("edited.seaport-old", "mine")
	h.has("new", "v2")
	h.has("new.seaport-old", "mine")
	h.has(".rness/init.lua", "v2")
	h.gone("dropped")
	h.gone(".rness/skills/old")

	// A second conflict on the same file keeps both of the agent's versions.
	h.write(h.cfg.Home, "edited", "mine again")
	h.write(img, "edited", "v3")
	h.start()
	h.has("edited", "v3")
	h.has("edited.seaport-old", "mine")
	h.has("edited.seaport-old-2", "mine again")
}

// What a start couldn't update stays as it is, and a list that can't be
// written doesn't keep the slot from starting.
func TestSyncHomeSkips(t *testing.T) {
	h := newHomes(t, hosting.HarnessRness)
	h.write(h.cfg.HomeImage, "conf/a", "v1")
	h.start()
	// The agent moved the directory and left a link to nowhere.
	conf := filepath.Join(h.cfg.Home, "conf")
	if err := os.Rename(conf, conf+"2"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("conf3", conf); err != nil {
		t.Fatal(err)
	}
	h.start()
	if err := os.Rename(conf+"2", conf+"3"); err != nil {
		t.Fatal(err)
	}
	h.write(h.cfg.HomeImage, "conf/a", "v2")
	h.start()
	h.has("conf3/a", "v2")
	h.gone("conf3/a.seaport-old") // it was still known as the image's

	if err := os.Mkdir(filepath.Join(h.cfg.Home, homeSynced+".tmp"), 0o700); err != nil {
		t.Fatal(err)
	}
	h.write(h.cfg.HomeImage, "conf/a", "v3")
	h.start()
	h.has("conf/a", "v3")
}

// A home is never lost to an odd start: its list unreadable, the agent's
// own directory where a link was, a file where the image has a directory.
func TestSyncHomeOddHomes(t *testing.T) {
	h := newHomes(t, hosting.HarnessRness)
	h.write(h.cfg.HomeImage, "conf/a", "v1")
	h.write(h.cfg.HomeImage, "z", "v1")
	h.write(h.cfg.Home, "conf", "the agent's file")
	h.start()
	h.has("conf", "the agent's file")
	h.has("z", "v1")

	cache := filepath.Join(h.cfg.Home, ".cache")
	if err := os.Remove(cache); err != nil {
		t.Fatal(err)
	}
	h.write(h.cfg.Home, ".cache/own", "x")
	h.write(h.cfg.Home, "work", "x")
	h.write(h.cfg.Home, homeSynced, "{broken")
	h.start()
	h.has(".cache/own", "x")
	h.has("work", "x")
	h.has("z", "v1")
}

// Claude Code's config dir is seeded from the image's copy, since in a kept
// home ~/.claude is already the link into the state volume.
func TestSyncHomeClaudeCode(t *testing.T) {
	h := newHomes(t, hosting.HarnessClaudeCode)
	h.write(h.cfg.HomeImage, ".claude/settings.json", "v1")
	h.write(h.cfg.HomeImage, ".claude.json", "v1")
	h.start()
	h.has(".claude/settings.json", "v1")
	h.has(".claude.json", "v1")
	h.write(h.cfg.Home, ".claude/.credentials.json", "signed in")
	h.write(h.cfg.Home, ".claude/projects/s.jsonl", "events")
	h.write(h.cfg.Home, ".claude.json", "mine")
	h.write(h.cfg.HomeImage, ".claude/settings.json", "v2")
	h.start()
	h.has(".claude/settings.json", "v2")
	h.has(".claude/.credentials.json", "signed in")
	h.has(".claude/projects/s.jsonl", "events")
	h.has(".claude.json", "mine")
}

// The agent's own ~/.gitconfig outlives the run: its settings stay, and one
// git can't read (or a lock left behind) doesn't stop the slot.
func TestConfigureGitKeptHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	cfg := HostedConfig{Home: home, Self: "/opt/seaport/bin/seaport"}
	conf := filepath.Join(home, ".gitconfig")
	get := func(key string) string {
		out, _ := exec.Command("git", "config", "--global", "--get-all", key).Output()
		return strings.TrimSpace(string(out))
	}
	for name, body := range map[string]string{
		"kept":   "[alias]\n\tst = status\n[credential]\n\thelper = a\n\thelper = b\n",
		"broken": "[alias\n",
	} {
		if err := os.WriteFile(conf, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(conf+".lock", nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := configureGit(context.Background(), cfg, hosting.Workspace{Slot: "soporte-1"}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := get("credential.helper"); got != "!'/opt/seaport/bin/seaport' git-credential" || get("user.name") != "soporte-1" {
			t.Fatalf("%s: helper %q, name %q", name, got, get("user.name"))
		}
		if name == "kept" && get("alias.st") != "status" {
			t.Fatal("the agent's alias is gone")
		}
	}
	if _, err := os.Stat(conf + ".broken"); err != nil {
		t.Fatalf("the broken config wasn't kept: %v", err)
	}
}
