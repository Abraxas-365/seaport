package hostingdocker

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Abraxas-365/seaport/internal/errx"
	"github.com/Abraxas-365/seaport/internal/hosting"
	"github.com/Abraxas-365/seaport/internal/identity"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// tail keeps the last maxLogBytes, cut at a line start.
func TestTail(t *testing.T) {
	var tl tail
	line := strings.Repeat("x", 99) + "\n"
	for range 3 * maxLogBytes / len(line) {
		_, _ = tl.Write([]byte(line))
	}
	_, _ = tl.Write([]byte("last\n"))
	out := tl.String()
	if len(out) > maxLogBytes || !strings.HasSuffix(out, "\nlast\n") || !strings.HasPrefix(out, "xxx") ||
		strings.Count(out, "\n") != len(out)/len(line)+1 {
		t.Fatalf("tail: %d bytes, starts %q, ends %q", len(out), out[:5], out[len(out)-10:])
	}
	var short tail
	_, _ = short.Write([]byte("a\nb\n"))
	if short.String() != "a\nb\n" {
		t.Fatalf("short tail: %q", short.String())
	}
}

// Logs reads a slot container's stdout and stderr, timestamped, its last
// lines only; a slot with no container is NotFound.
func TestLogs(t *testing.T) {
	r := dockerRuntime(t)
	pullPlain(t, r)
	ctx := context.Background()
	ref := hosting.SlotRef{Organization: identity.OrganizationID(identity.NewAgentID()), Agent: identity.NewAgentID(), Index: 1}
	if _, err := r.Logs(ctx, ref, 10); !errx.IsType(err, errx.TypeNotFound) {
		t.Fatalf("no container: %v", err)
	}
	name := containerName(ref)
	c, err := r.api.ContainerCreate(ctx, client.ContainerCreateOptions{Name: name, Image: plainImage,
		// stdout and stderr are copied apart: space them so their order is the timestamps'.
		Config: &container.Config{Entrypoint: []string{"sh", "-c", "echo one; sleep 0.2; echo two >&2; sleep 0.2; echo three"}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = r.api.ContainerRemove(context.Background(), c.ID, client.ContainerRemoveOptions{Force: true})
	})
	if _, err := r.api.ContainerStart(ctx, c.ID, client.ContainerStartOptions{}); err != nil {
		t.Fatal(err)
	}
	wait := r.api.ContainerWait(ctx, c.ID, client.ContainerWaitOptions{})
	select {
	case err := <-wait.Error:
		t.Fatal(err)
	case <-wait.Result:
	}
	all, err := r.Logs(ctx, ref, 10)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(all), "\n")
	if len(lines) != 3 || !strings.HasSuffix(lines[0], " one") || !strings.HasSuffix(lines[1], " two") ||
		!strings.HasPrefix(lines[0], "20") {
		t.Fatalf("logs: %q", all)
	}
	last, err := r.Logs(ctx, ref, 1)
	if err != nil || !strings.HasSuffix(strings.TrimSpace(last), " three") || strings.Count(last, "\n") != 1 {
		t.Fatalf("last line: %q %v", last, err)
	}
}

