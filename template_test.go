package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

var templateUUIDPattern = regexp.MustCompile(`(?m)uuid:\s*([0-9a-f]{32})\s*$`)
var templateVersionPattern = regexp.MustCompile(`(?m)^\s+version:\s+([0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?)\s*$`)

var templateFiles = []string{
	"template_php-fpm_agent2_plugin.yaml",
	"template_php-fpm_agent2_plugin_active.yaml",
}

func TestTemplateUUIDsAreV4AndUnique(t *testing.T) {
	const sharedTemplateGroupUUID = "a571c0d144b14fd4a87a9d9b2aa9fcd6"

	owners := make(map[string]string)
	for _, file := range templateFiles {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}

		matches := templateUUIDPattern.FindAllSubmatch(content, -1)
		if len(matches) == 0 {
			t.Fatalf("%s contains no UUIDs", file)
		}

		seen := make(map[string]struct{}, len(matches))
		for _, match := range matches {
			uuid := string(match[1])
			if uuid[12] != '4' || !isUUIDVariant(uuid[16]) {
				t.Errorf("%s contains non-v4 UUID %s", file, uuid)
			}
			if _, exists := seen[uuid]; exists {
				t.Errorf("%s contains duplicate UUID %s", file, uuid)
			}
			seen[uuid] = struct{}{}

			if owner, exists := owners[uuid]; exists && uuid != sharedTemplateGroupUUID {
				t.Errorf("UUID %s is shared by %s and %s", uuid, owner, file)
			}
			owners[uuid] = file
		}
	}
}

func TestReleaseVersionIsConsistent(t *testing.T) {
	content, err := os.ReadFile("VERSION")
	if err != nil {
		t.Fatalf("read VERSION: %v", err)
	}
	releaseVersion := strings.TrimSpace(string(content))
	binaryVersion := fmt.Sprintf("%d.%d.%d%s", PLUGIN_VERSION_MAJOR, PLUGIN_VERSION_MINOR, PLUGIN_VERSION_PATCH, PLUGIN_VERSION_RC)
	if binaryVersion != releaseVersion {
		t.Errorf("binary version %s does not match VERSION %s", binaryVersion, releaseVersion)
	}

	for _, file := range templateFiles {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		match := templateVersionPattern.FindSubmatch(content)
		if match == nil {
			t.Errorf("%s has no semantic vendor version", file)
			continue
		}
		if templateVersion := string(match[1]); templateVersion != releaseVersion {
			t.Errorf("%s version %s does not match VERSION %s", file, templateVersion, releaseVersion)
		}
	}
}

func TestReleaseYAMLFilesParse(t *testing.T) {
	files := append([]string{}, templateFiles...)
	files = append(files,
		".goreleaser.yaml",
		".github/workflows/ci.yml",
		".github/workflows/release.yml",
	)

	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		var document yaml.Node
		if err := yaml.Unmarshal(content, &document); err != nil {
			t.Errorf("parse %s: %v", file, err)
		}
	}
}

func isUUIDVariant(value byte) bool {
	return value == '8' || value == '9' || value == 'a' || value == 'b'
}
