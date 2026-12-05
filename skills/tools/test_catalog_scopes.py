import copy
import unittest
import tempfile
from pathlib import Path

from validate_assets import (
    ValidationError,
    extract_gateway_tool_names_from_source,
    gateway_approval_required,
    load_capability_catalog,
    validate_catalog_permission_keys,
    validate_gateway_catalog_source_drift,
    validate_gateway_catalog_tool_record,
    validate_platform_catalog_source_drift,
)


class CatalogScopesTest(unittest.TestCase):
    def test_only_permission_checked_global_template_reads_can_omit_scope(self):
        tools = {tool["name"]: tool for tool in load_capability_catalog()["tools"]}
        record = copy.deepcopy(tools["delivery.deployment_templates.list"])
        validate_gateway_catalog_tool_record(record, set(), set())
        for change in ({"name": "delivery.applications.detail"}, {"riskLevel": "mutate"}, {"permissionKeys": []}):
            with self.subTest(change=change), self.assertRaises(ValidationError):
                validate_gateway_catalog_tool_record({**record, **change}, set(), set())


class DraftProviderCatalogTest(unittest.TestCase):
    def test_registered_draft_provider_is_checked_without_accepting_unknown_advertisements(self):
        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory) / "catalog.go"
            source.write_text("""var defaultToolCatalog = []domainaigateway.ToolCapability{
    {
        Name: "builtin.read",
    },
}
func defaultResources() []domainaigateway.ResourceCapability {
    return []domainaigateway.ResourceCapability{
\t}
}
func defaultPrompts() []domainaigateway.PromptCapability {
    return []domainaigateway.PromptCapability{
\t}
}
""")
            source.with_name("draft_provider.go").write_text("""tools := []domainaigateway.ToolCapability{
    {Name: "delivery.drafts.create"},
    {Name: "delivery.drafts.confirm"},
}
""")
            expected = {"builtin.read", "delivery.drafts.create", "delivery.drafts.confirm"}
            self.assertEqual(extract_gateway_tool_names_from_source(source), expected)
            catalog = {"tools": [{"name": name, "status": "stable-runtime"} for name in expected]}
            validate_gateway_catalog_source_drift(catalog, source)
            catalog["tools"].append({"name": "delivery.drafts.unknown", "status": "stable-runtime"})
            with self.assertRaisesRegex(ValidationError, "delivery.drafts.unknown"):
                validate_gateway_catalog_source_drift(catalog, source)

    def test_dynamic_provider_discovery_scans_all_non_test_providers(self):
        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory) / "catalog.go"
            source.write_text(
                'var defaultToolCatalog = []domainaigateway.ToolCapability{\n'
                '    {\n'
                '        Name: "builtin.read",\n'
                '    },\n'
                '}\n'
                'func defaultResources() []domainaigateway.ResourceCapability {\n'
                '\treturn []domainaigateway.ResourceCapability{}\n'
                '}\n'
                'func defaultPrompts() []domainaigateway.PromptCapability {\n'
                '\treturn []domainaigateway.PromptCapability{}\n'
                '}\n'
            )
            source.with_name("plugin_provider.go").write_text('tools := []domainai.ToolCapability{\n{Name: "plugins.install"},\n}\n')
            source.with_name("plugin_provider_test.go").write_text('tools := []domainai.ToolCapability{\n{Name: "plugins.fake_test"},\n}\n')
            self.assertEqual(
                extract_gateway_tool_names_from_source(source),
                {"builtin.read", "plugins.install"},
            )


