// These tests use the exact package name and Go regular expressions used by
// Artifact Hub. A match hides an existing chart as well as preventing imports.
package artifacthub

import (
	"bytes"
	"fmt"
	"os"
	"regexp"
	"testing"

	"go.yaml.in/yaml/v3"
)

type rule struct {
	Name    string `yaml:"name"`
	Version string `yaml:"version"`
}

func TestKubeRightCatalog(t *testing.T) {
	data, err := os.ReadFile("../../docs/metadata/artifacthub-repo.yml")
	if err != nil {
		t.Fatal(err)
	}
	var md struct {
		ID     string `yaml:"repositoryID"`
		Owners []struct {
			Name  string `yaml:"name"`
			Email string `yaml:"email"`
		} `yaml:"owners"`
		Ignore []rule `yaml:"ignore"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&md); err != nil {
		t.Fatal(err)
	}
	if md.ID != "5f8a019b-c5aa-480b-b2e9-53756846a757" {
		t.Fatal("unexpected Artifact Hub repository ID")
	}
	var patterns []*regexp.Regexp
	for _, entry := range md.Ignore {
		if entry.Name != "kuberight" || entry.Version == "" {
			t.Fatalf("unsafe ignore rule %+v", entry)
		}
		re, err := regexp.Compile(entry.Version)
		if err != nil {
			t.Fatal(err)
		}
		patterns = append(patterns, re)
	}
	check := func(tag string, want bool) {
		t.Helper()
		ignored := false
		for _, re := range patterns {
			ignored = ignored || re.MatchString(tag)
		}
		if ignored != want {
			t.Errorf("%s ignored=%t, want %t", tag, ignored, want)
		}
	}
	// All sixteen image tags in the original tracker error log.
	for _, n := range []int{4, 6, 7, 8, 9, 10, 11, 13} {
		app := fmt.Sprintf("0.1.0-rc.%d", n)
		check(app, true)
		if n != 4 {
			check(app+"-debug", true)
		}
		check(app+".1", false)
	}
	check("0.1.0-rc.13-build.60d1e67", true)
	check("0.0.0-artifacthub.1", true)
	check("0.1.0-rc.14", true)
	chart, err := os.ReadFile("../../charts/kuberight/Chart.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var release struct {
		Name       string `yaml:"name"`
		Version    string `yaml:"version"`
		AppVersion string `yaml:"appVersion"`
	}
	if err := yaml.Unmarshal(chart, &release); err != nil {
		t.Fatal(err)
	}
	if release.Name != "kuberight" || release.Version == "" || release.AppVersion == "" {
		t.Fatal("incomplete or unexpected chart identity")
	}
	check(release.Version, false)
	// New images live in kuberight-runtime. The matching chart tag must remain indexable.
	if release.Version != release.AppVersion {
		t.Fatal("chart and runtime must use the same version")
	}
	check(release.AppVersion, false)
	check("0.1.0-rc.17", true)
	for _, tag := range []string{"0.1.0-rc.13.1", "0.1.0-rc.14.2", "0.1.0-rc.100.10",
		"0.1.0-rc.13.1+build", "0.1.0", "1.0.0", "10.1.0-rc.13", "0.1.0-rc.13-other"} {
		check(tag, false)
	}
}
