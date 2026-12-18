package isolation

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestDockerEnvForwardsHostDaemon(t *testing.T) {
	t.Setenv("SBX_DAEMON", "tcp://old:2375")
	d := &Docker{HostDaemon: "tcp://host:2375"}
	env := d.env()
	var found bool
	for _, entry := range env {
		if entry == "SBX_DAEMON=tcp://host:2375" {
			found = true
		}
		if strings.HasPrefix(entry, "SBX_DAEMON=") && entry != "SBX_DAEMON=tcp://host:2375" {
			t.Fatalf("duplicate SBX_DAEMON entry %q", entry)
		}
	}
	if !found {
		t.Fatal("host daemon not forwarded")
	}
	if d.HostDaemon == "" {
		t.Fatal("empty host daemon should skip forwarding")
	}
}

func TestDockerSbxPathOverride(t *testing.T) {
	d := &Docker{SbxPath: "/custom/sbx"}
	if d.sbxPath() != "/custom/sbx" {
		t.Fatalf("sbxPath = %q", d.sbxPath())
	}
	def := &Docker{}
	if def.sbxPath() != "sbx" {
		t.Fatalf("default sbxPath = %q", def.sbxPath())
	}
}

func TestDockerExecAndStopRequireHandle(t *testing.T) {
	d := &Docker{}
	if _, err := d.Exec(context.Background(), Handle{}, "opencode", "--version"); err == nil {
		t.Fatal("exec without handle accepted")
	}
	if err := d.Stop(context.Background(), Handle{}); err != nil {
		t.Fatalf("stop without handle should be a no-op: %v", err)
	}
}

func TestSandboxIDUnique(t *testing.T) {
	a, err := sandboxID()
	if err != nil {
		t.Fatal(err)
	}
	b, err := sandboxID()
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("sandbox IDs are not unique")
	}
	if !strings.HasPrefix(a, "ap-") || !strings.HasPrefix(b, "ap-") {
		t.Fatal("sandbox ID missing ap- prefix")
	}
}

func TestParseProfileReadsManifestExecution(t *testing.T) {
	raw, err := os.ReadFile("../../../project.yaml")
	if err != nil {
		t.Skipf("repository project.yaml unavailable: %v", err)
	}
	profile, err := ParseProfile(raw)
	if err != nil {
		t.Fatalf("repository profile rejected: %v", err)
	}
	if profile.Backend != BackendDockerSandboxes || profile.Image == "" || len(profile.WritableAllowlist) == 0 || len(profile.EgressAllowlist) == 0 {
		t.Fatalf("repository profile incomplete: %+v", profile)
	}
}