class ValidatorAlignmentGuardTest(unittest.TestCase):
    def test_platform_drift_checks_direct_and_agent_statuses(self):
        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory) / "capabilities.go"
            source.write_text(
                'func DefaultCapabilityMatrix() []CapabilityMatrixEntry {\n'
                '\treturn []CapabilityMatrixEntry{\n'
                '\t\tcapability("pod.exec", "Pod exec", "workloads", available("ok"), available("ok")),\n'
                '\t}\n'
                '}\n'
            )
            ok_catalog = {
                "capabilities": [
                    {"key": "pod.exec", "direct": {"status": "available"}, "agent": {"status": "available"}}
                ]
            }
            validate_platform_catalog_source_drift(ok_catalog, source)
            stale_catalog = {
                "capabilities": [
                    {"key": "pod.exec", "direct": {"status": "available"}, "agent": {"status": "unsupported"}}
                ]
            }
            with self.assertRaisesRegex(ValidationError, "pod.exec.agent"):
                validate_platform_catalog_source_drift(stale_catalog, source)

    def test_load_contracts_resource_constants_handles_shallow_paths(self):
        import validate_assets as va

        self.assertEqual(va._load_contracts_resource_constants(Path("/tmp/capabilities.go")), {})

    def test_permission_validator_rejects_legacy_and_allows_active_manage(self):
        permission_catalog = {
            "permissions": [
                {"key": "ai.gateway.invoke", "status": "active", "assignable": True},
                {"key": "settings.backup.manage", "status": "active", "assignable": True},
                {"key": "platform.workloads.view", "status": "legacy", "assignable": False},
            ]
        }
        known = {p["key"] for p in permission_catalog["permissions"]}
        validate_catalog_permission_keys(
            Path("catalog/gateway-capabilities.json"),
            "Gateway tool",
            [{"name": "backup.create", "permissionKeys": ["ai.gateway.invoke", "settings.backup.manage"]}],
            "name",
            permission_catalog,
            known,
        )
        with self.assertRaisesRegex(ValidationError, "non-active or legacy"):
            validate_catalog_permission_keys(
                Path("catalog/gateway-capabilities.json"),
                "Gateway tool",
                [{"name": "k8s.pods.list", "permissionKeys": ["ai.gateway.invoke", "platform.workloads.view"]}],
                "name",
                permission_catalog,
                known,
            )

    def test_gateway_approval_required_honors_mutate_requires_approval(self):
        tools = {
            "plugins.installed.list": {"riskLevel": "read", "requiresApproval": False},
            "plugins.install": {"riskLevel": "mutate", "requiresApproval": True},
        }
        self.assertFalse(gateway_approval_required(["plugins.installed.list"], tools))
        self.assertTrue(gateway_approval_required(["plugins.installed.list", "plugins.install"], tools))

    def test_gateway_catalog_has_no_stale_baseline_approved_entries(self):
        catalog = load_capability_catalog()
        for section in ("tools", "resources", "prompts"):
            stale = [item["name"] for item in catalog.get(section, []) if item.get("status") == "baseline-approved"]
            self.assertEqual(stale, [], f"unexpected baseline-approved {section}: {stale}")

    def test_every_official_skill_is_covered_by_preset_and_profile(self):
        import validate_assets as va

        catalog = load_capability_catalog()
        gateway_tools = {tool["name"]: tool for tool in catalog["tools"]}
        platform_catalog = va.load_platform_capability_catalog()
        platform_caps = {cap["key"]: cap for cap in platform_catalog["capabilities"]}
        ai_catalog = va.load_ai_platform_capability_catalog()
        ai_caps = {cap["key"]: cap for cap in ai_catalog["capabilities"]}
        permission_catalog, known_permissions = va.load_permission_catalog(va.default_contracts_permission_catalog())
        skills_by_id, _ = va.validate_skills(
            "0.1.5",
            va.default_contracts_skill_schema(),
            ai_caps,
            known_permissions,
            permission_catalog,
        )
        presets_by_id = va.validate_mcp_presets(
            skills_by_id,
            gateway_tools,
            platform_caps,
            va.default_contracts_mcp_preset_schema(),
        )
        profiles_by_id = va.validate_agent_profiles(
            skills_by_id,
            presets_by_id,
            platform_caps,
            va.default_contracts_agent_profile_schema(),
        )
        preset_skills = {sid for preset in presets_by_id.values() for sid in preset["skillRefs"]}
        profile_skills = {sid for profile in profiles_by_id.values() for sid in profile["skillRefs"]}
        self.assertEqual(sorted(set(skills_by_id) - preset_skills), [])
        self.assertEqual(sorted(set(skills_by_id) - profile_skills), [])

    def test_every_concrete_gateway_tool_is_covered_by_at_least_one_skill(self):
        import validate_assets as va

        catalog = load_capability_catalog()
        concrete_tools = {
            tool["name"]
            for tool in catalog["tools"]
            if tool.get("status") == "stable-runtime" and not tool["name"].endswith(".*")
        }
        ai_caps = {cap["key"]: cap for cap in va.load_ai_platform_capability_catalog()["capabilities"]}
        permission_catalog, known_permissions = va.load_permission_catalog(va.default_contracts_permission_catalog())
        skills_by_id, _ = va.validate_skills(
            "0.1.5",
            va.default_contracts_skill_schema(),
            ai_caps,
            known_permissions,
            permission_catalog,
        )
        covered = {ref for skill in skills_by_id.values() for ref in skill["capabilityRefs"]}
        self.assertEqual(sorted(concrete_tools - covered), [])

    def test_published_skills_are_english_only_and_concise(self):
        import re
        import validate_assets as va

        cjk_re = re.compile(r"[\u4e00-\u9fff]")
        for path in sorted((va.ROOT / "skills").glob("**/SKILL.md")):
            text = path.read_text()
            self.assertIsNone(cjk_re.search(text), f"{path}: unexpected CJK characters in English skill")
            words = len(text.split())
            self.assertLessEqual(words, 800, f"{path}: runtime skill exceeds concise 800-word budget ({words} words)")
        for path in sorted(va.AGENT_SKILLS_ROOT.glob("*/SKILL.md")):
            text = path.read_text()
            self.assertIsNone(cjk_re.search(text), f"{path}: unexpected CJK characters in English agent skill")
            words = len(text.split())
            self.assertLessEqual(words, 1300, f"{path}: agent skill exceeds concise 1300-word budget ({words} words)")


if __name__ == "__main__":
    unittest.main()