// Exec runs a command in a slot's running container, as uid 1000, with
// stdin fed and stdout+stderr read, and answers its exit code; another
// run's container, or none, is refused.
func TestExec(t *testing.T) {
	r := dockerRuntime(t)
	pullPlain(t, r)
	ctx := context.Background()
	ref := hosting.SlotRef{Organization: identity.OrganizationID(identity.NewAgentID()), Agent: identity.NewAgentID(), Index: 1}
	if _, err := r.Exec(ctx, ref, "", []string{"true"}, nil, io.Discard); !errx.IsType(err, errx.TypeNotFound) {
		t.Fatalf("no container: %v", err)
	}
	c, err := r.api.ContainerCreate(ctx, client.ContainerCreateOptions{Name: containerName(ref), Image: plainImage,
		Config: &container.Config{Entrypoint: []string{"sleep", "60"}, Labels: map[string]string{hosting.LabelRun: "run-1"}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = r.api.ContainerRemove(context.Background(), c.ID, client.ContainerRemoveOptions{Force: true})
	})
	if _, err := r.api.ContainerStart(ctx, c.ID, client.ContainerStartOptions{}); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	code, err := r.Exec(ctx, ref, "run-1", []string{"sh", "-c", "read x; echo got $x; id -u; echo oops >&2; exit 3"},
		strings.NewReader("hello\n"), &out)
	// stdout and stderr are two pipes Docker reads concurrently: each keeps
	// its order, but not their order relative to each other.
	var stdout, stderr []string
	for _, l := range strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n") {
		if l == "oops" {
			stderr = append(stderr, l)
		} else {
			stdout = append(stdout, l)
		}
	}
	if err != nil || code != 3 || strings.Join(stdout, ",") != "got hello,1000" || len(stderr) != 1 {
		t.Fatalf("exec: %d %q %v", code, out.String(), err)
	}
	if _, err := r.Exec(ctx, ref, "run-2", []string{"true"}, nil, io.Discard); !errx.IsType(err, errx.TypeBusiness) {
		t.Fatalf("another run: %v", err)
	}
	// ctx ending ends a command waiting on stdin.
	pr, _ := io.Pipe()
	short, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	if _, err := r.Exec(short, ref, "", []string{"sh", "-c", "read x"}, pr, io.Discard); err == nil {
		t.Fatal("exec outlived its context")
	}
}

// A persistent slot keeps its whole home between runs when its image can
// keep it up to date; an ephemeral one, or an older image, starts on the
// image's home each time. Remove takes the home's volume too.
func TestStartKeepsTheHome(t *testing.T) {
	r := dockerRuntime(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	id := strings.ReplaceAll(identity.NewAgentID().String()[:8], "-", "")
	// The "agent" leaves a file in its home the first time and says whether
	// it found one from an earlier run.
	entry := "\nENTRYPOINT [\"sh\", \"-c\", \"test -e ~/work/f && echo kept || echo fresh; mkdir -p ~/work; touch ~/work/f; id -u; sleep 300\"]\nENV HOME=/home/agent"
	both := hosting.LabelHomeCopy + `="1" ` + hosting.LabelHomeSync + `="1"`
	current, old := "seaport-test-home-"+id+":new", "seaport-test-home-"+id+":old"
	fakeBase(t, r, current, both+entry)
	fakeBase(t, r, old, hosting.LabelHomeSync+`="1"`+entry)
	for _, c := range []struct {
		name, image string
		persistent  bool
		want        string
	}{
		{"persistent", current, true, "kept"},
		{"ephemeral", current, false, "fresh"},
		{"older image", old, true, "fresh"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ref := hosting.SlotRef{Organization: identity.OrganizationID(identity.NewAgentID()), Agent: identity.NewAgentID(), Index: 1}
			t.Cleanup(func() { _ = r.Remove(context.Background(), ref) })
			var out string
			for _, run := range []string{"run-1", "run-2"} {
				if err := r.Start(ctx, hosting.StartSlot{Slot: ref, Run: run, Name: "soporte-1", Port: "test-" + id,
					Image: c.image, Persistent: c.persistent, Resources: hosting.Resources{CPUs: 1, MemoryMB: 256}}); err != nil {
					t.Fatal(err)
				}
				for out = ""; !strings.Contains(out, "1000\n"); time.Sleep(100 * time.Millisecond) {
					var err error
					if out, err = r.Logs(ctx, ref, 10); err != nil {
						t.Fatal(err)
					}
				}
				if run == "run-1" && !strings.Contains(out, "fresh") {
					t.Fatalf("first run: %q", out)
				}
				if err := r.Stop(ctx, ref, run); err != nil {
					t.Fatal(err)
				}
			}
			if !strings.Contains(out, c.want) {
				t.Fatalf("second run: %q, want %s", out, c.want)
			}
			if err := r.Remove(ctx, ref); err != nil {
				t.Fatal(err)
			}
			if _, err := r.api.VolumeInspect(ctx, homeVolume(ref), client.VolumeInspectOptions{}); err == nil {
				t.Fatal("the home's volume is still there")
			}
		})
	}
}
