package bootstrap

import (
	"context"
	"fmt"
	"testing"
	"time"

	domainnetwork "github.com/opensoha/soha/internal/domain/networkaccess"
)

type fakeNetworkDeviceLister struct {
	devices []domainnetwork.Device
	filters []domainnetwork.DeviceFilter
}

func (f *fakeNetworkDeviceLister) ListDevices(_ context.Context, filter domainnetwork.DeviceFilter) ([]domainnetwork.Device, error) {
	f.filters = append(f.filters, filter)
	if filter.Limit <= 0 {
		return nil, fmt.Errorf("expected positive limit, got %d", filter.Limit)
	}
	if filter.Offset >= len(f.devices) {
		return []domainnetwork.Device{}, nil
	}
	end := filter.Offset + filter.Limit
	if end > len(f.devices) {
		end = len(f.devices)
	}
	return append([]domainnetwork.Device(nil), f.devices[filter.Offset:end]...), nil
}

func (f *fakeNetworkDeviceLister) GetDevice(context.Context, string) (domainnetwork.Device, error) {
	return domainnetwork.Device{}, nil
}

func (f *fakeNetworkDeviceLister) UpdateDevice(context.Context, string, string, domainnetwork.DeviceInput, time.Time) (domainnetwork.Device, error) {
	return domainnetwork.Device{}, nil
}

func TestAssetTerminalAdapterListDevicesUsesPositiveLimitAndPaginates(t *testing.T) {
	const total = 250
	devices := make([]domainnetwork.Device, total)
	for i := range devices {
		devices[i] = domainnetwork.Device{ID: fmt.Sprintf("dev-%03d", i)}
	}
	store := &fakeNetworkDeviceLister{devices: devices}
	adapter := assetTerminalAdapter{repo: store}

	got, err := adapter.ListDevices(context.Background())
	if err != nil {
		t.Fatalf("ListDevices() error = %v", err)
	}
	if len(got) != total {
		t.Fatalf("ListDevices() len = %d, want %d", len(got), total)
	}
	if len(store.filters) != 2 {
		t.Fatalf("expected 2 paginated queries, got %d: %+v", len(store.filters), store.filters)
	}
	if store.filters[0].Limit != 200 || store.filters[0].Offset != 0 {
		t.Fatalf("first page filter = %+v, want Limit=200 Offset=0", store.filters[0])
	}
	if store.filters[1].Limit != 200 || store.filters[1].Offset != 200 {
		t.Fatalf("second page filter = %+v, want Limit=200 Offset=200", store.filters[1])
	}
}
