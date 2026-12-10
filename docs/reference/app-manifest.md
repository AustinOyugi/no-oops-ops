# App manifest reference

The manifest is Docker Compose YAML. Existing Compose is the source of truth: No Oops Ops retains fields it does not
own, including later compatible Compose fields, and removes `x-noops` before handing the generated stack to Docker.
Relative `env_file`, bind-mount, config, and secret file paths are made absolute when the generated stack is written to
state.

## Manifest format

No Oops Ops accepts a Compose-shaped manifest with one or more services. Standard Docker and Swarm fields remain owned
by the application. No Oops Ops features remain under `x-noops`.

```yaml
services:
  api:
    image: registry.example.com/api:1.2.3
    command: ["serve"]
    healthcheck:
      test: ["CMD", "true"]
    deploy:
      replicas: 2
    x-noops:
      service:
        internal_port: 8080
      ingress:
        enabled: true
        domains: [api.example.com]
      env:
        file: api.env.yml
```

Lifecycle operations target an app alias from the workspace `apps.yml` and a service explicitly:
`noops -e <env> release api`, `noops -e <env> deploy api`, or an explicit `--service api` / `--all`. A service selector
can be
omitted when the manifest has exactly one service. `--all` uses a stable
dependency order from `x-noops.depends_on` and stops at the first failure. Compose `depends_on` is preserved, but is not
a Swarm readiness guarantee; applications must retry dependencies at runtime. The earlier top-level `name`, `image`, and
`service` format is not supported.

No Oops rejects `container_name` because Swarm schedules service tasks, rejects public `ports` on ingress-managed
services, and rejects plainly embedded credential-like environment values. Move such values to managed No Oops secrets.
`x-noops.expose` remains accepted as a compatibility alias for `x-noops.ingress`.

### Internal-only blue/green

Set `blue_green: true` without a public hostname to enable the managed internal
HTTP route and blue/green promotion:

```yaml
services:
  api:
    image: registry.example.test/api:1
    healthcheck:
      test: [CMD, curl, -f, http://localhost:8080/health]
    x-noops:
      service:
        internal_port: 8080
      ingress:
        blue_green: true
```

Consumers on the environment network call
`http://ingress.noops.internal/<environment>/api/...`. Noops strips the
`/<environment>/api` prefix. It keeps the active route while the candidate
converges and completes the configured monitor window, then promotes the
candidate using the existing nginx handoff. The first deployment establishes the
route; later deployments use blue/green. Named-volume restrictions still apply.
Direct calls to the Swarm application service bypass this handoff.

This also works inside `ingress.environments.<environment>`. Add `domain` or
`domains` to serve a public route as well. Without a public hostname, `tls` and
`tls_certificate` are rejected. No application port should be published.
The internal hostname uses the shared nginx listener; it is a routing convention,
not an access-control boundary against clients that can reach nginx and set the
Host header.

### Environment-specific ingress

Use `x-noops.ingress.environments` when one manifest is deployed to multiple
environments that need distinct public routes. The deployment environment
selects one entry; an environment without an entry receives no ingress route.

```yaml
x-noops:
  service:
    internal_port: 8080
  ingress:
    environments:
      canary:
        domain: canary.partner.example.com
        path_prefix: /
        tls_certificate: cloudflare-origin
        proxy:
          client_max_body_size: 100m
      prod:
        domain: partner.example.com
        path_prefix: /
        tls_certificate: cloudflare-origin
        proxy:
          client_max_body_size: 100m
```

The established flat `x-noops.ingress` form remains supported and applies to
the environment passed to `noops deploy`.

### Environment-specific resources

Use `x-noops.resources.environments` to apply runtime CPU or memory settings to
only the selected deployment environment. The override is merged into the
standard Compose `deploy.resources` section; environments without an entry are
unchanged.

```yaml
x-noops:
  resources:
    environments:
      dev:
        limits:
          memory: 512M
          cpus: "1"
```

Supported values are `limits` and `reservations`, each with `memory`, `cpus`,
or `pids`. Existing standard Compose resource values remain in effect when an
override specifies only one value.

## Supported fields

