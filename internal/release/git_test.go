package release

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestGitFailurePrefersFatalLine(t *testing.T) {
	got := gitFailure([]byte("pull output\nfatal: could not read Username for 'https://github.com': No such device or address\n"))
	if got != "Git credential was rejected or does not have access to the repository" {
		t.Fatalf("gitFailure = %q", got)
	}
}

func TestResolveGitSourcePathStaysInCheckout(t *testing.T) {
	base := t.TempDir()
	if _, err := resolveGitSourcePath(base, "../outside"); err == nil {
		t.Fatal("expected path escape to be rejected")
	}
	if _, err := resolveGitSourcePath(base, "Dockerfile"); err != nil {
		t.Fatalf("relative Git source path should be allowed: %v", err)
	}
}

func TestGitFetchOutputRecordsParentAndSubmoduleSeparately(t *testing.T) {
	parent := strings.Repeat("a", 40)
	module := strings.Repeat("b", 40)
	requested := map[string]string{"vendor/email-templates": "develop"}
	output := []byte("checkout progress\nNOOPS_SUBMODULE vendor/email-templates develop " + module + "\n" + parent + "\n")
	metadata, err := parseGitFetchOutput(output, "https://example.test/furushi.git", "develop", "git-token", requested)
	if err != nil {
		t.Fatal(err)
	}
	if metadata.Commit != parent || metadata.Submodules["vendor/email-templates"].Commit != module {
		t.Fatalf("wrong metadata: %#v", metadata)
	}
	if _, err := parseGitFetchOutput([]byte(parent+"\n"), "repo", "ref", "", requested); err == nil {
		t.Fatal("missing refreshed submodule metadata must fail")
	}
	if got := gitSubmoduleArgs(map[string]string{"z": "main", "a": "develop"}); !reflect.DeepEqual(got, []string{"a", "develop", "z", "main"}) {
		t.Fatalf("nondeterministic args: %v", got)
	}
}

func fixtureGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	command := exec.Command("git", args...)
	command.Dir = dir
	command.Env = fixtureGitEnvironment()
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

func fixtureGitEnvironment() []string {
	return append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_ALLOW_PROTOCOL=file",
		"GIT_AUTHOR_NAME=Git fixture", "GIT_AUTHOR_EMAIL=fixture@example.invalid",
		"GIT_COMMITTER_NAME=Git fixture", "GIT_COMMITTER_EMAIL=fixture@example.invalid")
}

func TestGitFetchRefreshesOnlySelectedSubmodulesBeforeEachBuild(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is unavailable")
	}
	root := t.TempDir()
	templates := filepath.Join(root, "templates")
	parent := filepath.Join(root, "furushi")
	for _, dir := range []string{templates, parent} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	fixtureGit(t, templates, "init", "-b", "main")
	commitTemplate := func(content string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(templates, "template.txt"), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		fixtureGit(t, templates, "add", "template.txt")
		fixtureGit(t, templates, "commit", "-m", content)
		return fixtureGit(t, templates, "rev-parse", "HEAD")
	}
	pinned := commitTemplate("pinned")
	fixtureGit(t, parent, "init", "-b", "main")
	fixtureGit(t, parent, "submodule", "add", templates, "vendor/email-templates")
	fixtureGit(t, parent, "commit", "-m", "pin templates")
	parentSHA := fixtureGit(t, parent, "rev-parse", "HEAD")
	prodSHA := commitTemplate("production latest")
	fixtureGit(t, templates, "checkout", "-b", "develop")
	devSHA := commitTemplate("development latest")
	run := func(t *testing.T, requested map[string]string) (GitMetadata, string, error) {
		t.Helper()
		work := t.TempDir()
		script := filepath.Join(work, "git-fetch.sh")
		if err := os.WriteFile(script, []byte(strings.ReplaceAll(string(gitFetchScript), "/work", work)), 0700); err != nil {
			t.Fatal(err)
		}
		args := append([]string{script, parent, "main"}, gitSubmoduleArgs(requested)...)
		command := exec.Command("/bin/sh", args...)
		command.Env = fixtureGitEnvironment()
		output, err := command.CombinedOutput()
		if err != nil {
			return GitMetadata{}, string(output), err
		}
		metadata, err := parseGitFetchOutput(output, parent, "main", "", requested)
		if err != nil {
			return metadata, string(output), err
		}
		content, err := os.ReadFile(filepath.Join(work, "repository/vendor/email-templates/template.txt"))
		return metadata, string(content), err
	}
	for _, test := range []struct{ name, ref, content, sha string }{
		{"default remains pinned", "", "pinned", pinned},
		{"dev refresh", "develop", "development latest", devSHA},
		{"prod refresh", "main", "production latest", prodSHA},
	} {
		t.Run(test.name, func(t *testing.T) {
			requested := map[string]string{}
			if test.ref != "" {
				requested["vendor/email-templates"] = test.ref
			}
			metadata, content, err := run(t, requested)
			if err != nil {
				t.Fatalf("fetch failed: %v\n%s", err, content)
			}
			if metadata.Commit != parentSHA || content != test.content {
				t.Fatalf("wrong source: %#v, %q", metadata, content)
			}
			if test.ref != "" && metadata.Submodules["vendor/email-templates"].Commit != test.sha {
				t.Fatalf("wrong resolved submodule: %#v", metadata)
			}
		})
	}
	newest := commitTemplate("development advanced again")
	metadata, content, err := run(t, map[string]string{"vendor/email-templates": "develop"})
	if err != nil || content != "development advanced again" || metadata.Submodules["vendor/email-templates"].Commit != newest {
		t.Fatalf("next build did not fetch latest templates: %#v, %q, %v", metadata, content, err)
	}
	if _, output, err := run(t, map[string]string{"vendor/missing": "develop"}); err == nil || !strings.Contains(output, "not a registered submodule") {
		t.Fatalf("unregistered submodule must fail: %v\n%s", err, output)
	}
	if _, output, err := run(t, map[string]string{"vendor/email-templates": "missing-branch"}); err == nil {
		t.Fatalf("missing branch must fail instead of building pinned content: %s", output)
	}
}
