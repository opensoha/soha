#!/usr/bin/env python3
"""Validate PostgreSQL migration filenames and sequence numbers.

The legacy <=0153 filenames are frozen because those migrations shipped before
uniqueness was enforced. Every migration from 0154 onward must use a unique
four-digit sequence number.
"""
from pathlib import Path
import re
import sys

MIGRATION_NAME = re.compile(r"^[0-9]{4}_[a-z0-9_]+\.sql$")
LEGACY_MAX_NUMBER = 153
DEFAULT_MIGRATION_DIR = Path(__file__).resolve().parents[1] / "migrations" / "postgres"

# Exact pre-uniqueness baseline, including intentional duplicate sequence
# numbers. Any addition, removal, or rename below 0154 is rejected.
LEGACY_BASENAMES = frozenset("""
    0001_init.sql 0002_alert_storage_cutover.sql 0003_plugins.sql 0004_delivery_drafts.sql
    0005_delivery_plans.sql 0006_delivery_artifact_store.sql 0007_ai_gateway_llm_relay.sql 0008_provider_portal.sql
    0009_provider_portal_constraints.sql 0010_directory_sync.sql 0011_directory_sync_runtime.sql 0012_directory_scim.sql
    0013_directory_ldap_credentials.sql 0014_directory_sync_recovery.sql 0015_team_names_per_hierarchy.sql 0016_directory_team_display_metadata.sql
    0017_ai_knowledge_context.sql 0017_postgres_vector.sql 0018_ai_agent_provider_state.sql 0018_postgres_search_observability.sql
    0019_ai_evaluations.sql 0020_ai_knowledge_production.sql 0021_ai_advanced_intelligence.sql 0022_ai_production_control_plane.sql
    0023_ai_knowledge_ingestion_staging.sql 0024_platform_scope_grants.sql 0025_platform_resource_creation_batches.sql 0026_application_repositories.sql
    0026_runtime_config.sql 0027_delivery_plan_target_matrix.sql 0027_system_integrations.sql 0028_identity_oidc_sessions.sql
    0029_identity_provider_hardening.sql 0030_delivery_blueprint_services.sql 0031_identity_saml.sql 0032_identity_mfa.sql
    0033_identity_runtime_hardening.sql 0034_delivery_manifest_library.sql 0034_directory_sync_incremental.sql 0035_delivery_manifest_archive.sql
    0036_declarative_manifest_sources.sql 0037_manifest_reconciliation_and_proposals.sql 0038_secret_store_leases.sql 0039_vault_kv2_secret_versions.sql
    0040_companion_system.sql 0040_observability_dashboards.sql 0041_docker_operation_callback_tokens.sql 0042_identity_oidc_redirect_uri_regexes.sql
    0043_observability_alert_query_snapshots.sql 0044_compute_workbench_menu_sections.sql 0045_observability_explore_menu.sql 0046_menu_route_alignment.sql
    0047_observability_dashboard_import_ir.sql 0048_builtin_menu_permission_visibility.sql 0049_independent_resource_creation_permission.sql 0050_docker_host_agent_installations.sql
    0051_alert_event_stream_index.sql 0051_independent_workbench_entry_permissions.sql 0052_identity_oidc_client_secret_ciphertext.sql 0053_software_object_storage.sql
    0054_identity_application_access_control.sql 0055_software_package_download_count.sql 0056_multiple_software_object_storages.sql 0057_manifest_package_service_scope.sql
    0058_application_environment_defaults.sql 0058_observability_signal_menus.sql 0059_remove_observability_explore_menu.sql 0060_network_access.sql
    0061_network_access_policy.sql 0062_network_runtime.sql 0063_network_nac.sql 0064_network_certificate_binding.sql
    0065_network_wireguard.sql 0066_network_gateway_management.sql 0067_network_vpn.sql 0068_network_access_grants.sql
    0069_network_device_posture_version.sql 0070_network_mihomo_profiles.sql 0071_network_nac_session_compat.sql 0072_network_gateway_sites.sql
    0073_endpoint_device_inventory.sql 0074_remove_announcement_summary.sql 0075_network_access_devices.sql 0076_network_mihomo_sources.sql
    0077_network_vpn_selection.sql 0078_manifest_kustomize.sql 0079_application_config_version.sql 0080_catalog_template_versions.sql
    0081_service_deployment_templates.sql 0082_delivery_batches.sql 0083_delivery_node_tasks.sql 0084_repository_source_mapping.sql
    0085_helm_delivery.sql 0086_delivery_document_imports.sql 0087_outpost_runtime_observations.sql 0088_delivery_template_sources.sql
    0088_sso_application_access_menus.sql 0089_delivery_triggers.sql 0090_manifest_resource_observations.sql 0091_capability_tasks.sql
    0092_delivery_workflow_creation.sql 0093_delivery_draft_receipts.sql 0094_docker_delivery.sql 0095_docker_project_creation.sql
    0096_virtualization_capacity.sql 0097_virtualization_capacity_observations.sql 0098_virtualization_provider_identity.sql 0099_virtualization_worker_pools.sql
    0100_inspection_capability_triggers.sql 0101_resource_creation_receipts.sql 0102_network_proxy_instances.sql 0103_ai_main_chat.sql
    0104_personal_assistants.sql 0105_native_harness.sql 0106_knowledge_versions_vectors.sql 0107_native_shared_tool_budget.sql
    0108_personal_environments.sql 0109_personal_commands.sql 0110_personal_assistant_avatar.sql 0111_personal_environment_binding.sql
    0112_personal_feed.sql 0113_heya_access.sql 0114_vm_admission_credentials.sql 0115_personal_guest_registration.sql
    0116_personal_vm_binding.sql 0117_personal_guest_renewal.sql 0118_personal_command_exit.sql 0119_personal_browser_controls.sql
    0120_endpoint_response.sql 0120_template_adoption.sql 0121_nas_admission_revalidation.sql 0121_template_migration_policy.sql
    0122_network_eap_credentials.sql 0122_service_reference_candidates.sql 0123_manifest_delivery_context.sql 0123_network_admission_versions.sql
    0124_active_service_references.sql 0124_network_vpn_revocations.sql 0125_cli_authentication.sql 0125_network_proxy_protection.sql
    0125_service_reference_plan_impacts.sql 0126_ai_gateway_approval_identity.sql 0126_network_device_governance.sql 0127_ai_gateway_protected_approval_input.sql
    0127_network_site_dns.sql 0128_native_pod_executions.sql 0128_network_ipv6.sql 0129_native_pod_terminals.sql
    0129_network_workload_bindings.sql 0130_docker_resource_identity.sql 0130_network_management_proofs.sql 0131_network_workload_revocation.sql
    0131_workflow_request_receipts.sql 0132_docker_configuration_requests.sql 0132_network_proxy_history.sql 0133_docker_runtime_identity.sql
    0133_network_dns_reconfiguration.sql 0134_conditional_mutation_receipts.sql 0134_docker_volume_dlp.sql 0135_directory_sync_request_credential.sql
    0135_dlp_response_workflows.sql 0136_endpoint_channel_controls.sql 0137_managed_content_transfers.sql 0138_managed_content_network_holds.sql
    0139_endpoint_channel_identity_types.sql 0140_healing_original_requests.sql 0140_network_dns_reconfiguration_scope.sql 0141_docker_native_terminals.sql
    0141_service_reference_impact_projection.sql 0142_knowledge_embedding_source.sql 0143_memory_backend_sync.sql 0143_outpost_runtime_leases.sql
    0144_outpost_runtime.sql 0144_runtime_upgrade.sql 0145_memory_lifecycle.sql 0145_outpost_execution_owner.sql
    0146_proxy_publication.sql 0146_workbench_runtime_profiles.sql 0147_proxy_deployment.sql 0147_workbench_runtime_assets.sql
    0148_proxy_runtime_commands.sql 0149_proxy_source_invalidation.sql 0150_network_password_verifier.sql 0151_radius_deployment.sql
    0152_oidc_authorization_source.sql 0153_proxy_close_caller_input.sql
""".split())


