package manifest

import (
	"strings"
	"testing"
)

func boolPtr(value bool) *bool {
	return &value
}

func TestValidateAcceptsValidResolutionMode(t *testing.T) {
	for _, mode := range []string{"env", "file"} {
		secrets := &EnvSecrets{Resolution: mode, Resolvable: []string{"KEY"}}
		m := Manifest{
			Name:        "test",
			Image:       Image{Repository: "repo"},
			Service:     Service{InternalPort: 8080},
			Healthcheck: Healthcheck{Test: []string{"CMD", "true"}},
			Source:      Source{Context: ".", Dockerfile: "Dockerfile"},
			Env:         Env{Secrets: secrets},
		}

		if err := m.Validate(); err != nil {
			t.Errorf("resolution %q should be valid: %v", mode, err)
		}
	}
}

func TestValidateRejectsInvalidResolutionMode(t *testing.T) {
	secrets := &EnvSecrets{Resolution: "something-else"}
	m := Manifest{
		Name:        "test",
		Image:       Image{Repository: "repo"},
		Service:     Service{InternalPort: 8080},
		Healthcheck: Healthcheck{Test: []string{"CMD", "true"}},
		Source:      Source{Context: ".", Dockerfile: "Dockerfile"},
		Env:         Env{Secrets: secrets},
	}

	if err := m.Validate(); err == nil {
		t.Error("expected validation error for invalid resolution mode")
	}
}

func TestValidateAcceptsNilSecrets(t *testing.T) {
	m := Manifest{
		Name:        "test",
		Image:       Image{Repository: "repo"},
		Service:     Service{InternalPort: 8080},
		Healthcheck: Healthcheck{Test: []string{"CMD", "true"}},
		Source:      Source{Context: ".", Dockerfile: "Dockerfile"},
	}

	if err := m.Validate(); err != nil {
		t.Errorf("nil secrets should be valid: %v", err)
	}
}

func TestValidateAllowsExternalImageWithoutSource(t *testing.T) {
	m := Manifest{
		Name:        "test",
		Image:       Image{Repository: "quay.io/example/app", Tag: "1.0", Build: boolPtr(false)},
		Service:     Service{InternalPort: 8080},
		Healthcheck: Healthcheck{Test: []string{"CMD", "true"}},
	}

	if err := m.Validate(); err != nil {
		t.Fatalf("external image manifest should be valid: %v", err)
	}
}

func TestValidateRequiresSourceForBuiltImage(t *testing.T) {
	m := Manifest{
		Name:        "test",
		Image:       Image{Repository: "repo", Build: boolPtr(true)},
		Service:     Service{InternalPort: 8080},
		Healthcheck: Healthcheck{Test: []string{"CMD", "true"}},
	}

	if err := m.Validate(); err == nil {
		t.Fatal("expected source validation error for built image")
	}
}

func TestValidateAcceptsGitReferenceResolvedAtRelease(t *testing.T) {
	m := Manifest{
		Name: "test", Image: Image{Repository: "repo", Build: boolPtr(true)},
		Service: Service{InternalPort: 8080}, Healthcheck: Healthcheck{Test: []string{"CMD", "true"}},
		Source: Source{Context: ".", Dockerfile: "Dockerfile"},
		Build:  NoOpsBuild{Source: BuildSource{Git: &GitSource{URL: "https://example.test/repo.git", Environments: map[string]GitEnvironment{"prod": {Ref: "refs/heads/main"}}}}},
	}
	if err := m.Validate(); err != nil {
		t.Fatalf("Validate() = %v, want nil", err)
	}
}

func TestEnvSecretsValidateRejectsEmptyResolution(t *testing.T) {
	s := &EnvSecrets{Resolution: ""}
	if err := s.Validate(); err == nil {
		t.Error("expected error for empty resolution")
	}
}

func TestValidateAcceptsBuildSecretsWithoutDotenvFile(t *testing.T) {
	m := Manifest{
		Name:        "test",
		Image:       Image{Repository: "repo"},
		Service:     Service{InternalPort: 8080},
		Healthcheck: Healthcheck{Test: []string{"CMD", "true"}},
		Source:      Source{Context: ".", Dockerfile: "Dockerfile"},
		Env:         Env{Build: &EnvBuild{Secrets: []string{"SENTRY_AUTH_TOKEN"}}},
	}
	if err := m.Validate(); err != nil {
		t.Fatalf("build secrets without a dotenv file should be valid: %v", err)
	}
}

func TestValidateRejectsDuplicateBuildSecrets(t *testing.T) {
	m := Manifest{
		Name:        "test",
		Image:       Image{Repository: "repo"},
		Service:     Service{InternalPort: 8080},
		Healthcheck: Healthcheck{Test: []string{"CMD", "true"}},
		Source:      Source{Context: ".", Dockerfile: "Dockerfile"},
		Env:         Env{Build: &EnvBuild{Secrets: []string{"SENTRY_AUTH_TOKEN", "SENTRY_AUTH_TOKEN"}}},
	}
	if err := m.Validate(); err == nil {
		t.Fatal("expected duplicate build secret validation error")
	}
}

