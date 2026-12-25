package asset

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainasset "github.com/opensoha/soha/internal/domain/asset"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainnetwork "github.com/opensoha/soha/internal/domain/networkaccess"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

// ListDiscoveryPool reconciles observed networkaccess.Device records against the
// asset ledger strictly read-only: it NEVER overwrites ownership_type or holder_user_id.
func (s *Service) ListDiscoveryPool(ctx context.Context, p domainidentity.Principal) ([]domainasset.DiscoveryItem, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
		return nil, err
	}
	if s.terminals == nil {
		return []domainasset.DiscoveryItem{}, nil
	}
	devices, err := s.terminals.ListDevices(ctx)
	if err != nil {
		return nil, err
	}
	return s.buildDiscoveryPool(ctx, devices), nil
}

func (s *Service) buildDiscoveryPool(ctx context.Context, devices []domainnetwork.Device) []domainasset.DiscoveryItem {
	// Batch-load active identifiers and assets once to eliminate per-device N+1 queries.
	idents, _ := s.repo.ListIdentifiers(ctx, "", "", "", "")
	assets, _, _ := s.repo.ListAssets(ctx, domainasset.AssetFilter{Page: 1, PageSize: 5000})
	assetByID := make(map[string]domainasset.Asset, len(assets))
	for _, a := range assets {
		assetByID[a.ID] = a
	}
	assetIDByKindVal := make(map[string]string, len(idents))
	for _, id := range idents {
		if id.Status == domainasset.IdentifierStatusVoided || id.AssetID == "" {
			continue
		}
		assetIDByKindVal[id.Kind+"\x00"+strings.ToLower(id.Value)] = id.AssetID
	}
	lookup := func(kind, val string) (domainasset.Asset, bool) {
		val = strings.ToLower(strings.TrimSpace(val))
		if val == "" {
			return domainasset.Asset{}, false
		}
		aid, ok := assetIDByKindVal[kind+"\x00"+val]
		if !ok {
			return domainasset.Asset{}, false
		}
		a, ok := assetByID[aid]
		return a, ok
	}

	out := make([]domainasset.DiscoveryItem, 0, len(devices))
	for _, d := range devices {
		item := domainasset.DiscoveryItem{
			DeviceID:    d.ID,
			DeviceName:  d.Name,
			OwnerUserID: d.OwnerUserID,
			Platform:    d.Platform,
			LastSeenAt:  d.LastSeenAt,
			MatchStatus: "unmanaged",
		}
		if d.ReportedFacts != nil {
			item.Manufacturer = d.ReportedFacts.Manufacturer
			item.Model = d.ReportedFacts.Model
			if d.ReportedFacts.SerialNumber != "" && domainasset.IsDummySerial(d.ReportedFacts.SerialNumber) {
				item.DummySerialFiltered = true
			}
			item.SerialNumber = domainasset.SanitizeSerialNumber(d.ReportedFacts.SerialNumber)
			if d.ReportedFacts.HardwareProfile != nil {
				item.HardwareUUID = domainasset.SanitizeSerialNumber(d.ReportedFacts.HardwareProfile.HardwareUUID)
				item.DisplayCount = len(d.ReportedFacts.HardwareProfile.Displays)
			}
		}
		if a, ok := lookup(domainasset.IdentifierSerial, item.SerialNumber); ok {
			item.MatchStatus, item.MatchedAssetID, item.MatchedAssetCode, item.MatchReason = "matched", a.ID, a.AssetCode, "serial"
		} else if a, ok := lookup(domainasset.IdentifierHardwareUUID, item.HardwareUUID); ok {
			item.MatchStatus, item.MatchedAssetID, item.MatchedAssetCode, item.MatchReason = "matched", a.ID, a.AssetCode, "hardware_uuid"
		} else if d.ReportedFacts != nil {
			for _, iface := range d.ReportedFacts.NetworkInterfaces {
				if iface.Kind == domainnetwork.NetworkInterfaceKindPhysical && strings.TrimSpace(iface.MACAddress) != "" {
					if a, ok := lookup(domainasset.IdentifierMAC, iface.MACAddress); ok {
						item.MatchStatus, item.MatchedAssetID, item.MatchedAssetCode, item.MatchReason = "suggested", a.ID, a.AssetCode, "mac"
						break
					}
				}
			}
		}
		out = append(out, item)
	}
	return out
}

