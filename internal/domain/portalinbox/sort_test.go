package portalinbox

import (
	"testing"
	"time"
)

func TestSortItemsOrdersByPriorityThenRecencyThenID(t *testing.T) {
	t.Parallel()

	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	items := []Item{
		{ID: "normal-new", Priority: PriorityNormal, CreatedAt: base},
		{ID: "urgent-old", Priority: PriorityUrgent, CreatedAt: base.Add(-time.Hour)},
		{ID: "high-b", Priority: PriorityHigh, CreatedAt: base},
		{ID: "high-a", Priority: PriorityHigh, CreatedAt: base},
		{ID: "urgent-new", Priority: PriorityUrgent, CreatedAt: base},
	}
	SortItems(items)
	want := []string{"urgent-new", "urgent-old", "high-a", "high-b", "normal-new"}
	for index, id := range want {
		if items[index].ID != id {
			t.Fatalf("items[%d].ID = %q, want %q (order=%v)", index, items[index].ID, id, ids(items))
		}
	}
}

func ids(items []Item) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item.ID)
	}
	return out
}
