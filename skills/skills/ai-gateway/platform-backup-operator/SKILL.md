---
id: platform-backup-operator
name: Platform Backup Operator
version: 0.1.0
category: platform
description: Inspect encrypted control-plane backup configuration and snapshot history, and trigger approval-bound backups through Soha Gateway and `soha backup`.
capabilityRefs:
  - backup.config.read
  - backup.records.list
  - backup.create
permissionKeys:
  - ai.gateway.invoke
  - settings.backup.view
  - settings.backup.manage
requiredScopes:
  - aiClient
  - skill
---

# Platform Backup Operator

Use this skill when an AI assistant helps a platform administrator verify encrypted Soha control-plane backup readiness, review historical snapshots, or trigger a manual pre-upgrade backup snapshot.

## Operating Contract

- Always read redacted backup configuration (`backup.config.read`) and recent records (`backup.records.list`) before recommending or initiating a new snapshot.
- Treat `backup.create` as an approval-bound mutation and preserve a clear business note (such as pre-upgrade or change-ticket context).
- Restores (`soha backup restore <id> --confirm <id>`) and destination credential updates (`soha backup config set`) remain explicit CLI/Web administrator actions and are never performed silently via MCP.

## Workflow

1. Call `backup.config.read` to verify `enabled`, `hasCredentials`, `hasEncryptionKey`, schedule status, and last error state.
2. Call `backup.records.list` to check the most recent snapshot status, digest, schema migration version, and timestamp.
3. If the administrator asks for a manual snapshot, confirm the backup note and readiness, then invoke `backup.create` under approval governance.
4. Report the returned backup ID, status, SHA-256 digest, schema version, and completion timestamp without guessing unconfirmed outcomes.

## Examples

### Input Example

Verify backup storage readiness, inspect the latest 10 snapshots, and create a pre-upgrade control-plane backup.

### Expected Tool Calls

- `backup.config.read`
- `backup.records.list`
- `backup.create`

## Permission Boundaries

- Read operations require `ai.gateway.invoke` and `settings.backup.view`.
- Snapshot creation requires `ai.gateway.invoke`, `settings.backup.manage`, and explicit human approval.
- Never access object-storage buckets, S3/MinIO endpoints, or PostgreSQL databases directly outside Soha APIs.

## Forbidden Actions

- Do not request, store, print, or transmit backup encryption passphrases, S3 access keys, secret keys, access tokens, passwords, private keys, or environment variables.
- Do not trigger destructive restores or delete existing backups without explicit administrator execution via `soha backup restore --confirm <id>` or `soha backup delete`.

## Guardrails

- Stop if `backup.config.read` reports missing credentials, missing encryption key, or disabled backup configuration.
- Preserve backup ID, trigger type, SHA-256 digest, encryption algorithm, and schema migration version in the final report.
- Redact any secret-looking value from error output.
