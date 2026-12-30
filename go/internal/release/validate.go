package release

import (
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
)

const module = "git.dageniusal.top/operator/source-control/go"

func checkBuild(info *debug.BuildInfo, target Asset, plan Plan) error {
	if info.Path != module+"/cmd/sc" {
		return fmt.Errorf("unexpected Go command %q", info.Path)
	}
	settings := make(map[string]string)
	for _, s := range info.Settings {
		settings[s.Key] = s.Value
	}
	for key, want := range map[string]string{
		"GOOS": target.GOOS, "GOARCH": target.GOARCH, "CGO_ENABLED": "0",
		"vcs.revision": plan.Commit, "vcs.modified": "false",
		// Go omits this setting when built with -trimpath.
		"-ldflags": "-s -w -X " + module + "/internal/cli.Version=" + plan.Tag,
	} {
		if settings[key] != want {
			return fmt.Errorf("expected %s=%q, got %q", key, want, settings[key])
		}
	}
	return nil
}

// Inspect artifact boundaries before copying anything. Merging downloads first
// would hide a second copy of a basename under a different artifact.
func checkInputs(input string, binaries []Asset) error {
	root, err := os.Lstat(input)
	if err != nil {
		return err
	}
	if !root.IsDir() {
		return fmt.Errorf("expected artifact directory %s", input)
	}
	dirs, err := os.ReadDir(input)
	if err != nil {
		return err
	}
	expected := make(map[string]string)
	for _, a := range binaries {
		expected["release-"+a.GOOS+"-"+a.GOARCH] = a.Name
	}
	for _, dir := range dirs {
		name, ok := expected[dir.Name()]
		if !ok || !dir.IsDir() {
			return fmt.Errorf("unexpected artifact %q", dir.Name())
		}
		delete(expected, dir.Name())
		path := filepath.Join(input, dir.Name())
		files, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		if len(files) != 2 {
			return fmt.Errorf("%s must contain exactly a binary and checksum", path)
		}
		for _, file := range files {
			if file.Name() != name && file.Name() != name+".sha256" {
				return fmt.Errorf("unexpected file %q in %s", file.Name(), path)
			}
			info, err := file.Info()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() || info.Size() == 0 {
				return fmt.Errorf("%s must be a nonempty regular file", file.Name())
			}
		}
	}
	for name := range expected {
		return fmt.Errorf("missing artifact %s", name)
	}
	return nil
}

func stage(input, output string, a Asset, plan Plan) error {
	path := filepath.Join(input, "release-"+a.GOOS+"-"+a.GOARCH, a.Name)
	binary, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	sidecar, err := os.ReadFile(path + ".sha256")
	if err != nil {
		return err
	}
	expected := fmt.Sprintf("%x  %s\n", sha256.Sum256(binary), a.Name)
	if string(sidecar) != expected {
		return fmt.Errorf("expected checksum line %q", expected)
	}
	info, err := buildinfo.Read(bytes.NewReader(binary))
	if err != nil {
		return fmt.Errorf("invalid Go executable: %w", err)
	}
	if err := checkBuild(info, a, plan); err != nil {
		return err
	}
	dest := filepath.Join(output, a.Name)
	if err := os.WriteFile(dest, binary, 0755); err != nil {
		return err
	}
	return os.WriteFile(dest+".sha256", sidecar, 0644)
}

// Validate rebuilds the allowlist from trusted run identity and publishes
// the staging directory atomically only after all five checks succeed.
func Validate(tag, commit, planPath, input, output string) error {
	plan, err := NewPlan(tag, commit)
	if err != nil {
		return err
	}
	want, err := plan.JSON()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(planPath)
	if err != nil {
		return err
	}
	if !bytes.Equal(data, want) {
		return fmt.Errorf("plan does not match this tag and commit")
	}
	if err := checkInputs(input, plan.Binaries); err != nil {
		return err
	}
	if _, err := os.Lstat(output); !os.IsNotExist(err) {
		return fmt.Errorf("expected fresh output path %s", output)
	}
	temp, err := os.MkdirTemp(filepath.Dir(output), ".stage-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	for _, a := range plan.Binaries {
		if err := stage(input, temp, a, plan); err != nil {
			return fmt.Errorf("%s: %w", a.Name, err)
		}
	}
	return os.Rename(temp, output)
}