| Field                                           | Required        | Default | Meaning                                                                                                                                                          |
|-------------------------------------------------|-----------------|---------|------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `services.<name>`                               | Yes             | —       | A Compose service. Its `image`, `build`, execution, environment, networks, volumes, configs, secrets, health check, labels, and `deploy` settings are preserved. |
| `services.<name>.image`                         | Yes             | —       | Upstream image reference. It is replaced in the generated stack with the recorded immutable release image.                                                       |
| `services.<name>.build`                         | No              | —       | Standard Compose build configuration. When present, No Oops builds it before release.                                                                            |
| `services.<name>.x-noops.service.internal_port` | Yes for ingress | —       | Private application port used by managed nginx ingress.                                                                                                          |
| `services.<name>.x-noops.build.source.git`      | No              | —       | Environment-scoped Git repository used as the isolated build context.                                                                                            |
| `services.<name>.x-noops.build.resources`       | No              | —       | CPU and memory limits applied to Docker build steps.                                                                                                             |
| `services.<name>.x-noops.build.timeout`         | No              | —       | Maximum duration of a build.                                                                                                                                     |
| `services.<name>.x-noops.build.no-cache`        | No              | `false` | Passes `--no-cache` to Docker. Use for cache-warming builds whose mounted-cache side effects must run every release.                                             |
| `services.<name>.x-noops.deploy`                | No              | `true`  | Set to `false` for a release-only service. `release --all` still builds it, while deploy, rollback, and remove skip it.                                          |

| `services.<name>.x-noops.env.file`              | No | — | Environment YAML file, relative to the manifest; individual
items can select shared values with `from_config`. Omit
`x-noops.env` entirely when the service has no environment values or secret bindings. |
| `services.<name>.x-noops.env.build.file`        | No | — | Relative dotenv file to generate in the temporary build
context from ordinary environment values. |
| `services.<name>.x-noops.env.secrets`           | No | — | Allow-listed versioned secret references and delivery
mode. |
| `services.<name>.x-noops.ingress.*`             | No | disabled | Managed nginx route, TLS, and blue/green settings;
`environments.<environment>` selects a route for that deployment environment. |
| `services.<name>.x-noops.resources.environments.<environment>` | No | — | Runtime Compose resource values merged into `deploy.resources` only for the selected environment. |
| `services.<name>.x-noops.rollout.*`             | No | See below | No Oops convergence monitoring settings. It does
not replace existing `deploy.update_config`, `rollback_config`, or restart policy. |
| `services.<name>.x-noops.depends_on`            | No | `[]`      | Release and deployment ordering for `--all`; not a
runtime readiness guarantee. |

Build resource limits are opt-in. When `resources` is omitted, No Oops passes no CPU or memory limit to Docker. You may
set either `cpus` or `memory` independently; only the explicitly configured value is passed to the build.

`healthcheck.test` must be an array accepted by Docker. Duration values use Go duration syntax, such as `30s` or `2m`.

## Git build contexts

When `x-noops.build.source.git` is present, No Oops fetches the configured environment's repository/ref into a temporary
workspace and records the resolved commit SHA with the release. Private-source tokens are mounted only into a one-shot
Swarm Git-fetch task as a Swarm secret. The Compose
`build.context` and `build.dockerfile` paths are resolved from that checkout; every resulting Docker build runs in a
one-shot Swarm build task, and no application toolchain or Git installation is required on the host.

```yaml
build:
  context: .
  dockerfile: Dockerfile
x-noops:
  build:
    source:
      git:
        url: https://github.com/example/api.git
        environments:
          prod:
            # May be a branch, tag, or commit SHA. The resolved commit is recorded.
            ref: refs/heads/main
            secret: github-readonly
    resources:
      cpus: "1.5"
      memory: 2Gi
    timeout: 20m
    # Forces Dockerfile RUN steps to execute even when a prior layer is cached.
    # Useful when the step populates a BuildKit cache mount for another build.
    no-cache: true
```

### Refresh selected submodules for each build

Submodules normally use the commits recorded in the parent repository. An environment
can explicitly refresh selected submodules to the latest branch/tag/ref before Docker
receives the build context:

```yaml
x-noops:
  build:
    source:
      git:
        url: https://github.com/example/furushi-service.git
        environments:
          dev:
            ref: develop
            secret: github-readonly
            submodules:
              vendor/email-templates: develop
          prod:
            ref: main
            secret: github-readonly
            submodules:
              vendor/email-templates: main
```

The path must be an existing Git submodule in the checked-out parent revision. The
same read-only Git credential must access both repositories. Every release fetches
the configured submodule ref; a missing branch or unknown submodule fails the build
rather than silently using the old pin. Only the temporary build checkout changes;
neither repository's tracked submodule pointer is committed or pushed.

