package release

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"testing"
)

const commit = "0123456789abcdef0123456789abcdef01234567"

func TestVersions(t *testing.T) {
	for tag, want := range map[string]Versions{
		"v0.0.0-rc.1":        {"0.0.1", "0.0.0.1", "0.0.0~rc.1-1", "0.0.0", "0.rc.1"},
		"v1.2.3-rc.10":       {"1.2.310", "1.2.3.10", "1.2.3~rc.10-1", "1.2.3", "0.rc.10"},
		"v255.255.654-rc.98": {"255.255.65498", "255.255.654.98", "255.255.654~rc.98-1", "255.255.654", "0.rc.98"},
		"v255.255.654":       {"255.255.65499", "255.255.654.99", "255.255.654-1", "255.255.654", "1"},
	} {
		got, err := versions(tag)
		if err != nil || got != want {
			t.Errorf("%s = %+v, %v, want %+v", tag, got, err, want)
		}
	}
	for _, tag := range []string{
		"", "1.2.3", "v1.2", "v1.2.3.4", "v1.02.3", "v01.2.3", "v1.2.03", "v1.2.3+meta",
		"v1.2.3-rc.1+meta", "v1.2.3-rc.0", "v1.2.3-rc.01", "v1.2.3-rc.99", "v1.2.3-beta.1",
		"v256.0.0", "v0.256.0", "v0.0.655", "v1.2." + strings.Repeat("9", 60), "v1.2.3\n", "v1.2.3/../x", "v1.2.3 -X",
	} {
		if _, err := NewPlan(tag, commit); err == nil {
			t.Errorf("accepted %q", tag)
		}
	}
	if _, err := NewPlan("v1.2.3", "main"); err == nil {
		t.Fatal("accepted non-SHA commit")
	}
}

// Run one native comparison per adjacent pair on the corresponding runner.
// REQUIRE_NATIVE turns unavailable tooling into a hard CI failure.
func TestNativeOrdering(t *testing.T) {
	for _, format := range map[string][]string{"windows": {"msi"}, "darwin": {"pkg"}, "linux": {"deb", "rpm"}}[runtime.GOOS] {
		t.Run(format, func(t *testing.T) {
			var prev string
			for _, tag := range []string{"v1.2.3-rc.2", "v1.2.3-rc.10", "v1.2.3", "v1.2.4-rc.1", "v1.2.4"} {
				v, err := versions(tag)
				if err != nil {
					t.Fatal(err)
				}
				next := map[string]string{"msi": v.MSI, "pkg": v.PKG, "deb": v.DEB, "rpm": v.RPM + "-" + v.RPMRelease}[format]
				if prev != "" {
					var cmd *exec.Cmd
					switch format {
					case "msi":
						cmd = exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", fmt.Sprintf("if ([version]'%s' -ge [version]'%s') { exit 1 }", prev, next))
					case "pkg":
						// macOS pkgutil no longer exposes --compare-versions.
						script := fmt.Sprintf(`ObjC.import("Foundation"); if ($("%s").compareOptions($("%s"), $.NSNumericSearch) >= 0) throw Error("order")`, prev, next)
						cmd = exec.Command("osascript", "-l", "JavaScript", "-e", script)
					case "deb":
						cmd = exec.Command("dpkg", "--compare-versions", prev, "lt", next)
					case "rpm":
						cmd = exec.Command("rpm", "--eval", fmt.Sprintf(`%%{lua:assert(rpm.vercmp("%s","%s") < 0)}`, prev, next))
					}
					if cmd.Err != nil && os.Getenv("REQUIRE_NATIVE") != "1" {
						t.Skip(cmd.Err)
					}
					if out, err := cmd.CombinedOutput(); err != nil {
						t.Fatalf("%s < %s: %v %s", prev, next, err, out)
					}
					t.Logf("%s < %s", prev, next)
				}
				prev = next
			}
		})
	}
}

func TestMatrix(t *testing.T) {
	p, err := NewPlan("v1.2.3-rc.2", commit)
	if err != nil {
		t.Fatal(err)
	}
	names := func(assets []Asset) []string {
		var got []string
		for _, a := range assets {
			got = append(got, a.Name)
		}
		return got
	}
	if !slices.Equal(names(p.Binaries), []string{"sc-darwin-amd64", "sc-darwin-arm64", "sc-linux-amd64", "sc-linux-arm64", "sc-windows-amd64.exe"}) {
		t.Fatal(p.Binaries)
	}
	if !slices.Equal(names(p.Packages), []string{
		"sc-v1.2.3-rc.2-darwin-amd64.pkg", "sc-v1.2.3-rc.2-darwin-arm64.pkg",
		"sc-v1.2.3-rc.2-linux-amd64.deb", "sc-v1.2.3-rc.2-linux-amd64.rpm",
		"sc-v1.2.3-rc.2-linux-arm64.deb", "sc-v1.2.3-rc.2-linux-arm64.rpm", "sc-v1.2.3-rc.2-windows-amd64.msi",
	}) {
		t.Fatal(p.Packages)
	}
}
