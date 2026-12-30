// Package release describes the current release and verifies the standalone
// downloads. Package names are rehearsed only until installer activation.
package release

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
)

type Versions struct {
	MSI        string `json:"msi"`
	PKG        string `json:"pkg"`
	DEB        string `json:"deb"`
	RPM        string `json:"rpm"`
	RPMRelease string `json:"rpm_release"`
}

type Asset struct {
	Name   string `json:"name"`
	GOOS   string `json:"goos"`
	GOARCH string `json:"goarch"`
}

type Plan struct {
	Tag      string   `json:"tag"`
	Commit   string   `json:"commit"`
	Versions Versions `json:"versions"`
	Binaries []Asset  `json:"binaries"`
	Packages []Asset  `json:"packages"`
}

var tagPattern = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-rc\.([1-9][0-9]?))?$`)
var commitPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

func versions(tag string) (Versions, error) {
	parts := tagPattern.FindStringSubmatch(tag)
	if parts == nil {
		return Versions{}, fmt.Errorf("expected vM.m.p or vM.m.p-rc.N with canonical decimal components (N=1..98), got %q", tag)
	}
	for i, limit := range []int{255, 255, 654, 98} {
		if parts[i+1] == "" {
			continue
		}
		value, err := strconv.Atoi(parts[i+1])
		if err != nil || value > limit {
			return Versions{}, fmt.Errorf("%s exceeds MSI limit %d in %q", []string{"major", "minor", "patch", "rc"}[i], limit, tag)
		}
	}

	base := parts[1] + "." + parts[2] + "." + parts[3]
	patch, _ := strconv.Atoi(parts[3])
	// Reserve 99 for the stable build in each hundred-value MSI block.
	rank := 99
	v := Versions{RPM: base, RPMRelease: "1", DEB: base + "-1"}
	if parts[4] != "" {
		rank, _ = strconv.Atoi(parts[4])
		v.DEB = base + "~rc." + parts[4] + "-1"
		v.RPMRelease = "0.rc." + parts[4]
	}
	v.MSI = fmt.Sprintf("%s.%s.%d", parts[1], parts[2], 100*patch+rank)
	v.PKG = fmt.Sprintf("%s.%d", base, rank)
	return v, nil
}

func NewPlan(tag, commit string) (Plan, error) {
	v, err := versions(tag)
	if err != nil {
		return Plan{}, err
	}
	if !commitPattern.MatchString(commit) {
		return Plan{}, fmt.Errorf("expected COMMIT to be a full lowercase Git SHA, got %q", commit)
	}
	p := Plan{Tag: tag, Commit: commit, Versions: v}
	for _, target := range [][2]string{{"darwin", "amd64"}, {"darwin", "arm64"}, {"linux", "amd64"}, {"linux", "arm64"}, {"windows", "amd64"}} {
		system, arch := target[0], target[1]
		suffix := system + "-" + arch
		name := "sc-" + suffix
		if system == "windows" {
			name += ".exe"
		}
		p.Binaries = append(p.Binaries, Asset{name, system, arch})
		for _, ext := range map[string][]string{"darwin": {"pkg"}, "linux": {"deb", "rpm"}, "windows": {"msi"}}[system] {
			p.Packages = append(p.Packages, Asset{"sc-" + tag + "-" + suffix + "." + ext, system, arch})
		}
	}
	return p, nil
}

func (p Plan) JSON() ([]byte, error) {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}