Resolved submodule refs and SHAs are saved in release metadata and included in the
release-tag hash. A new template commit therefore produces a new image tag even
when Furushi's parent commit is unchanged. Environments without `submodules` retain
their existing pinned behavior. This setting requires a Noops CLI build containing
submodule-refresh support.

The release tag uses that resolved commit SHA together with a build-input hash. When `x-noops.env.build.file` is
configured,
ordinary values from `x-noops.env.file` are materialized into that ephemeral dotenv file before Docker builds;
`from_secret` values remain runtime-only by default. An explicit `env.build.secrets` allow-list can make a private
secret
available only as a standard BuildKit secret mount; see [environment files](env-file.md). A Git credential is optional
for public
repositories; when configured, create it for the same environment with `noops secret set` and supply only the provider
access-token value. The `secret` value is the secret key, not the token itself.
`x-noops.source.build.command` is unsupported: build commands belong in Dockerfile stages so they cannot leak language
runtimes onto the host. Builds are serialized per workspace to avoid competing for a single server's resources.

## Rollout defaults

The defaults are: update `order: start-first`, `parallelism: 1`, `delay: 10s`, `failure_action: rollback`; restart
`condition: on-failure`, `delay: 10s`, `max_attempts: 5`, `window: 70s`; rollback `order: start-first`,
`parallelism: 1`, `delay: 0s`, `failure_action: pause`; and `convergence_timeout: 2m`.

`rollout.monitor` defaults to `healthcheck.start_period + retries × interval + timeout + 10s`. Override it only when the
application needs a longer or shorter Swarm monitoring window. `max_failure_ratio` for both update and rollback must be
between 0 and 1.

Rollout uses consecutive time windows: `rollout.convergence_timeout` is the time allowed for the desired tasks to
converge, then `rollout.monitor` is the observation window before the final readiness decision. The monitor window
starts only after
convergence and does not consume the convergence timeout. Both the expected image and all desired running tasks
are required, including the expected image on the running tasks themselves. The monitor window does not restart
when tasks fail or recover. Noops tracks the task identities present when monitoring starts. Missing or replaced
tasks, loss of convergence, or new failed/rejected tasks make the rollout fail at the end of the window, even if
Swarm restores the desired count. Historical failures present before monitoring are ignored. Swarm paused and
rollback outcomes fail immediately. Swarm owns container health checks and removes unhealthy tasks; configure
the monitor to cover startup grace and health-failure detection, since Running alone is not a health verdict.
On monitor failure or timeout, blue/green candidates are removed. In-place services are asked to roll back to their
previous Swarm
specification; a first deployment without a previous specification is scaled to zero. Recovery command failures
are reported with the deployment failure. Noops waits for in-place recovery before archiving the operation
journal and releasing its lock. If recovery fails or times out, the journal remains for inspection.

For development feedback loops, `noops -e <environment> deploy --quick <app>` temporarily uses
`healthcheck.start_period`
as the monitor window while retaining the manifest's `rollout.convergence_timeout`. It does not change the manifest; a
later normal deploy uses the configured monitor again.

## Additional and shared networks

Noops adds the environment network alongside the selected service's declared Compose networks. Both list
and mapping syntax are supported. Network aliases and attachment options are preserved, as are top-level
network definitions (including external names, driver options, and IPAM). The environment network remains
external and managed by Noops; declaring incompatible options for its name is an error.

If a service references a network without a top-level definition, Noops generates
`external: true` and `name: <network-key>` for it. Explicit definitions, including empty definitions, take
precedence and keep their declared Compose behavior.

To let a canary application use a Postgres instance deployed in prod, attach a shared network in
both manifests. Deploy automatically creates missing external networks attached to the selected service as
Swarm overlay networks. Existing networks are reused after checking their driver and scope; incompatible
networks produce an error. Unused declarations are not provisioned. Compose-owned networks without
`external: true` remain Docker's responsibility, preserving their driver and IPAM options.

Add this attachment to the existing prod Postgres service, retaining its other configuration:

```yaml
services:
  postgres:
    networks:
      shared-data:
        aliases: [shared-postgres]
```

Add the shared network to each intended consumer, retaining its other configuration:

```yaml
services:
  vybe-builder-service:
    networks: [shared-data]
```

No top-level `networks` block is required for this default. To use a different physical network name, or
declare a Compose-owned network with custom options, supply an explicit top-level definition.

