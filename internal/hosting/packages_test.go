package hosting

import (
	"slices"
	"strings"
	"testing"

	"github.com/Abraxas-365/seaport/internal/identity"
)

func TestAddPackages(t *testing.T) {
	have := []string{"jq", "ripgrep=13.0.0-4"}
	for name, c := range map[string]struct {
		want, out []string
		changed   bool
	}{
		"new, once, trimmed":        {[]string{" tree", "tree"}, []string{"jq", "ripgrep=13.0.0-4", "tree"}, true},
		"there already":             {[]string{"jq"}, have, false},
		"no version keeps the pin":  {[]string{"ripgrep"}, have, false},
		"a version replaces in it":  {[]string{"jq=1.6-2"}, []string{"jq=1.6-2", "ripgrep=13.0.0-4"}, true},
		"the same version":          {[]string{"ripgrep=13.0.0-4"}, have, false},
		"another version, in place": {[]string{"ripgrep=14.1.0-1"}, []string{"jq", "ripgrep=14.1.0-1"}, true},
	} {
		out, changed := AddPackages(have, c.want)
		if !slices.Equal(out, c.out) || changed != c.changed {
			t.Errorf("%s: %v %v", name, out, changed)
		}
	}
	if !slices.Equal(have, []string{"jq", "ripgrep=13.0.0-4"}) {
		t.Fatalf("changed its input: %v", have)
	}
}

func TestRequestPackagesValidate(t *testing.T) {
	request := func(packages ...string) error {
		return RequestPackages{Agent: identity.NewAgentID(), Conversation: identity.NewConversationID(), Packages: packages, Reason: "x"}.Validate()
	}
	for _, p := range []string{"ffmpeg", "g++", "libc6", "python3.11", "ripgrep=13.0.0-4", "git=1:2.39.5-0+deb12u2", strings.Repeat("a", 100)} {
		if err := request(p); err != nil {
			t.Errorf("%q: %v", p, err)
		}
	}
	for _, p := range []string{"", "-x", "--allow-unauthenticated", "a-", "a=", "a=1-", "a=b c", "a b", "a;b", "a\nb", "$(id)", "a/b", "A", strings.Repeat("a", 101)} {
		if request(p) == nil {
			t.Errorf("%q accepted", p)
		}
	}
	if request() == nil || request(slices.Repeat([]string{"a"}, MaxRequestPackages+1)...) == nil {
		t.Error("no packages, or too many, accepted")
	}
}

func TestUnknownPackage(t *testing.T) {
	for log, want := range map[string]string{
		"Reading lists\nE: Unable to locate package ffmpegg\n":                           "ffmpegg",
		"E: Package 'mongodb' has no installation candidate":                             "mongodb",
		"E: Version '9.9' for 'jq' was not found":                                        "jq=9.9",
		"W: Failed to fetch http://deb.debian.org/x\nE: Unable to locate package ffmpeg": "",
		"E: Unable to locate package $(id)":                                              "",
		"curl: (6) Could not resolve host":                                               "",
	} {
		if got := UnknownPackage(log); got != want {
			t.Errorf("%q: %q, want %q", log, got, want)
		}
	}
}

func FuzzUnknownPackage(f *testing.F) {
	for _, s := range []string{"E: Unable to locate package ffmpegg", "E: Package 'x' has no installation candidate",
		"E: Version '1-' for 'x' was not found", "E: Unable to locate package a;b", "Failed to fetch", "", "\xff"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, log string) {
		if got := UnknownPackage(log); got != "" && !packageName.MatchString(got) {
			t.Fatalf("not a package: %q", got)
		}
	})
}