func (s *Service) AdoptDiscoveryDevice(ctx context.Context, p domainidentity.Principal, deviceID string, input domainasset.Asset) (domainasset.Asset, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsManage); err != nil {
		return domainasset.Asset{}, err
	}
	if s.terminals == nil {
		return domainasset.Asset{}, fmt.Errorf("%w: terminal discovery is unavailable", apperrors.ErrServiceUnavailable)
	}
	devices, err := s.terminals.ListDevices(ctx)
	if err != nil {
		return domainasset.Asset{}, err
	}
	var target *domainnetwork.Device
	for i := range devices {
		if devices[i].ID == deviceID {
			target = &devices[i]
			break
		}
	}
	if target == nil {
		return domainasset.Asset{}, apperrors.ErrNotFound
	}
	// Idempotent dedupe: reject re-adopting a device already matched by serial/UUID.
	pool := s.buildDiscoveryPool(ctx, []domainnetwork.Device{*target})
	if len(pool) > 0 && pool[0].MatchStatus == "matched" && pool[0].MatchedAssetID != "" {
		return domainasset.Asset{}, fmt.Errorf("%w: device is already adopted as asset %s", apperrors.ErrConflict, pool[0].MatchedAssetCode)
	}
	sn := ""
	var hwUUID string
	observed := map[string]any{"deviceId": target.ID, "platform": target.Platform}
	if target.ReportedFacts != nil {
		input.Brand = firstNonEmpty(input.Brand, target.ReportedFacts.Manufacturer)
		input.Model = firstNonEmpty(input.Model, target.ReportedFacts.Model)
		sn = domainasset.SanitizeSerialNumber(target.ReportedFacts.SerialNumber)
		if target.ReportedFacts.HardwareProfile != nil {
			hwUUID = domainasset.SanitizeSerialNumber(target.ReportedFacts.HardwareProfile.HardwareUUID)
			observed["cpuModel"] = target.ReportedFacts.HardwareProfile.CPUModel
			observed["memoryBytes"] = target.ReportedFacts.HardwareProfile.MemoryBytes
			observed["displayCount"] = len(target.ReportedFacts.HardwareProfile.Displays)
		}
	}
	input.Name = firstNonEmpty(input.Name, target.Name, input.Model)
	input.AuditTrack = domainasset.TrackTerminalOnline
	if input.HolderUserID != "" && input.UsageStatus == "" {
		input.UsageStatus = domainasset.UsageAssigned
	}
	created, err := s.CreateAsset(ctx, p, input, sn)
	if err != nil {
		return domainasset.Asset{}, err
	}
	if hwUUID != "" {
		_, _ = s.repo.BindIdentifier(ctx, created.ID, domainasset.IdentifierHardwareUUID, hwUUID, "")
	}
	now := s.now()
	_, _ = s.repo.UpsertRuntimeLink(ctx, domainasset.RuntimeLink{
		ID: uuid.NewString(), AssetID: created.ID,
		TargetDomain: domainasset.LinkDomainNetworkDevice, TargetID: target.ID,
		LinkSource: domainasset.LinkSourceAutoSN, LinkStatus: domainasset.LinkStatusConfirmed,
		Confidence: 1.0, ObservedFacts: observed, LastObservedAt: &now,
	})
	return created, nil
}

// ListAnomalies reports 5 reconciliation anomaly classes without mutating ledger ownership.
func (s *Service) ListAnomalies(ctx context.Context, p domainidentity.Principal) ([]domainasset.Anomaly, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
		return nil, err
	}
	if s.terminals == nil {
		return []domainasset.Anomaly{}, nil
	}
	pool, err := s.ListDiscoveryPool(ctx, p)
	if err != nil {
		return nil, err
	}
	assets, _, _ := s.repo.ListAssets(ctx, domainasset.AssetFilter{Page: 1, PageSize: 5000})
	assetByID := make(map[string]domainasset.Asset, len(assets))
	for _, a := range assets {
		assetByID[a.ID] = a
	}
	now := s.now()
	anomalies := []domainasset.Anomaly{}
	for _, item := range pool {
		if item.MatchStatus == "unmanaged" {
			anomalies = append(anomalies, domainasset.Anomaly{
				Kind: "unmanaged_device", Severity: "warning", DeviceID: item.DeviceID,
				Summary:    fmt.Sprintf("在网终端 %s 未登记到资产台账", item.DeviceName),
				DetectedAt: now,
			})
			continue
		}
		if item.MatchedAssetID == "" {
			continue
		}
		a, ok := assetByID[item.MatchedAssetID]
		if !ok {
			continue
		}
		if a.LifecycleStatus == domainasset.LifecycleDisposed {
			anomalies = append(anomalies, domainasset.Anomaly{
				Kind: "disposed_reappeared", Severity: "critical", AssetID: a.ID, AssetCode: a.AssetCode, DeviceID: item.DeviceID,
				Summary:    fmt.Sprintf("已报废/退租资产 %s 重新出现在内网", a.AssetCode),
				DetectedAt: now,
			})
		}
		if a.HolderUserID != "" && item.OwnerUserID != "" && a.HolderUserID != item.OwnerUserID {
			anomalies = append(anomalies, domainasset.Anomaly{
				Kind: "holder_mismatch", Severity: "warning", AssetID: a.ID, AssetCode: a.AssetCode, DeviceID: item.DeviceID,
				Summary:    fmt.Sprintf("资产 %s 登记使用人(%s)与当前登录人(%s)不一致", a.AssetCode, a.HolderUserID, item.OwnerUserID),
				DetectedAt: now,
			})
		}
		if a.OwnershipType == domainasset.OwnershipLeased && item.LastSeenAt != nil && now.Sub(*item.LastSeenAt) > 30*24*time.Hour {
			days := int(now.Sub(*item.LastSeenAt).Hours() / 24)
			anomalies = append(anomalies, domainasset.Anomaly{
				Kind: "leased_offline_waste", Severity: "warning", AssetID: a.ID, AssetCode: a.AssetCode, DeviceID: item.DeviceID,
				Summary:    fmt.Sprintf("租入资产 %s 已连续 %d 天未上线，存在月租浪费风险", a.AssetCode, days),
				DetectedAt: now,
			})
		}
	}
	return anomalies, nil
}

