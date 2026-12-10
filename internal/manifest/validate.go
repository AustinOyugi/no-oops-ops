package manifest

import (
	"fmt"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	domainPattern     = regexp.MustCompile(`(?i)^(?:\*\.)?[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)*$`)
	pathPrefixPattern = regexp.MustCompile(`^/[A-Za-z0-9._~%/@:+-]*$`)
	envKeyPattern     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

func (m Manifest) Validate() error {
	if len(m.Env.Configs) > 0 {
		return fmt.Errorf("x-noops.env.configs is no longer supported; select individual keys with from_config in env.file")
	}
	if m.Name == "" {
		return fmt.Errorf("manifest name is required")
	}

	if m.Image.Repository == "" {
		return fmt.Errorf("image.repository is required")
	}

	if (m.Expose.Enabled || anyIngressEnabled(m.IngressEnvironments)) && m.Service.InternalPort == 0 {
		return fmt.Errorf("service.internal_port is required when ingress is enabled")
	}

	for name, value := range map[string]string{
		"healthcheck.interval":        m.Healthcheck.Interval,
		"healthcheck.timeout":         m.Healthcheck.Timeout,
		"healthcheck.start_period":    m.Healthcheck.StartPeriod,
		"rollout.delay":               m.Rollout.Delay,
		"rollout.monitor":             m.Rollout.Monitor,
		"rollout.convergence_timeout": m.Rollout.ConvergenceTimeout,
		"rollout.rollback.delay":      m.Rollout.Rollback.Delay,
		"rollout.rollback.monitor":    m.Rollout.Rollback.Monitor,
	} {
		if value == "" {
			continue
		}
		if _, err := time.ParseDuration(value); err != nil {
			return fmt.Errorf("%s must be a Go duration: %w", name, err)
		}
	}

	if m.Rollout.MaxFailureRatio < 0 || m.Rollout.MaxFailureRatio > 1 {
		return fmt.Errorf("rollout.max_failure_ratio must be between 0 and 1")
	}
	if m.Rollout.Rollback.MaxFailureRatio < 0 || m.Rollout.Rollback.MaxFailureRatio > 1 {
		return fmt.Errorf("rollout.rollback.max_failure_ratio must be between 0 and 1")
	}

	if m.Image.ShouldBuild() {
		if m.Source.Context == "" {
			return fmt.Errorf("source.context is required when image.build is true")
		}

		if m.Source.Dockerfile == "" {
			return fmt.Errorf("source.dockerfile is required when image.build is true")
		}
	}
	if err := m.Build.Validate(m.Image.ShouldBuild()); err != nil {
		return err
	}
	if len(m.Source.Build.Command) > 0 {
		return fmt.Errorf("x-noops.source.build.command is unsupported; move build steps into the Dockerfile")
	}

	if m.Env.Secrets != nil {
		if err := m.Env.Secrets.Validate(); err != nil {
			return err
		}
	}
	if m.Env.Build != nil {
		if !m.Image.ShouldBuild() {
			return fmt.Errorf("env.build requires a Compose build")
		}
		if m.Env.Build.File != "" {
			path := filepath.Clean(m.Env.Build.File)
			if filepath.IsAbs(m.Env.Build.File) || path == ".." || strings.HasPrefix(path, ".."+string(filepath.Separator)) {
				return fmt.Errorf("env.build.file must be a relative path within the build context")
			}
		}
		seenBuildSecrets := map[string]struct{}{}
		for _, key := range m.Env.Build.Secrets {
			if !envKeyPattern.MatchString(key) {
				return fmt.Errorf("env.build.secrets contains invalid environment key %q", key)
			}
			if _, exists := seenBuildSecrets[key]; exists {
				return fmt.Errorf("env.build.secrets contains duplicate environment key %q", key)
			}
			seenBuildSecrets[key] = struct{}{}
		}
	}

	if err := m.Expose.ValidateInternalRoute(); err != nil {
		return err
	}
	if m.Expose.Enabled {
		if m.Expose.Domain == "" && !m.Expose.InternalOnly() {
			return fmt.Errorf("expose.domain is required when expose.enabled is true")
		}
		if !m.Expose.InternalOnly() && !domainPattern.MatchString(m.Expose.Domain) {
			return fmt.Errorf("expose.domain must be a valid hostname")
		}
		for _, domain := range m.Expose.Domains {
			if !domainPattern.MatchString(domain) {
				return fmt.Errorf("expose.domains must contain valid hostnames")
			}
		}
		if !pathPrefixPattern.MatchString(m.Expose.PathPrefix) {
			return fmt.Errorf("expose.path_prefix must be an absolute HTTP path without query or fragment")
		}
	}
	if m.Expose.BlueGreen != nil && *m.Expose.BlueGreen && !m.Expose.Enabled {
		return fmt.Errorf("expose.blue_green requires expose.enabled")
	}
	for environment, ingress := range m.IngressEnvironments {
		if strings.TrimSpace(environment) == "" {
			return fmt.Errorf("ingress.environments contains an empty environment")
		}
		if err := validateIngressEnvironment(ingress, environment); err != nil {
			return err
		}
	}
	for environment, resources := range m.ResourceEnvironments {
		if strings.TrimSpace(environment) == "" {
			return fmt.Errorf("resources.environments contains an empty environment")
		}
		if err := validateResourceOverride(resources, "resources.environments."+environment); err != nil {
			return err
		}
	}
	if err := m.validateComposeCompatibility(); err != nil {
		return err
	}

	return nil
}

func validateResourceOverride(resources ResourceOverride, field string) error {
	if resources.Limits == nil && resources.Reservations == nil {
		return fmt.Errorf("x-noops.%s must define limits or reservations", field)
	}
	for name, values := range map[string]*ResourceValues{
		"limits":       resources.Limits,
		"reservations": resources.Reservations,
	} {
		if values == nil {
			continue
		}
		if values.CPUs != "" {
			cpus, err := strconv.ParseFloat(values.CPUs, 64)
			if err != nil || cpus <= 0 {
				return fmt.Errorf("x-noops.%s.%s.cpus must be a positive number", field, name)
			}
		}
		if values.Memory != "" && !regexp.MustCompile(`^[1-9][0-9]*[kKmMgGtT]i?[bB]?$`).MatchString(values.Memory) {
			return fmt.Errorf("x-noops.%s.%s.memory must be a positive byte value such as 512M", field, name)
		}
		if values.Pids != nil && *values.Pids <= 0 {
			return fmt.Errorf("x-noops.%s.%s.pids must be positive", field, name)
		}
		if values.CPUs == "" && values.Memory == "" && values.Pids == nil {
			return fmt.Errorf("x-noops.%s.%s must define a resource value", field, name)
		}
	}
	return nil
}

func anyIngressEnabled(environments map[string]Expose) bool {
	for _, ingress := range environments {
		if ingress.Enabled {
			return true
		}
	}
	return false
}

func validateIngressEnvironment(ingress Expose, environment string) error {
	field := "ingress.environments." + environment
	if err := ingress.ValidateInternalRoute(); err != nil {
		return fmt.Errorf("%s: %w", field, err)
	}
	if ingress.Enabled {
		if ingress.Domain == "" && !ingress.InternalOnly() {
			return fmt.Errorf("%s.domain is required when %s.enabled is true", field, field)
		}
		if !ingress.InternalOnly() && !domainPattern.MatchString(ingress.Domain) {
			return fmt.Errorf("%s.domain must be a valid hostname", field)
		}
		for _, domain := range ingress.Domains {
			if !domainPattern.MatchString(domain) {
				return fmt.Errorf("%s.domains must contain valid hostnames", field)
			}
		}
		if !pathPrefixPattern.MatchString(ingress.PathPrefix) {
			return fmt.Errorf("%s.path_prefix must be an absolute HTTP path without query or fragment", field)
		}
	}
	if ingress.BlueGreen != nil && *ingress.BlueGreen && !ingress.Enabled {
		return fmt.Errorf("%s.blue_green requires %s.enabled", field, field)
	}
	return nil
}

func (b NoOpsBuild) Validate(imageBuild bool) error {
	if b.Timeout != "" {
		if _, err := time.ParseDuration(b.Timeout); err != nil {
			return fmt.Errorf("x-noops.build.timeout must be a Go duration: %w", err)
		}
	}
	if b.Resources.CPUs != "" {
		cpus, err := strconv.ParseFloat(b.Resources.CPUs, 64)
		if err != nil || cpus <= 0 {
			return fmt.Errorf("x-noops.build.resources.cpus must be a positive number")
		}
	}
	if b.Resources.Memory != "" && !regexp.MustCompile(`^[1-9][0-9]*[kKmMgGtT]i?[bB]?$`).MatchString(b.Resources.Memory) {
		return fmt.Errorf("x-noops.build.resources.memory must be a positive byte value such as 2Gi")
	}
	if b.Source.Git == nil {
		return nil
	}
	if !imageBuild {
		return fmt.Errorf("x-noops.build.source.git requires a Compose build")
	}
	git := b.Source.Git
	u, err := url.Parse(git.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return fmt.Errorf("x-noops.build.source.git.url must be an HTTPS repository URL without embedded credentials")
	}
	if len(git.Environments) == 0 {
		return fmt.Errorf("x-noops.build.source.git.environments is required")
	}
	for environment, settings := range git.Environments {
		if strings.TrimSpace(environment) == "" || strings.TrimSpace(settings.Ref) == "" {
			return fmt.Errorf("x-noops.build.source.git.environments entries require an environment and ref")
		}
		for modulePath, ref := range settings.Submodules {
			if !regexp.MustCompile(`^[A-Za-z0-9_.-]+(/[A-Za-z0-9_.-]+)*$`).MatchString(modulePath) || path.Clean(modulePath) != modulePath || modulePath == "." || modulePath == ".." || strings.HasPrefix(modulePath, "../") {
				return fmt.Errorf("Git submodule path %q must be a relative checkout path without traversal", modulePath)
			}
			if ref == "" || strings.HasPrefix(ref, "-") || strings.ContainsAny(ref, " \t\r\n\x00:") {
				return fmt.Errorf("Git submodule %q requires a branch, tag or commit ref", modulePath)
			}
		}
	}
	return nil
}

func (m Manifest) validateComposeCompatibility() error {
	if m.Compose == nil {
		return nil
	}
	root := m.Compose
	if root.Kind == 1 && len(root.Content) > 0 {
		root = root.Content[0]
	}
	services := mapValue(root, "services")
	if services == nil || len(services.Content) != 2 {
		return nil
	}
	service := services.Content[1]
	if mapValue(service, "container_name") != nil {
		return fmt.Errorf("service %q: container_name is incompatible with Docker Swarm scheduling; remove it", m.Name)
	}
	if m.Expose.Enabled && mapValue(service, "ports") != nil {
		return fmt.Errorf("service %q: ports conflicts with No Oops-managed ingress; remove public HTTP ports", m.Name)
	}
	if env := mapValue(service, "environment"); env != nil && env.Kind == 4 {
		for i := 0; i+1 < len(env.Content); i += 2 {
			key, value := env.Content[i].Value, env.Content[i+1].Value
			lower := strings.ToLower(key)
			if (strings.Contains(lower, "password") || strings.Contains(lower, "secret") || strings.Contains(lower, "token") || strings.Contains(lower, "api_key") || strings.Contains(lower, "private_key")) && value != "" && !strings.Contains(value, "${") {
				return fmt.Errorf("service %q: plaintext credential %q must move to a managed secret", m.Name, key)
			}
		}
	}
	return nil
}

func (s *EnvSecrets) Validate() error {
	switch s.Resolution {
	case "env", "file":
	default:
		return fmt.Errorf("env.secrets.resolution must be \"env\" or \"file\", got %q", s.Resolution)
	}
	return nil
}

// InternalOnly reports whether an explicitly enabled blue/green route has no
// public hostname. A hostname keeps the existing public ingress behavior.
func (e Expose) InternalOnly() bool {
	return e.BlueGreen != nil && *e.BlueGreen && e.Domain == "" && len(e.Domains) == 0
}

func (e Expose) ValidateInternalRoute() error {
	if e.InternalOnly() && (e.TLS || e.TLSCertificate != "") {
		return fmt.Errorf("internal-only ingress cannot use tls or tls_certificate without a public domain")
	}
	return nil
}
