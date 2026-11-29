package ci_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestReleaseRequiresSuccessfulExactCurrentMain(t *testing.T) {
	script, err := filepath.Abs("release.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"success", "failed", "pull-request", "foreign", "other-workflow", "other-branch", "pending", "stale", "short-sha", "invalid-run-id"} {
		t.Run(name, func(t *testing.T) {
			sha := strings.Repeat("a", 40)
			current, runID := sha, "123"
			run := map[string]any{"head_sha": sha, "head_branch": "main", "head_repository": map[string]string{"full_name": "PapilioVPN/price-api"}, "name": "CI", "status": "completed", "conclusion": "success", "event": "push", "path": ".github/workflows/ci.yml"}
			switch name {
			case "failed":
				run["conclusion"] = "failure"
			case "pull-request":
				run["event"] = "pull_request"
			case "foreign":
				run["head_repository"] = map[string]string{"full_name": "other/repo"}
			case "other-workflow":
				run["path"] = ".github/workflows/other.yml"
			case "other-branch":
				run["head_branch"] = "other"
			case "pending":
				run["status"] = "in_progress"
			case "stale":
				current = strings.Repeat("b", 40)
			case "short-sha":
				sha = "aaaa"
			case "invalid-run-id":
				runID = "not-a-number"
			}
			directory := t.TempDir()
			fixture := filepath.Join(directory, "run.json")
			data, err := json.Marshal(run)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(fixture, data, 0600); err != nil {
				t.Fatal(err)
			}
			// Controlled GitHub responses; the real release gate runs as a native shell process.
			fake := `#!/usr/bin/env bash
case "$*" in
 *git/ref/heads/main*) printf '%s\n' "$FIXTURE_CURRENT" ;;
 *actions/runs/*) cat "$FIXTURE_RUN" ;;
 *) exit 3 ;;
esac
`
			if err := os.WriteFile(filepath.Join(directory, "gh"), []byte(fake), 0700); err != nil {
				t.Fatal(err)
			}
			command := exec.Command("bash", script)
			command.Env = append(os.Environ(), "PATH="+directory+":"+os.Getenv("PATH"), "RELEASE_SHA="+sha, "CI_RUN_ID="+runID, "GITHUB_REPOSITORY=PapilioVPN/price-api", "FIXTURE_CURRENT="+current, "FIXTURE_RUN="+fixture)
			output, err := command.CombinedOutput()
			if (err == nil) != (name == "success") {
				t.Fatalf("gate outcome: %v %s", err, output)
			}
		})
	}
}
