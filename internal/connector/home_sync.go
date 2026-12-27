package connector

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Abraxas-365/seaport/internal/errx"
	"github.com/Abraxas-365/seaport/internal/hosting"
)

// homeSynced lists, in a persistent home, what the last syncHome took from
// the image (path → fingerprint). A home that has it has been set up
// before: what is there is the agent's.
const homeSynced = ".seaport-image.json"

// syncHome brings a persistent home (a volume, kept between runs) up to
// date with what the slot's image ships (cfg.HomeImage). A file the image
// changed since the last start is replaced (the agent's, if it had edited
// it or made its own, is kept next to it as <name>.seaport-old) and one it
// no longer ships is removed; everything else is left as the agent has it,
// its edits to an unchanged file of the image included (one it deleted
// comes back). What the image ships of the harness's own configuration
// (~/.rness) is always the image's; the files the agent added there stay.
// What linkState and linkHomeWork keep in the state volume isn't touched.
// kept tells whether an earlier run had set this home up.
func syncHome(cfg HostedConfig) (kept bool, err error) {
	list := filepath.Join(cfg.Home, homeSynced)
	old := map[string]string{}
	if raw, err := os.ReadFile(list); err == nil {
		kept = true
		if err := json.Unmarshal(raw, &old); err != nil {
			slog.Warn("the home's list of image files is unreadable; taking the image's files again", "err", err)
			old = map[string]string{}
		}
	}
	now := map[string]string{}
	var skipped []string // couldn't be updated: what is there stays, and the next start tries again
	skip := func(rel string, err, next error) error {
		skipped = append(skipped, filepath.ToSlash(rel))
		return skipOrFail(cfg.Harness, rel, err, next)
	}
	err = filepath.WalkDir(cfg.HomeImage, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(cfg.HomeImage, p)
		if rel == "." {
			return nil
		}
		if rel == homeSynced || linkedInHome(cfg.Harness, rel) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		dst := filepath.Join(cfg.Home, rel)
		if d.IsDir() {
			if err := syncDir(p, dst, harnessOwned(cfg.Harness, rel)); err != nil {
				return skip(rel, err, filepath.SkipDir)
			}
			return nil
		}
		want, err := fingerprint(p)
		if err != nil {
			return skip(rel, err, nil)
		}
		if want == "" { // a socket, a device…
			return nil
		}
		if err := syncFile(p, dst, want, old[filepath.ToSlash(rel)], harnessOwned(cfg.Harness, rel)); err != nil {
			return skip(rel, err, nil)
		}
		now[filepath.ToSlash(rel)] = want
		return nil
	})
	if err != nil {
		return kept, errx.Wrap(err, "update the home from the image", errx.TypeInternal)
	}
	for rel, had := range old {
		local := filepath.FromSlash(rel)
		if _, still := now[rel]; still || !filepath.IsLocal(local) || linkedInHome(cfg.Harness, local) {
			continue
		}
		if slices.ContainsFunc(skipped, func(s string) bool { return rel == s || strings.HasPrefix(rel, s+"/") }) {
			now[rel] = had
			continue
		}
		p := filepath.Join(cfg.Home, local)
		if got, err := fingerprint(p); err == nil && got != "" && (got == had || harnessOwned(cfg.Harness, local)) {
			_ = os.Remove(p)
			pruneEmpty(filepath.Dir(p), cfg.Home)
		}
	}
	raw, err := json.Marshal(now)
	if err != nil {
		return kept, errx.Wrap(err, "record the home's image files", errx.TypeInternal)
	}
	// Without the new list the next start compares with the older one; a full
	// volume must not keep the agent from starting (it may be the one to
	// clean it).
	if err = os.WriteFile(list+".tmp", raw, 0o600); err == nil {
		err = os.Rename(list+".tmp", list)
	}
	if err != nil {
		slog.Warn("could not record the home's image files", "err", err)
	}
	return kept, nil
}

// linkedInHome tells whether rel lives in the state volume (linkState,
// linkHomeWork).
func linkedInHome(harness, rel string) bool {
	top, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
	if slices.Contains(homeWork, top) {
		return true
	}
	for _, p := range harnessState[harness] {
		if s := filepath.ToSlash(rel); s == p.home || strings.HasPrefix(s, p.home+"/") {
			return true
		}
	}
	return false
}

// harnessOwned tells whether rel is the harness's configuration, which is
// the image's at every start (Claude Code's is seeded by linkState).
func harnessOwned(harness, rel string) bool {
	root := hosting.HomeRoot(harness)
	return root != "" && strings.HasPrefix(filepath.ToSlash(rel)+"/", root+"/")
}

// skipOrFail: a file of the home that can't be updated is logged and left
// (one odd file must not keep the agent from starting), unless it is the
// harness's configuration.
func skipOrFail(harness, rel string, err, skip error) error {
	if harnessOwned(harness, rel) {
		return err
	}
	slog.Warn("could not update a file of the home from the image; leaving it", "path", rel, "err", err)
	return skip
}

// syncDir makes dst a directory as the image's from; one that is there
// (or a link to one) is left as it is. Something else the agent put there
// is replaced only with force.
func syncDir(from, dst string, force bool) error {
	if fi, err := os.Stat(dst); err == nil && fi.IsDir() {
		return nil
	}
	fi, err := os.Stat(from)
	if err != nil {
		return err
	}
	if force {
		_ = os.Remove(dst)
	}
	if err := os.Mkdir(dst, 0o700); err != nil {
		return err
	}
	return os.Chmod(dst, fi.Mode().Perm()|0o700)
}

// syncFile puts the image's file (or link) from, of fingerprint want, at
// dst, unless the image hasn't changed it since the last start (had) and
// something is there. force: the image's always wins.
func syncFile(from, dst, want, had string, force bool) error {
	fi, err := os.Lstat(dst)
	switch {
	case err != nil && !os.IsNotExist(err):
		return err
	case err == nil && !force && (want == had || fi.IsDir()):
		return nil
	case err == nil:
		got, err := fingerprint(dst)
		if err == nil && got == want {
			return nil
		}
		if !force && got != had {
			if err := os.Rename(dst, backupName(dst)); err != nil {
				return err
			}
		}
		if fi.IsDir() {
			if err := os.RemoveAll(dst); err != nil {
				return err
			}
		}
	}
	tmp := dst + ".seaport-tmp"
	_ = os.Remove(tmp)
	src, err := os.Lstat(from)
	if err != nil {
		return err
	}
	if src.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(from)
		if err != nil {
			return err
		}
		if err := os.Symlink(target, tmp); err != nil {
			return err
		}
	} else if err := copyFile(from, tmp, src.Mode().Perm()|0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// backupName is where the agent's version of p goes: <p>.seaport-old, or
// the first free <p>.seaport-old-<n> (an earlier one is never replaced).
func backupName(p string) string {
	name := p + ".seaport-old"
	for n := 2; ; n++ {
		if _, err := os.Lstat(name); err != nil {
			return name
		}
		name = fmt.Sprintf("%s.seaport-old-%d", p, n)
	}
}

func copyFile(from, to string, mode os.FileMode) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chmod(to, mode)
}

// fingerprint is what p is: a file's mode and content, a link's target; ""
// for anything else. A read-only file counts as the writable copy syncFile
// makes of it.
func fingerprint(p string) (string, error) {
	fi, err := os.Lstat(p)
	if err != nil {
		return "", err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(p)
		return "link:" + target, err
	}
	if !fi.Mode().IsRegular() {
		return "", nil
	}
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%o:%s", fi.Mode().Perm()|0o600, hex.EncodeToString(sum.Sum(nil))), nil
}