func TestValidateRequiresSafeExposureConfiguration(t *testing.T) {
	base := Manifest{
		Name:        "test",
		Image:       Image{Repository: "repo"},
		Service:     Service{InternalPort: 8080},
		Healthcheck: Healthcheck{Test: []string{"CMD", "true"}},
		Source:      Source{Context: ".", Dockerfile: "Dockerfile"},
		Expose:      Expose{Enabled: true, Domain: "app.example.test", PathPrefix: "/api"},
	}
	if err := base.Validate(); err != nil {
		t.Fatalf("valid exposure rejected: %v", err)
	}

	base.Expose.Domain = "app.example.test; return 200"
	if err := base.Validate(); err == nil {
		t.Fatal("expected invalid domain to be rejected")
	}

	base.Expose.Domain = "app.example.test"
	base.Expose.PathPrefix = "/api?debug=true"
	if err := base.Validate(); err == nil {
		t.Fatal("expected path with query to be rejected")
	}
}

func TestValidateAllowsWildcardIngressDomain(t *testing.T) {
	m := Manifest{
		Name:        "test",
		Image:       Image{Repository: "repo"},
		Service:     Service{InternalPort: 8080},
		Healthcheck: Healthcheck{Test: []string{"CMD", "true"}},
		Source:      Source{Context: ".", Dockerfile: "Dockerfile"},
		Expose:      Expose{Enabled: true, Domain: "*.example.com", PathPrefix: "/"},
	}
	if err := m.Validate(); err != nil {
		t.Fatalf("wildcard ingress domain rejected: %v", err)
	}
}

func TestValidateRequiresInternalPortForEnvironmentIngress(t *testing.T) {
	m := Manifest{
		Name:        "test",
		Image:       Image{Repository: "repo"},
		Healthcheck: Healthcheck{Test: []string{"CMD", "true"}},
		Source:      Source{Context: ".", Dockerfile: "Dockerfile"},
		IngressEnvironments: map[string]Expose{
			"prod": {Enabled: true, Domain: "app.example.test", PathPrefix: "/"},
		},
	}
	if err := m.Validate(); err == nil {
		t.Fatal("expected environment ingress to require an internal port")
	}
}

func TestValidateRequiresEnabledExposureForBlueGreen(t *testing.T) {
	m := Manifest{
		Name:        "test",
		Image:       Image{Repository: "repo"},
		Service:     Service{InternalPort: 8080},
		Healthcheck: Healthcheck{Test: []string{"CMD", "true"}},
		Source:      Source{Context: ".", Dockerfile: "Dockerfile"},
		Expose:      Expose{BlueGreen: boolPtr(true)},
	}
	if err := m.Validate(); err == nil {
		t.Fatal("expected blue-green validation error")
	}
}

func TestExposeBlueGreenDefaultsToEnabled(t *testing.T) {
	if !((Expose{}).BlueGreenEnabled()) {
		t.Fatal("blue-green should default to enabled")
	}
	if (Expose{BlueGreen: boolPtr(false)}).BlueGreenEnabled() {
		t.Fatal("explicit blue_green: false should disable blue-green")
	}
}

func TestRejectsWholeFileConfigImports(t *testing.T) {
	m := Manifest{Env: Env{Configs: []string{"database.yml"}}}
	if err := m.Validate(); err == nil || !strings.Contains(err.Error(), "from_config") {
		t.Fatalf("migration error: %v", err)
	}
}

func TestValidateSubmoduleRefreshOverrides(t *testing.T) {
	tests := []struct {
		path, ref string
		valid     bool
	}{
		{"vendor/email-templates", "develop", true},
		{"vendor/email-templates", "main", true},
		{"vendor/email-templates", "refs/heads/main", true},
		{"../outside", "main", false},
		{"vendor/../outside", "main", false},
		{"/outside", "main", false},
		{".", "main", false},
		{"vendor/email-templates", "--upload-pack=bad", false},
		{"vendor/email-templates", "main\nbad", false},
		{"vendor/email-templates", "", false},
	}
	for _, test := range tests {
		t.Run(test.path+"/"+test.ref, func(t *testing.T) {
			m := Manifest{Name: "api", Image: Image{Repository: "api", Build: boolPtr(true)},
				Source: Source{Context: ".", Dockerfile: "Dockerfile"},
				Build: NoOpsBuild{Source: BuildSource{Git: &GitSource{URL: "https://example.test/api.git",
					Environments: map[string]GitEnvironment{"dev": {Ref: "develop", Submodules: map[string]string{test.path: test.ref}}}}}}}
			if err := m.Validate(); (err == nil) != test.valid {
				t.Fatalf("Validate()=%v, valid=%v", err, test.valid)
			}
		})
	}
}
