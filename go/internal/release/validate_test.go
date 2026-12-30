package release

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
)

func TestBuildIdentity(t *testing.T) {
	plan, err := NewPlan("v1.2.3", commit)
	if err != nil {
		t.Fatal(err)
	}
	target := plan.Binaries[0]
	info := debug.BuildInfo{Path: module + "/cmd/sc"}
	for k, v := range map[string]string{
		"GOOS": "darwin", "GOARCH": "amd64", "CGO_ENABLED": "0", "vcs.revision": commit,
		"vcs.modified": "false", "-ldflags": "-s -w -X " + module + "/internal/cli.Version=v1.2.3",
	} {
		info.Settings = append(info.Settings, debug.BuildSetting{Key: k, Value: v})
	}
	if err := checkBuild(&info, target, plan); err != nil {
		t.Fatal(err)
	}
	for i, setting := range info.Settings {
		info.Settings[i].Value += "x"
		if checkBuild(&info, target, plan) == nil {
			t.Errorf("allowed changed %s", setting.Key)
		}
		info.Settings[i] = setting
	}
	info.Path = module + "/cmd/release"
	if checkBuild(&info, target, plan) == nil {
		t.Fatal("accepted wrong command")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestArtifactSet(t *testing.T) {
	p, err := NewPlan("v1.2.3", commit)
	must(t, err)
	data, err := p.JSON()
	must(t, err)
	for tc, reason := range map[string]string{
		"missing": "exactly a binary", "duplicate": "exactly a binary", "extra": "exactly a binary",
		"wrong name": "unexpected file", "directory": "regular file", "symlink": "regular file", "empty": "regular file",
		"bad digest": "checksum line", "unsafe sidecar": "checksum line", "bad payload": "Go executable",
		"modified plan": "plan does not match", "existing output": "fresh output",
	} {
		t.Run(tc, func(t *testing.T) {
			root := t.TempDir()
			plan := filepath.Join(root, "plan.json")
			input := filepath.Join(root, "input")
			output := filepath.Join(root, "output")
			must(t, os.WriteFile(plan, data, 0600))
			payload := []byte("not a Go command")
			for _, a := range p.Binaries {
				dir := filepath.Join(input, "release-"+a.GOOS+"-"+a.GOARCH)
				must(t, os.MkdirAll(dir, 0755))
				must(t, os.WriteFile(filepath.Join(dir, a.Name), payload, 0600))
				line := fmt.Sprintf("%x  %s\n", sha256.Sum256(payload), a.Name)
				must(t, os.WriteFile(filepath.Join(dir, a.Name+".sha256"), []byte(line), 0600))
			}
			must(t, checkInputs(input, p.Binaries))
			name := p.Binaries[0].Name
			path := filepath.Join(input, "release-darwin-amd64", name)
			switch tc {
			case "missing":
				must(t, os.Remove(path+".sha256"))
			case "duplicate":
				must(t, os.WriteFile(filepath.Join(input, "release-linux-arm64", name), payload, 0600))
			case "extra":
				must(t, os.WriteFile(path+".log", payload, 0600))
			case "wrong name":
				must(t, os.Rename(path, path+".old"))
			case "directory":
				must(t, os.Remove(path))
				must(t, os.Mkdir(path, 0700))
			case "symlink":
				must(t, os.Remove(path))
				if err := os.Symlink(plan, path); err != nil {
					t.Skip(err)
				}
			case "empty":
				must(t, os.Truncate(path, 0))
			case "bad digest":
				must(t, os.WriteFile(path, []byte("changed"), 0600))
			case "unsafe sidecar":
				must(t, os.WriteFile(path+".sha256", []byte(fmt.Sprintf("%x  ../%s\n", sha256.Sum256(payload), name)), 0600))
			case "modified plan":
				must(t, os.WriteFile(plan, []byte("{}"), 0600))
			case "existing output":
				must(t, os.Mkdir(output, 0700))
			}
			if err := Validate(p.Tag, commit, plan, input, output); err == nil || !strings.Contains(err.Error(), reason) {
				t.Fatalf("expected %q, got %v", reason, err)
			}
			if tc != "existing output" {
				if _, err := os.Lstat(output); !os.IsNotExist(err) {
					t.Fatal("partial output")
				}
			}
		})
	}
}