Redeploy the prod Postgres service and the canary consumer. The generated stacks attach Postgres to both
its prod network and `shared-data`, and the consumer to both its canary network and `shared-data`.
The consumer connects to `shared-postgres:5432`; no published host port is required. Use the alias only for
this Postgres service on the shared network. No manual network-create command is needed. Shared external
networks persist independently of these stacks and are not removed when a candidate is cleaned up.

Use separate databases and database roles for prod and canary when sharing the same instance, and store
each environment's credentials in its own Noops secret store. Only services explicitly attached to
`shared-data` gain access to that shared network; other services keep their environment network attachments.

## Public routing

After the application successfully converges, `noops deploy` writes its enabled route to the platform-managed nginx
ingress. nginx forwards requests to the application's private Swarm service and `service.internal_port`; no application
port is published directly. `noops remove` removes the route before stopping the stack.

Blue/green promotion is enabled by default for stateless ingress-managed apps. Named volumes are rejected in blue/green
mode; set `x-noops.ingress.blue_green: false` to use an in-place Swarm update for stateful services. Set
`x-noops.ingress.tls: true` to serve HTTPS. The domain's DNS A/AAAA record must resolve to the Swarm manager and allow
inbound ports 80 and 443. With the default platform ingress, the first deployment makes the HTTP-01 challenge path
available, obtains a Let's Encrypt certificate, and then enables the HTTPS virtual host with HTTP-to-HTTPS redirects.
When `domains` lists multiple hostnames, No Oops requests one certificate whose
Subject Alternative Names cover all names served by that virtual host, including
aliases on other paths sharing the same primary domain. Every name must resolve
to the manager and allow HTTP-01 validation. Existing certificates are checked for
hostname coverage and validity; the next deployment reconciliation reissues a
certificate missing a configured alias, even if it is not near expiry. HTTPS is
enabled only once the certificate covers the configured hostnames.
Subsequent certificate
renewals reload nginx automatically and gracefully. The current renewal service mounts the Docker daemon socket to
signal that reload;
this grants it root-equivalent Docker-host access and is suitable only for the trusted single-node platform. A given
domain/path-prefix pair can be owned by only one deployed app, and all routes sharing a domain must agree on its TLS
setting. Compose `depends_on` is preserved but should not be used as a readiness guarantee.

When `settings.platform.ingress.cloudflare: true`, HTTPS routes must use an imported certificate and must not use
`x-noops.ingress.tls: true`. Cloudflare mode does not use ACME or prompt for an email. Import a Cloudflare Origin
certificate/key pair with
`noops certificate import <name> <certificate.pem> <private-key.pem>`, then set
`x-noops.ingress.tls_certificate: <name>`.
Imported keys are stored in the platform nginx data directory with owner-only permissions and mounted read-only in
nginx. Cloudflare must remain proxied with SSL/TLS mode set to Full (strict). No Oops restores the visitor IP from
`CF-Connecting-IP` only when a request originates from a published Cloudflare proxy network.

Managed HTTPS virtual hosts enable HTTP/2, allow TLS 1.2 and TLS 1.3 only, prefer the client cipher order, and use
the X25519 and P-256 ECDH curves.

## Internal routing

Services on the shared network can call exposed applications through the nginx alias `ingress.noops.internal`, without
depending on a release-specific Swarm service name. The internal URL is
`http://ingress.noops.internal/<environment>/<app>/...`; nginx strips the internal prefix before proxying the request.
For example, the development `api` app is reachable internally as `http://ingress.noops.internal/dev/api/health` and
receives `/health`.

Nginx keeps generated external routes in one file per domain and internal routes in one file per environment/app. This
keeps each route owner isolated while nginx still loads one effective configuration.

### Cancelling a deployment

Ctrl+C (SIGINT) or SIGTERM cancels deployment work before promotion. Noops keeps the operation lock while
running recovery with a separate context, allowing up to one minute: unpromoted blue/green candidates are
removed, in-place updates roll back, and first deployments are scaled to zero. In-place recovery is confirmed
before the operation journal is archived as `operation.json.recovered-*`, allowing the next deploy to proceed.
If recovery fails or times out, the journal remains and the failure is reported.

Once promotion begins, routing and deployment metadata finish together under a bounded one-minute context.
Cancellation during this step waits for that work to finish. Failed promotion retains its journal for inspection.
SIGKILL, power loss, or a wrapper that does not forward signals cannot run graceful cleanup; the durable journal
continues to protect interrupted work on the next deploy.
