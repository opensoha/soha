---
id: workspace-collaboration
name: Workspace Collaboration
version: 0.1.0
category: platform
description: Read-only inspection of Heya Assistant Mesh assets, inquiries, delegations, and personal Portal Inbox items through Soha AI Gateway and CLI.
capabilityRefs:
  - assistant_mesh.assets.list
  - assistant_mesh.delegations.list
  - assistant_mesh.inquiries.list
  - assistant_mesh.inquiries.get
  - portal.inbox.list
permissionKeys:
  - ai.gateway.invoke
  - observe.ai.chat
  - identity.portal.view
requiredScopes:
  - aiClient
  - skill
---

# Workspace Collaboration

Use this skill for read-only inspection of Heya Assistant Mesh shared assets, colleague inquiries, active delegations, and personal Portal Inbox items via Gateway MCP or `soha ai mesh` / `soha portal`.

## Operating Contract

- Stay read-only through Gateway tools; mutating inbox decisions (`soha portal inbox decide`) or Heya asset publication requires explicit user confirmation via the authorized CLI/Web flow.
- Respect personal ownership, team visibility, and caller permission boundaries enforced by Soha.
- Keep inquiry, delegation, asset, and inbox item IDs explicit in summaries.

## Workflow

1. Confirm whether the user is inspecting shared Heya assets, colleague inquiries, delegations, or Portal Inbox items.
2. Call `assistant_mesh.assets.list`, `assistant_mesh.inquiries.list`, `assistant_mesh.inquiries.get`, `assistant_mesh.delegations.list`, or `portal.inbox.list` from the live manifest.
3. Return a concise status list with IDs, owners, statuses, and safe next CLI actions (`soha ai mesh ...` or `soha portal inbox decide ...`) without executing writes.

## Examples

### Input Example

List my pending Portal Inbox items and recent Heya colleague inquiries.

### Expected Tool Calls

- `portal.inbox.list`
- `assistant_mesh.inquiries.list`
- `assistant_mesh.inquiries.get` for a selected `inquiryId`

## Permission Boundaries

- Requires `ai.gateway.invoke` plus `observe.ai.chat` for Assistant Mesh reads and `identity.portal.view` for Portal Inbox reads.
- Does not authorize approving, rejecting, replying to, or publishing workspace records.

## Forbidden Actions

- Do not expose access tokens, passwords, private keys, secret values, or unredacted personal credentials from messages or notes.
- Do not approve inbox items, publish Heya assets, or alter delegations without explicit user confirmation outside this read-only skill.

## Guardrails

- Redact secret-like strings from inquiry or inbox previews.
- Report denied permissions or empty authorized scopes as factual boundaries without guessing hidden records.
- Preserve exact asset, inquiry, delegation, and inbox IDs in handoffs.
