package sohacli

func catalogSpec(name, usage, summary string, actions ...string) commandSpec {
	return commandSpec{Name: name, Usage: usage, Summary: summary, CompletionWords: actions}
}

func observeCommandSpec() commandSpec {
	return commandSpec{Name: "observe", Usage: "soha observe <summary|metrics|traces|alerts|events|healing-runs|oncall> [options]", Summary: "Query telemetry and explicitly operate scoped alerts, on-call schedules, and healing runs", Handler: runObserve, Subcommands: []commandSpec{
		catalogSpec("summary", "soha observe summary [options]", "Read monitoring summary"),
		catalogSpec("metrics", "soha observe metrics query --input FILE|- [options]", "Query a bounded metric window", "query"),
		catalogSpec("traces", "soha observe traces query --input FILE|- [options]", "Query bounded authorized traces", "query"),
		catalogSpec("alerts", "soha observe alerts <list|get|assign|acknowledge> [ID] [options]", "Read or explicitly claim and acknowledge alerts", "list", "get", "assign", "acknowledge"),
		catalogSpec("events", "soha observe events <list|get|acknowledge|resolve|heal> [ID] [options]", "Read and operate alert events; heal requires --policy-id", "list", "get", "acknowledge", "resolve", "heal"),
		catalogSpec("healing-runs", "soha observe healing-runs <list|get|request|approve|reject|retry> [ID] [options]", "Recover an original request or decide a healing run under current server policy", "list", "get", "request", "approve", "reject", "retry"),
		{Name: "oncall", Usage: "soha observe oncall <schedules|rotations|escalation-policies|assignment-rules|current|resolve|tasks> [options]", Summary: "Inspect and manage on-call schedules, rotations, escalation policies, assignment rules, and active tasks", Subcommands: []commandSpec{
			catalogSpec("schedules", "soha observe oncall schedules <list|create|update> [SCHEDULE_ID] [options]", "List, create, or update on-call schedules", "list", "create", "update"),
			catalogSpec("rotations", "soha observe oncall rotations <list|create|update> [ROTATION_ID] [options]", "List, create, or update on-call rotations", "list", "create", "update"),
			catalogSpec("escalation-policies", "soha observe oncall escalation-policies <list|create|update> [POLICY_ID] [options]", "List, create, or update on-call escalation policies", "list", "create", "update"),
			catalogSpec("assignment-rules", "soha observe oncall assignment-rules <list|create|update> [RULE_ID] [options]", "List, create, or update on-call assignment rules", "list", "create", "update"),
			catalogSpec("current", "soha observe oncall current --ref REF [options]", "Resolve the active on-call responder for a schedule or escalation policy"),
			catalogSpec("resolve", "soha observe oncall resolve [--alert-id ID] [--service SVC] [--severity SEV] [options]", "Resolve on-call assignment for an alert context"),
			catalogSpec("tasks", "soha observe oncall tasks [--limit N] [options]", "List active on-call tasks"),
		}},
	}}
}
func directoryCommandSpec() commandSpec {
	return commandSpec{Name: "directory", Usage: "soha directory <sync|runs|runtime|events> [options]", Summary: "Preview and operate directory synchronization without exporting connector credentials", Handler: runDirectory, Subcommands: []commandSpec{
		catalogSpec("sync", "soha directory sync <preview|start|request> [UUID] --connection-id ID [--idempotency-key UUID] [--yes] [options]", "Preview, start once with an original UUID, or query that request without replaying it", "preview", "start", "request", "--idempotency-key", "--connection-id"),
		catalogSpec("runs", "soha directory runs <list|get|cancel> [RUN] [--connection-id ID] [--yes] [options]", "Read runs or cancel one original run", "list", "get", "cancel"),
		catalogSpec("runtime", "soha directory runtime get --connection-id ID [options]", "Read callback, reconciliation and backlog state", "get"),
		catalogSpec("events", "soha directory events <list|retry> [EVENT] --connection-id ID [--yes] [options]", "Read events or retry one failed original event", "list", "retry"),
	}}
}
func networkAccessCommandSpec() commandSpec {
	return commandSpec{Name: "network-access", Usage: "soha network-access <sessions|telemetry|enrollments|access-grants|policy|conflicts|sites|gateways|radius-pools|vpn|onboarding|response|proxy-instances> [options]", Summary: "Inspect access and submit server-validated session plans, sites, gateways, RADIUS pools, VPN, endpoint onboarding/response, proxy, grants and enrollment operations", Handler: runNetworkAccess, Subcommands: []commandSpec{
		catalogSpec("sessions", "soha network-access sessions <list|get|plan|execute|command|request> [ID|PLAN_HASH] [--session-id ID] [options]", "Review session actions; observe an original command by ID or the reviewed planHash without replay", "list", "get", "plan", "execute", "command", "request"),
		catalogSpec("telemetry", "soha network-access telemetry get [options]", "Read network access telemetry", "get"),
		catalogSpec("enrollments", "soha network-access enrollments <list|get|create|revoke> [ID] [options]", "Issue or revoke bounded runtime enrollment; --show-access-details explicitly exports one-time credentials", "list", "get", "create", "revoke"),
		catalogSpec("access-grants", "soha network-access access-grants <list|get|create|revoke> [ID] [options]", "Issue or revoke scoped access; recent server MFA still applies to creation", "list", "get", "create", "revoke"),
		catalogSpec("policy", "soha network-access policy <snapshot|preview> [options]", "Read compiled policy or preview one authorized decision", "snapshot", "preview"),
		catalogSpec("conflicts", "soha network-access conflicts analyze --input FILE|- [options]", "Analyze explicit runtime network ranges", "analyze"),
		catalogSpec("sites", "soha network-access sites <list|get|create|update|delete> [SITE_ID] [options]", "Manage network access sites", "list", "get", "create", "update", "delete"),
		catalogSpec("gateways", "soha network-access gateways <list|get|create|update> [GATEWAY_ID] [options]", "Manage network access gateways", "list", "get", "create", "update"),
		catalogSpec("radius-pools", "soha network-access radius-pools <list|options|get|create|configure|control> [POOL_ID] [options]", "Manage RADIUS service pools, configuration, and runtime controls", "list", "options", "get", "create", "configure", "control"),
		{Name: "vpn", Usage: "soha network-access vpn <dashboard|profiles|selection-policies|selection-preview|current-connection|connection-options|revoke-session|release-revocation> [options]", Summary: "Inspect VPN dashboard and manage VPN profiles, selection policies, and session revocations", Subcommands: []commandSpec{
			catalogSpec("dashboard", "soha network-access vpn dashboard [options]", "Read VPN dashboard telemetry"),
			catalogSpec("profiles", "soha network-access vpn profiles <list|get|create|update|delete|publish|rollback|revisions> [ID] [options]", "Manage VPN profiles and revisions", "list", "get", "create", "update", "delete", "publish", "rollback", "revisions"),
			catalogSpec("selection-policies", "soha network-access vpn selection-policies <list|get|create|update|delete|publish|rollback|revisions> [ID] [options]", "Manage VPN selection policies and revisions", "list", "get", "create", "update", "delete", "publish", "rollback", "revisions"),
			catalogSpec("selection-preview", "soha network-access vpn selection-preview --input FILE|-|--input-json JSON [options]", "Preview VPN selection policy evaluation"),
			catalogSpec("current-connection", "soha network-access vpn current-connection [options]", "Inspect current user VPN connection status"),
			catalogSpec("connection-options", "soha network-access vpn connection-options [options]", "List authorized VPN connection options"),
			catalogSpec("revoke-session", "soha network-access vpn revoke-session <SESSION_ID> [--yes] [options]", "Revoke an active VPN session"),
			catalogSpec("release-revocation", "soha network-access vpn release-revocation <SESSION_ID> [--yes] [options]", "Release a VPN session revocation"),
		}},
		{Name: "onboarding", Usage: "soha network-access onboarding <policy|devices|requests|admin-requests> <action> [options]", Summary: "Operate endpoint onboarding policies, user devices, and admin approval requests", Subcommands: []commandSpec{
			catalogSpec("policy", "soha network-access onboarding policy <get|set> [options]", "Read or update endpoint onboarding policy", "get", "set"),
			catalogSpec("devices", "soha network-access onboarding devices <list|remove> [REQUEST_ID] [options]", "List or remove your onboarded endpoint devices", "list", "remove"),
			catalogSpec("requests", "soha network-access onboarding requests <create|get> [REQUEST_ID] [options]", "Create or inspect an endpoint onboarding request", "create", "get"),
			catalogSpec("admin-requests", "soha network-access onboarding admin-requests <list|approve|reject|revoke|unblock> [REQUEST_ID] [options]", "Review and decide endpoint onboarding requests as an administrator", "list", "approve", "reject", "revoke", "unblock"),
		}},
		{Name: "response", Usage: "soha network-access response <policies|events|presence|maintenance-windows> [options]", Summary: "Operate endpoint response policies, incident events, device presence, and maintenance windows", Subcommands: []commandSpec{
			catalogSpec("policies", "soha network-access response policies <list|get|create|update|delete|publish|rollback|revisions|preview> [ID] [options]", "Manage endpoint response policies", "list", "get", "create", "update", "delete", "publish", "rollback", "revisions", "preview"),
			catalogSpec("events", "soha network-access response events <list|get|restore> [EVENT_ID] [options]", "Inspect or restore endpoint response events", "list", "get", "restore"),
			catalogSpec("presence", "soha network-access response presence <DEVICE_ID> [options]", "Inspect endpoint device presence"),
			catalogSpec("maintenance-windows", "soha network-access response maintenance-windows <list|create|delete> [WINDOW_ID] [options]", "Manage endpoint response maintenance windows", "list", "create", "delete"),
		}},
		{Name: "proxy-instances", Usage: "soha network-access proxy-instances <list|get|connections|close-connection|commands> [options]", Summary: "Inspect proxy instances, live connections, and runtime proxy commands", CompletionWords: []string{"list", "get", "connections", "close-connection", "commands"}},
	}}
}
