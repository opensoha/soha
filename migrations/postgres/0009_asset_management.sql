-- 0009_asset_management.sql
-- Task155: Enterprise Asset Management (资产工作台) & Platform IM Collaboration/Approval

-- 1. 资产分类树（含默认跟踪模式、盘点轨道与轻量扩展属性 schema）
CREATE TABLE IF NOT EXISTS asset_categories (
    id                      uuid PRIMARY KEY,
    parent_id               uuid REFERENCES asset_categories(id) ON DELETE RESTRICT,
    code                    text NOT NULL UNIQUE,
    name                    text NOT NULL,
    default_tracking_mode   text NOT NULL DEFAULT 'serialized'
                            CHECK (default_tracking_mode IN ('serialized', 'bulk', 'license', 'kit')),
    default_audit_track     text NOT NULL DEFAULT 'im_self'
                            CHECK (default_audit_track IN ('terminal_online', 'im_self', 'room_checklist', 'warehouse_bulk')),
    attribute_schema        jsonb NOT NULL DEFAULT '{}'::jsonb,
    sort_order              integer NOT NULL DEFAULT 0,
    enabled                 boolean NOT NULL DEFAULT true,
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now()
);

-- 2. 独立层级位置树（不依赖扁平的 spacemap 作为主模型，可选挂接坐标/站点）
CREATE TABLE IF NOT EXISTS asset_locations (
    id                      uuid PRIMARY KEY,
    parent_id               uuid REFERENCES asset_locations(id) ON DELETE RESTRICT,
    code                    text NOT NULL UNIQUE,
    name                    text NOT NULL,
    kind                    text NOT NULL
                            CHECK (kind IN ('site', 'building', 'floor', 'room', 'warehouse', 'rack', 'seat')),
    full_path               text NOT NULL DEFAULT '',
    location_qr_code        text UNIQUE,
    network_site_id         text,
    spacemap_floor_id       text,
    spacemap_placement_id   text,
    custodian_user_id       text,
    enabled                 boolean NOT NULL DEFAULT true,
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_asset_locations_parent ON asset_locations(parent_id);
CREATE INDEX IF NOT EXISTS idx_asset_locations_spacemap ON asset_locations(spacemap_floor_id, spacemap_placement_id)
    WHERE spacemap_floor_id IS NOT NULL;

-- 3. 资产主台账（永久内部 UUID + 四维正交状态 + 乐观锁 version）
CREATE TABLE IF NOT EXISTS assets (
    id                      uuid PRIMARY KEY,
    asset_code              text NOT NULL UNIQUE,
    name                    text NOT NULL,
    category_id             uuid NOT NULL REFERENCES asset_categories(id) ON DELETE RESTRICT,
    tracking_mode           text NOT NULL DEFAULT 'serialized'
                            CHECK (tracking_mode IN ('serialized', 'bulk', 'license', 'kit')),
    audit_track             text NOT NULL DEFAULT 'im_self'
                            CHECK (audit_track IN ('terminal_online', 'im_self', 'room_checklist', 'warehouse_bulk')),
    ownership_type          text NOT NULL DEFAULT 'owned'
                            CHECK (ownership_type IN ('owned', 'leased', 'borrowed_in', 'customer_owned')),
    usage_status            text NOT NULL DEFAULT 'in_stock'
                            CHECK (usage_status IN ('in_stock', 'assigned', 'borrowed', 'in_transit', 'idle')),
    health_status           text NOT NULL DEFAULT 'healthy'
                            CHECK (health_status IN ('healthy', 'faulty', 'in_repair', 'damaged')),
    lifecycle_status        text NOT NULL DEFAULT 'active'
                            CHECK (lifecycle_status IN ('pending_acceptance', 'active', 'pending_disposal', 'disposed')),
    parent_asset_id         uuid REFERENCES assets(id) ON DELETE SET NULL,
    holder_user_id          text,
    custodian_user_id       text,
    department_team_id      text,
    location_id             uuid REFERENCES asset_locations(id) ON DELETE SET NULL,
    brand                   text NOT NULL DEFAULT '',
    model                   text NOT NULL DEFAULT '',
    spec_summary            text NOT NULL DEFAULT '',
    purchase_price_cents    bigint CHECK (purchase_price_cents IS NULL OR purchase_price_cents >= 0),
    salvage_value_cents     bigint CHECK (salvage_value_cents IS NULL OR salvage_value_cents >= 0),
    useful_life_months      integer CHECK (useful_life_months IS NULL OR useful_life_months > 0),
    lease_monthly_cents     bigint CHECK (lease_monthly_cents IS NULL OR lease_monthly_cents >= 0),
    currency                text NOT NULL DEFAULT 'CNY',
    purchase_date           date,
    warranty_expires_at     date,
    last_audited_at         timestamptz,
    photo_blob_keys         jsonb NOT NULL DEFAULT '[]'::jsonb,
    attributes              jsonb NOT NULL DEFAULT '{}'::jsonb,
    notes                   text NOT NULL DEFAULT '',
    version                 integer NOT NULL DEFAULT 1,
    archived_at             timestamptz,
    created_by              text NOT NULL DEFAULT '',
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_assets_category ON assets(category_id) WHERE archived_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_assets_holder ON assets(holder_user_id) WHERE archived_at IS NULL AND holder_user_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_assets_location ON assets(location_id) WHERE archived_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_assets_statuses ON assets(ownership_type, usage_status, lifecycle_status) WHERE archived_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_assets_parent ON assets(parent_asset_id) WHERE parent_asset_id IS NOT NULL;

-- 4. 多标识表（解耦内部 ID，asset_id 可空以承载预编码空闲标签库）
CREATE TABLE IF NOT EXISTS asset_identifiers (
    id                      uuid PRIMARY KEY,
    asset_id                uuid REFERENCES assets(id) ON DELETE SET NULL,
    kind                    text NOT NULL
                            CHECK (kind IN ('qrcode', 'barcode', 'rfid_epc', 'nfc_uid', 'serial', 'hardware_uuid', 'mac')),
    value                   text NOT NULL,
    status                  text NOT NULL DEFAULT 'stock'
                            CHECK (status IN ('stock', 'bound', 'voided')),
    batch_id                text NOT NULL DEFAULT '',
    printed_code            text NOT NULL DEFAULT '',
    bound_at                timestamptz,
    voided_at               timestamptz,
    void_reason             text NOT NULL DEFAULT '',
    created_at              timestamptz NOT NULL DEFAULT now(),
    CHECK ((status = 'bound' AND asset_id IS NOT NULL) OR status <> 'bound')
);
CREATE UNIQUE INDEX IF NOT EXISTS uidx_asset_identifiers_active
    ON asset_identifiers(kind, lower(value)) WHERE status <> 'voided';
CREATE INDEX IF NOT EXISTS idx_asset_identifiers_asset ON asset_identifiers(asset_id) WHERE asset_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_asset_identifiers_batch ON asset_identifiers(batch_id) WHERE batch_id <> '';

-- 5. 损耗设备/耗材库存与不可变出入库流水（不进全员逐件盘点）
CREATE TABLE IF NOT EXISTS asset_consumable_stocks (
    id                      uuid PRIMARY KEY,
    asset_id                uuid NOT NULL REFERENCES assets(id) ON DELETE CASCADE,
    warehouse_location_id   uuid NOT NULL REFERENCES asset_locations(id) ON DELETE RESTRICT,
    quantity                integer NOT NULL DEFAULT 0 CHECK (quantity >= 0),
    safety_stock            integer NOT NULL DEFAULT 0 CHECK (safety_stock >= 0),
    unit                    text NOT NULL DEFAULT 'pcs',
    updated_at              timestamptz NOT NULL DEFAULT now(),
    UNIQUE (asset_id, warehouse_location_id)
);

CREATE TABLE IF NOT EXISTS asset_consumable_ledger (
    id                      uuid PRIMARY KEY,
    stock_id                uuid NOT NULL REFERENCES asset_consumable_stocks(id) ON DELETE RESTRICT,
    movement_type           text NOT NULL CHECK (movement_type IN ('in', 'out', 'adjust', 'transfer_in', 'transfer_out')),
    delta                   integer NOT NULL CHECK (delta <> 0),
    balance_after           integer NOT NULL CHECK (balance_after >= 0),
    recipient_user_id       text,
    department_team_id      text,
    reference_request_id    uuid,
    reason                  text NOT NULL DEFAULT '',
    operator_user_id        text NOT NULL,
    created_at              timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_consumable_ledger_stock ON asset_consumable_ledger(stock_id, created_at DESC);

-- 6. 统一合同表（采购 / 租入 / 维保 / 软件订阅四合一）
CREATE TABLE IF NOT EXISTS asset_contracts (
    id                      uuid PRIMARY KEY,
    contract_no             text NOT NULL UNIQUE,
    contract_kind           text NOT NULL
                            CHECK (contract_kind IN ('purchase', 'lease', 'maintenance', 'subscription')),
    title                   text NOT NULL,
    vendor_name             text NOT NULL,
    vendor_contact          text NOT NULL DEFAULT '',
    vendor_phone            text NOT NULL DEFAULT '',
    start_date              date,
    end_date                date,
    billing_cycle           text NOT NULL DEFAULT 'one_time'
                            CHECK (billing_cycle IN ('one_time', 'monthly', 'quarterly', 'yearly')),
    total_amount_cents      bigint CHECK (total_amount_cents IS NULL OR total_amount_cents >= 0),
    monthly_amount_cents    bigint CHECK (monthly_amount_cents IS NULL OR monthly_amount_cents >= 0),
    deposit_cents           bigint CHECK (deposit_cents IS NULL OR deposit_cents >= 0),
    currency                text NOT NULL DEFAULT 'CNY',
    auto_renew              boolean NOT NULL DEFAULT false,
    remind_days_before      integer NOT NULL DEFAULT 30 CHECK (remind_days_before >= 0),
    status                  text NOT NULL DEFAULT 'active'
                            CHECK (status IN ('draft', 'active', 'expiring', 'expired', 'terminated')),
    attachment_blob_keys    jsonb NOT NULL DEFAULT '[]'::jsonb,
    notes                   text NOT NULL DEFAULT '',
    created_by              text NOT NULL DEFAULT '',
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS asset_contract_assets (
    contract_id             uuid NOT NULL REFERENCES asset_contracts(id) ON DELETE CASCADE,
    asset_id                uuid NOT NULL REFERENCES assets(id) ON DELETE CASCADE,
    seat_or_item_note       text NOT NULL DEFAULT '',
    created_at              timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (contract_id, asset_id)
);

-- 7. 平台级 IM 协同绑定、Webhook 幂等去重与审批路由规则
CREATE TABLE IF NOT EXISTS collaboration_bindings (
    id                      uuid PRIMARY KEY,
    provider_id             text NOT NULL,
    display_name            text NOT NULL,
    enabled                 boolean NOT NULL DEFAULT true,
    capabilities            jsonb NOT NULL DEFAULT '[]'::jsonb,
    directory_connection_id text,
    config                  jsonb NOT NULL DEFAULT '{}'::jsonb,
    secret_ref_id           text,
    webhook_verify_key_ref  text,
    last_health_status      text NOT NULL DEFAULT 'unknown',
    last_health_checked_at  timestamptz,
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS collaboration_webhook_events (
    id                      uuid PRIMARY KEY,
    provider_id             text NOT NULL,
    binding_id              uuid NOT NULL REFERENCES collaboration_bindings(id) ON DELETE CASCADE,
    event_id                text NOT NULL,
    kind                    text NOT NULL,
    payload                 jsonb NOT NULL DEFAULT '{}'::jsonb,
    processed_at            timestamptz NOT NULL DEFAULT now(),
    UNIQUE (provider_id, binding_id, event_id)
);

CREATE TABLE IF NOT EXISTS asset_approval_rules (
    id                      uuid PRIMARY KEY,
    request_kind            text NOT NULL UNIQUE
                            CHECK (request_kind IN ('claim', 'replace', 'borrow', 'return', 'transfer', 'repair', 'scrap', 'offboarding_return')),
    approval_mode           text NOT NULL DEFAULT 'soha_native'
                            CHECK (approval_mode IN ('none', 'soha_native', 'external')),
    binding_id              uuid REFERENCES collaboration_bindings(id) ON DELETE SET NULL,
    external_template_code  text NOT NULL DEFAULT '',
    field_mapping           jsonb NOT NULL DEFAULT '{}'::jsonb,
    require_signoff         boolean NOT NULL DEFAULT true,
    approver_role_ids       jsonb NOT NULL DEFAULT '[]'::jsonb,
    updated_by              text NOT NULL DEFAULT '',
    updated_at              timestamptz NOT NULL DEFAULT now(),
    CHECK (approval_mode <> 'external' OR (binding_id IS NOT NULL AND external_template_code <> ''))
);

-- 8. 资产流转申请单（含更换旧换新双资产引用与乐观锁）
CREATE TABLE IF NOT EXISTS asset_requests (
    id                      uuid PRIMARY KEY,
    request_no              text NOT NULL UNIQUE,
    request_kind            text NOT NULL
                            CHECK (request_kind IN ('claim', 'replace', 'borrow', 'return', 'transfer', 'repair', 'scrap', 'offboarding_return')),
    status                  text NOT NULL DEFAULT 'draft'
                            CHECK (status IN (
                                'draft', 'pending_approval', 'approved', 'rejected',
                                'pending_fulfillment', 'pending_signoff', 'completed', 'canceled'
                            )),
    requester_user_id       text NOT NULL,
    target_user_id          text,
    target_location_id      uuid REFERENCES asset_locations(id) ON DELETE SET NULL,
    old_asset_id            uuid REFERENCES assets(id) ON DELETE SET NULL,
    new_asset_id            uuid REFERENCES assets(id) ON DELETE SET NULL,
    requested_category_id   uuid REFERENCES asset_categories(id) ON DELETE SET NULL,
    expected_return_at      timestamptz,
    reason                  text NOT NULL DEFAULT '',
    accessories_spec        jsonb NOT NULL DEFAULT '[]'::jsonb,
    approval_mode           text NOT NULL DEFAULT 'soha_native',
    approval_binding_id     uuid REFERENCES collaboration_bindings(id) ON DELETE SET NULL,
    external_approval_id    text NOT NULL DEFAULT '',
    approval_status         text NOT NULL DEFAULT 'pending'
                            CHECK (approval_status IN ('not_required', 'pending', 'approved', 'rejected', 'canceled')),
    approver_user_id        text,
    approval_comment        text NOT NULL DEFAULT '',
    approved_at             timestamptz,
    approval_synced_at      timestamptz,
    signoff_token_hash      text NOT NULL DEFAULT '',
    signoff_expires_at      timestamptz,
    repair_cost_cents       bigint,
    vendor_name             text NOT NULL DEFAULT '',
    metadata                jsonb NOT NULL DEFAULT '{}'::jsonb,
    version                 integer NOT NULL DEFAULT 1,
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_asset_requests_status ON asset_requests(status, request_kind);
CREATE INDEX IF NOT EXISTS idx_asset_requests_external_approval
    ON asset_requests(approval_binding_id, external_approval_id) WHERE external_approval_id <> '';
CREATE INDEX IF NOT EXISTS idx_asset_requests_requester ON asset_requests(requester_user_id, created_at DESC);

-- 9. 电子签收存证表（不可变证据链）
CREATE TABLE IF NOT EXISTS asset_signoffs (
    id                      uuid PRIMARY KEY,
    request_id              uuid NOT NULL REFERENCES asset_requests(id) ON DELETE RESTRICT,
    asset_id                uuid NOT NULL REFERENCES assets(id) ON DELETE RESTRICT,
    signoff_kind            text NOT NULL CHECK (signoff_kind IN ('receive', 'return', 'replace_handover', 'transfer_accept')),
    signer_user_id          text NOT NULL,
    external_provider_id    text NOT NULL DEFAULT '',
    external_actor_id       text NOT NULL DEFAULT '',
    accessories_checked     jsonb NOT NULL DEFAULT '[]'::jsonb,
    condition_note          text NOT NULL DEFAULT '',
    photo_blob_keys         jsonb NOT NULL DEFAULT '[]'::jsonb,
    signature_blob_key      text NOT NULL,
    receipt_pdf_blob_key    text NOT NULL DEFAULT '',
    payload_sha256          text NOT NULL,
    signed_ip               text NOT NULL DEFAULT '',
    signed_user_agent       text NOT NULL DEFAULT '',
    signed_at               timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_asset_signoffs_request ON asset_signoffs(request_id);
CREATE INDEX IF NOT EXISTS idx_asset_signoffs_asset ON asset_signoffs(asset_id, signed_at DESC);

-- 10. 不可变资产变更履历表
CREATE TABLE IF NOT EXISTS asset_events (
    id                      uuid PRIMARY KEY,
    asset_id                uuid NOT NULL REFERENCES assets(id) ON DELETE CASCADE,
    event_type              text NOT NULL,
    actor_user_id           text NOT NULL DEFAULT '',
    source                  text NOT NULL DEFAULT 'manual',
    request_id              uuid REFERENCES asset_requests(id) ON DELETE SET NULL,
    summary                 text NOT NULL,
    before_snapshot         jsonb,
    after_snapshot          jsonb,
    created_at              timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_asset_events_asset ON asset_events(asset_id, created_at DESC);

-- 11. 联邦 CMDB 运行态锚定表（只锚定，不克隆 Pod/容器）
CREATE TABLE IF NOT EXISTS asset_runtime_links (
    id                      uuid PRIMARY KEY,
    asset_id                uuid NOT NULL REFERENCES assets(id) ON DELETE CASCADE,
    target_domain           text NOT NULL
                            CHECK (target_domain IN ('network_device', 'nas_binding', 'docker_host', 'virt_node', 'k8s_cluster', 'secret', 'display_edid')),
    target_id               text NOT NULL,
    link_source             text NOT NULL
                            CHECK (link_source IN ('auto_sn', 'auto_uuid', 'auto_mac_suggested', 'auto_edid', 'manual')),
    link_status             text NOT NULL DEFAULT 'confirmed'
                            CHECK (link_status IN ('suggested', 'confirmed', 'rejected')),
    confidence              real NOT NULL DEFAULT 1.0 CHECK (confidence >= 0 AND confidence <= 1),
    observed_facts          jsonb NOT NULL DEFAULT '{}'::jsonb,
    last_observed_at        timestamptz,
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now(),
    UNIQUE (target_domain, target_id, asset_id)
);
CREATE INDEX IF NOT EXISTS idx_asset_runtime_links_asset ON asset_runtime_links(asset_id);
CREATE INDEX IF NOT EXISTS idx_asset_runtime_links_target ON asset_runtime_links(target_domain, target_id);

-- 12. 四轨道盘点任务与快照项
CREATE TABLE IF NOT EXISTS asset_audits (
    id                      uuid PRIMARY KEY,
    audit_no                text NOT NULL UNIQUE,
    title                   text NOT NULL,
    scope_filter            jsonb NOT NULL DEFAULT '{}'::jsonb,
    enabled_tracks          jsonb NOT NULL DEFAULT '["terminal_online","im_self","room_checklist"]'::jsonb,
    online_window_days      integer NOT NULL DEFAULT 14 CHECK (online_window_days > 0),
    status                  text NOT NULL DEFAULT 'draft'
                            CHECK (status IN ('draft', 'running', 'reconciling', 'completed', 'canceled')),
    baseline_frozen_at      timestamptz,
    due_at                  timestamptz,
    summary_stats           jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_by              text NOT NULL,
    completed_at            timestamptz,
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS asset_audit_items (
    id                      uuid PRIMARY KEY,
    audit_id                uuid NOT NULL REFERENCES asset_audits(id) ON DELETE CASCADE,
    asset_id                uuid REFERENCES assets(id) ON DELETE SET NULL,
    audit_track             text NOT NULL
                            CHECK (audit_track IN ('terminal_online', 'im_self', 'room_checklist', 'warehouse_bulk')),
    expected_holder_user_id text,
    expected_location_id    uuid REFERENCES asset_locations(id) ON DELETE SET NULL,
    expected_snapshot       jsonb NOT NULL DEFAULT '{}'::jsonb,
    verify_method           text
                            CHECK (verify_method IS NULL OR verify_method IN ('terminal_auto', 'im_self_confirm', 'qr_scan', 'nfc_tap', 'room_check', 'rfid_batch', 'manual')),
    result_status           text NOT NULL DEFAULT 'pending'
                            CHECK (result_status IN ('pending', 'matched', 'surplus', 'missing', 'location_mismatch', 'holder_mismatch', 'damaged', 'moved_during_audit')),
    observed_location_id    uuid REFERENCES asset_locations(id) ON DELETE SET NULL,
    observed_identifier     text NOT NULL DEFAULT '',
    photo_blob_keys         jsonb NOT NULL DEFAULT '[]'::jsonb,
    verified_by_user_id     text,
    verified_at             timestamptz,
    resolution_note         text NOT NULL DEFAULT '',
    resolved_at             timestamptz,
    UNIQUE (audit_id, asset_id)
);
CREATE INDEX IF NOT EXISTS idx_asset_audit_items_audit_track ON asset_audit_items(audit_id, audit_track, result_status);
CREATE INDEX IF NOT EXISTS idx_asset_audit_items_holder ON asset_audit_items(audit_id, expected_holder_user_id)
    WHERE expected_holder_user_id IS NOT NULL;

-- 默认分类种子（覆盖千人公司典型资产与四轨道默认映射）
INSERT INTO asset_categories (id, parent_id, code, name, default_tracking_mode, default_audit_track, sort_order) VALUES
    ('10000000-0000-0000-0000-000000000001', NULL, 'it', 'IT 设备', 'serialized', 'terminal_online', 10),
    ('10000000-0000-0000-0000-000000000002', '10000000-0000-0000-0000-000000000001', 'it.laptop', '笔记本电脑', 'serialized', 'terminal_online', 11),
    ('10000000-0000-0000-0000-000000000003', '10000000-0000-0000-0000-000000000001', 'it.desktop', '台式电脑', 'serialized', 'terminal_online', 12),
    ('10000000-0000-0000-0000-000000000004', '10000000-0000-0000-0000-000000000001', 'it.monitor', '显示器', 'serialized', 'im_self', 13),
    ('10000000-0000-0000-0000-000000000005', '10000000-0000-0000-0000-000000000001', 'it.server', '物理服务器', 'serialized', 'room_checklist', 14),
    ('10000000-0000-0000-0000-000000000006', '10000000-0000-0000-0000-000000000001', 'it.network', '网络设备', 'serialized', 'room_checklist', 15),
    ('10000000-0000-0000-0000-000000000010', NULL, 'office', '办公资产', 'serialized', 'im_self', 20),
    ('10000000-0000-0000-0000-000000000011', '10000000-0000-0000-0000-000000000010', 'office.furniture', '桌椅家具', 'serialized', 'im_self', 21),
    ('10000000-0000-0000-0000-000000000012', '10000000-0000-0000-0000-000000000010', 'office.meeting', '会议与电视设备', 'serialized', 'room_checklist', 22),
    ('10000000-0000-0000-0000-000000000020', NULL, 'consumable', '损耗耗材', 'bulk', 'warehouse_bulk', 30),
    ('10000000-0000-0000-0000-000000000030', NULL, 'software', '软件授权', 'license', 'im_self', 40)
ON CONFLICT (code) DO NOTHING;

-- 默认审批路由规则（默认走 soha_native 站内单步审批，管理员可切换飞书/插件 external）
INSERT INTO asset_approval_rules (id, request_kind, approval_mode, require_signoff) VALUES
    ('20000000-0000-0000-0000-000000000001', 'claim', 'soha_native', true),
    ('20000000-0000-0000-0000-000000000002', 'replace', 'soha_native', true),
    ('20000000-0000-0000-0000-000000000003', 'borrow', 'soha_native', true),
    ('20000000-0000-0000-0000-000000000004', 'return', 'none', true),
    ('20000000-0000-0000-0000-000000000005', 'transfer', 'soha_native', true),
    ('20000000-0000-0000-0000-000000000006', 'repair', 'soha_native', false),
    ('20000000-0000-0000-0000-000000000007', 'scrap', 'soha_native', false),
    ('20000000-0000-0000-0000-000000000008', 'offboarding_return', 'none', true)
ON CONFLICT (request_kind) DO NOTHING;

-- 资产工作台菜单种子（4 分组 13 子菜单结构）
INSERT INTO public.menus (id, parent_id, path, label_zh, label_en, icon_key, section, sort_order, enabled, created_at, updated_at) VALUES
    ('asset-workbench', NULL, '/assets', '资产工作台', 'Assets', 'boxes', '', 55, true, now(), now())
ON CONFLICT DO NOTHING;

INSERT INTO public.menus (id, parent_id, path, label_zh, label_en, icon_key, section, sort_order, enabled, created_at, updated_at) VALUES
    ('asset-overview', 'asset-workbench', '/assets/overview', '资产总览', 'Overview', 'gauge', '', 1, true, now(), now()),
    ('asset-fixed', 'asset-workbench', '/assets/fixed', '固定资产', 'Fixed Assets', 'boxes', 'asset-ledger', 10, true, now(), now()),
    ('asset-it', 'asset-workbench', '/assets/it', 'IT 终端', 'IT Endpoints', 'desktop', 'asset-ledger', 20, true, now(), now()),
    ('asset-leased', 'asset-workbench', '/assets/leased', '租赁资产', 'Leased Assets', 'file-clock', 'asset-ledger', 30, true, now(), now()),
    ('asset-consumables', 'asset-workbench', '/assets/consumables', '耗材库存', 'Consumables', 'blocks', 'asset-ledger', 40, true, now(), now()),
    ('asset-discovery', 'asset-workbench', '/assets/discovery', '终端发现池', 'Discovery Pool', 'radio-tower', 'asset-ledger', 50, true, now(), now()),
    ('asset-requests', 'asset-workbench', '/assets/requests', '领用与流转', 'Requests & Signoff', 'clipboard-list', 'asset-operations', 10, true, now(), now()),
    ('asset-audits', 'asset-workbench', '/assets/audits', '资产盘点', 'Audits', 'inspect', 'asset-operations', 20, true, now(), now()),
    ('asset-contracts', 'asset-workbench', '/assets/contracts', '合同台账', 'Contracts', 'file-clock', 'asset-contracts', 10, true, now(), now()),
    ('asset-lease-waste', 'asset-workbench', '/assets/lease-waste', '闲置租赁分析', 'Lease Waste', 'activity', 'asset-contracts', 20, true, now(), now()),
    ('asset-master-data', 'asset-workbench', '/assets/master-data', '分类与位置', 'Categories & Locations', 'panels-top-left', 'asset-settings', 10, true, now(), now()),
    ('asset-labels', 'asset-workbench', '/assets/labels', '标签与预编码库', 'Label Stock', 'key', 'asset-settings', 20, true, now(), now()),
    ('asset-settings', 'asset-workbench', '/assets/settings', '协同与审批', 'Collaboration & Rules', 'settings', 'asset-settings', 30, true, now(), now())
ON CONFLICT DO NOTHING;