def validate_migrations(directory: Path, legacy_basenames=LEGACY_BASENAMES):
    """Return migration validation errors for directory, if any."""
    try:
        names = sorted(path.name for path in directory.iterdir() if path.is_file() and path.suffix == ".sql")
    except OSError as exc:
        return [f"cannot read migration directory {directory}: {exc}"]

    errors = []
    legacy_seen = set()
    sequences = {}
    for name in names:
        if not MIGRATION_NAME.fullmatch(name):
            errors.append(f"invalid migration filename {name!r}: expected NNNN_lower_snake_case.sql")
            continue
        number = int(name[:4])
        if number <= LEGACY_MAX_NUMBER:
            if name not in legacy_basenames:
                errors.append(f"unauthorized legacy migration {name}: filenames at or below 0153 are frozen")
            legacy_seen.add(name)
            continue
        sequences.setdefault(number, []).append(name)

    for missing in sorted(legacy_basenames - legacy_seen):
        errors.append(f"missing frozen legacy migration {missing}")
    for number, duplicates in sorted(sequences.items()):
        if len(duplicates) > 1:
            errors.append(f"duplicate migration sequence {number:04d}: {', '.join(duplicates)}")
    return errors


def main(argv=None):
    if argv is None:
        argv = sys.argv[1:]
    if len(argv) > 1:
        print("usage: check_postgres_migrations.py [migration-directory]", file=sys.stderr)
        return 2
    directory = Path(argv[0]) if argv else DEFAULT_MIGRATION_DIR
    errors = validate_migrations(directory)
    if errors:
        for error in errors:
            print(error, file=sys.stderr)
        return 1
    print(f"PostgreSQL migrations valid: {directory}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
