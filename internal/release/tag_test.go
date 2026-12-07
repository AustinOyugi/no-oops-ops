package release

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AustinOyugi/no-oops-ops/internal/manifest"
)

func TestDeterministicTagUsesGitSHAAndBuildHash(t *testing.T) {
	root := t.TempDir()
	dockerfile := filepath.Join(root, "Dockerfile")
	if err := os.WriteFile(dockerfile, []byte("FROM scratch\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := manifest.Manifest{Name: "api", Image: manifest.Image{Repository: "example/api"}, Source: manifest.Source{Context: ".", Dockerfile: "Dockerfile"}}
	git := &GitMetadata{Commit: "0123456789abcdef0123456789abcdef01234567"}
	first, err := deterministicTag(m, "prod", root, dockerfile, git)
	if err != nil {
		t.Fatal(err)
	}
	second, err := deterministicTag(m, "prod", root, dockerfile, git)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Errorf("tag is not deterministic: %q != %q", first, second)
	}
	if !strings.HasPrefix(first, "sha-0123456789ab-") || len(first) != len("sha-")+12+1+10 {
		t.Errorf("tag %q is not conventional sha format", first)
	}
}

func TestDeterministicTagUsesContextWhenGitIsUnavailable(t *testing.T) {
	root := t.TempDir()
	dockerfile := filepath.Join(root, "Dockerfile")
	if err := os.WriteFile(dockerfile, []byte("FROM scratch\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := manifest.Manifest{Name: "api", Image: manifest.Image{Repository: "example/api"}, Source: manifest.Source{Context: ".", Dockerfile: "Dockerfile"}}
	tag, err := deterministicTag(m, "prod", root, dockerfile, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(tag, "ctx-") || len(tag) != len("ctx-")+12+1+10 {
		t.Errorf("tag %q is not conventional context format", tag)
	}
}

func TestTemplateCommitChangesReleaseTagWithoutParentChange(t *testing.T) {
	root := t.TempDir()
	dockerfile := filepath.Join(root, "Dockerfile")
	if err := os.WriteFile(dockerfile, []byte("FROM scratch\n"), 0600); err != nil {
		t.Fatal(err)
	}
	m := manifest.Manifest{Name: "furushi", Image: manifest.Image{Repository: "furushi"}}
	git := &GitMetadata{Commit: strings.Repeat("a", 40), Submodules: map[string]GitSubmoduleMetadata{
		"vendor/email-templates": {Ref: "develop", Commit: strings.Repeat("b", 40)},
	}}
	first, err := deterministicTag(m, "dev", root, dockerfile, git)
	if err != nil {
		t.Fatal(err)
	}
	same, err := deterministicTag(m, "dev", root, dockerfile, git)
	if err != nil {
		t.Fatal(err)
	}
	if first != same {
		t.Fatal("same template commit must retain its release tag")
	}
	git.Submodules["vendor/email-templates"] = GitSubmoduleMetadata{Ref: "develop", Commit: strings.Repeat("c", 40)}
	next, err := deterministicTag(m, "dev", root, dockerfile, git)
	if err != nil {
		t.Fatal(err)
	}
	if first == next {
		t.Fatal("new template commit must produce a new release tag")
	}
}
