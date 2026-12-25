<h1 align="center">soha</h1>

<p align="center">
  An operations workspace for small and midsize teams that run their own systems.
</p>

<p align="center">
  <a href="https://opensoha.com/">Website</a>
  · <a href="#live-demo">Live Demo</a>
  · <a href="https://docs.opensoha.com/">Documentation</a>
  · <a href="#quick-start">Quick Start</a>
  · <a href="./README-cn.md">简体中文</a>
</p>

## Live Demo

Open [demo.opensoha.com](https://demo.opensoha.com/) to try the console with sample workloads.

| Username | Password |
| --- | --- |
| `opensoha` | `opensoha` |

## Features

| Area | What you can do |
| --- | --- |
| Network and identity | Manage internal apps, identity providers, Outposts, sites, and access policies. Connect with the desktop App for managed VPN and proxy access. |
| Infrastructure | Operate Kubernetes clusters and Helm releases, Docker hosts and Compose projects, and VMs on KubeVirt or Proxmox VE. |
| Application delivery | Build and release applications with reusable templates, approvals, execution records, and registries. |
| Observability | Investigate incidents with logs, metrics, events, and alerts. Manage notifications and on-call schedules. |
| AI and remote execution | Investigate issues with MCP tools and skills. Connect remote clusters and run durable tasks through the Soha Agent. |
| Access and audit | Control access with roles, policies, and scope grants. Review audit and operation logs. |

## Quick Start

### Try with Docker Compose

Run the published Core image, which includes the Web console.

```bash
git clone --branch v0.1.16 --depth 1 https://github.com/opensoha/soha.git
cd soha
SOHA_IMAGE=ghcr.io/opensoha/soha:v0.1.16 \
  docker compose -f deploy/docker-compose.yaml up -d --no-build --wait soha
```

Open [localhost:8080](http://localhost:8080/) and sign in with the local bootstrap account `opensoha` / `opensoha`.

**Replace the initial credentials and all four system keys before exposing Soha outside loopback.** See the [configuration guide](https://docs.opensoha.com/en/docs/operations/configuration).

### Develop from source

You need Go 1.27.5+, Node.js 22.23.4, and either Docker or PostgreSQL 18.4 with pgvector 0.8.5. Start from the repository root.

```bash
corepack enable
pnpm install --frozen-lockfile
make init DEV_DB_MODE=local
make dev-local
```

The Web console runs at [localhost:5173](http://localhost:5173/) and the API at [localhost:8080](http://localhost:8080/). For an external database, configure `configs/config.yaml`, then run `make init` and `make`. See [Local Development](https://docs.opensoha.com/en/docs/development/local-development) for database setup and component workflows.

## Deployment

Use the [deployment guide](https://docs.opensoha.com/en/docs/operations/deployment) for installation, upgrades, and secret rotation.

- **Single host** — [Docker Compose](./deploy/docker-compose.yaml), [Core container](./deploy/Dockerfile), or the [native Linux archive](./deploy/native/README.md).
- **Kubernetes** — [Helm charts](https://github.com/opensoha/soha-helm) or [Kustomize manifests](./deploy/kustomization.yaml).
- **Additional runtimes** — [Agent and Outpost](https://docs.opensoha.com/en/docs/operations/agent-runtime), [DSH](./deploy/dsh-hindsight/README.md), and [network access](https://docs.opensoha.com/en/docs/operations/network-access).

## Architecture

Soha Core is a modular Go API backed by PostgreSQL. Release builds embed the React console from the same revision. The source tree includes `contracts/` for API schemas and generated SDKs, `web/` for the console, and `cli/`, `agent/`, `connectors/`, and `skills/` for their respective components. File new issues and pull requests for these components in this repository.

The [Soha Connect](https://github.com/opensoha/soha-connect), [Kubernetes Operator](https://github.com/opensoha/soha-operator), and [documentation site](https://github.com/opensoha/soha-docs) have their own repositories.

## Contributing

Report bugs and suggest changes in [GitHub Issues](https://github.com/opensoha/soha/issues). For code changes, start with the [repository guide](./AGENTS.md) and [testing guide](./docs/testing.md). Run `make help` for common development commands.

## License

[Apache License 2.0](./LICENSE).