func (s *Service) ListRuntimeLinks(ctx context.Context, p domainidentity.Principal, assetID string) ([]domainasset.RuntimeLink, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
		return nil, err
	}
	return s.repo.ListRuntimeLinks(ctx, strings.TrimSpace(assetID))
}

func (s *Service) UpsertRuntimeLink(ctx context.Context, p domainidentity.Principal, link domainasset.RuntimeLink) (domainasset.RuntimeLink, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsManage); err != nil {
		return domainasset.RuntimeLink{}, err
	}
	link.AssetID = strings.TrimSpace(link.AssetID)
	link.TargetDomain = strings.TrimSpace(link.TargetDomain)
	link.TargetID = strings.TrimSpace(link.TargetID)
	if link.AssetID == "" || link.TargetDomain == "" || link.TargetID == "" {
		return domainasset.RuntimeLink{}, fmt.Errorf("%w: assetId, targetDomain and targetId are required", apperrors.ErrInvalidArgument)
	}
	if link.ID == "" {
		link.ID = uuid.NewString()
	}
	if link.LinkSource == "" {
		link.LinkSource = domainasset.LinkSourceManual
	}
	if link.LinkStatus == "" {
		link.LinkStatus = domainasset.LinkStatusConfirmed
	}
	if link.Confidence == 0 {
		link.Confidence = 1.0
	}
	// External displays (EDID) are strictly observation-only and never alter ownership.
	return s.repo.UpsertRuntimeLink(ctx, link)
}

func (s *Service) GetImpactAnalysis(ctx context.Context, p domainidentity.Principal, assetID string) (domainasset.ImpactAnalysis, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
		return domainasset.ImpactAnalysis{}, err
	}
	a, err := s.repo.GetAsset(ctx, strings.TrimSpace(assetID))
	if err != nil {
		return domainasset.ImpactAnalysis{}, err
	}
	links, err := s.repo.ListRuntimeLinks(ctx, a.ID)
	if err != nil {
		return domainasset.ImpactAnalysis{}, err
	}
	nodes := []domainasset.ImpactNode{}
	for _, l := range links {
		if l.LinkStatus == domainasset.LinkStatusRejected {
			continue
		}
		nodes = append(nodes, domainasset.ImpactNode{
			Domain: l.TargetDomain, ID: l.TargetID, Name: l.TargetID, Relation: "anchored",
		})
	}
	hasProd := len(nodes) > 0
	summary := "无关联运行态基础设施"
	if hasProd {
		summary = fmt.Sprintf("关联 %d 个运行态节点/工作负载，下线或维修前请先迁移", len(nodes))
	}
	return domainasset.ImpactAnalysis{
		AssetID:             a.ID,
		AssetCode:           a.AssetCode,
		HasProductionImpact: hasProd,
		Summary:             summary,
		Nodes:               nodes,
	}, nil
}

func (s *Service) IsolateAssetEndpoint(ctx context.Context, p domainidentity.Principal, assetID, reason string) (domainasset.IsolateResult, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetEndpointIsolate); err != nil {
		return domainasset.IsolateResult{}, err
	}
	a, err := s.repo.GetAsset(ctx, strings.TrimSpace(assetID))
	if err != nil {
		return domainasset.IsolateResult{}, err
	}
	if s.terminals == nil {
		return domainasset.IsolateResult{AssetID: a.ID, Isolated: false, Message: "内网安全模块未启用，无法自动隔离终端"}, nil
	}
	links, _ := s.repo.ListRuntimeLinks(ctx, a.ID)
	deviceID := ""
	for _, l := range links {
		if l.TargetDomain == domainasset.LinkDomainNetworkDevice && l.LinkStatus == domainasset.LinkStatusConfirmed {
			deviceID = l.TargetID
			break
		}
	}
	if deviceID == "" {
		return domainasset.IsolateResult{AssetID: a.ID, Isolated: false, Message: "未找到已确认关联的 Soha Connect 终端设备"}, nil
	}
	if err := s.terminals.RevokeOrIsolateDevice(ctx, deviceID, reason); err != nil {
		return domainasset.IsolateResult{}, err
	}
	_ = s.repo.AppendAssetEvent(ctx, domainasset.Event{
		ID: uuid.NewString(), AssetID: a.ID, EventType: "endpoint_isolated",
		ActorUserID: p.UserID, Source: "manual", Summary: "已联动隔离终端: " + reason, CreatedAt: s.now(),
	})
	s.recordAudit(ctx, p, "asset.endpoint.isolate", "Asset", a.ID, reason)
	return domainasset.IsolateResult{AssetID: a.ID, DeviceID: deviceID, Isolated: true, Message: "已触发关联终端网络隔离/吊销"}, nil
}
