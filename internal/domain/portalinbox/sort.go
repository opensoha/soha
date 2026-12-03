package portalinbox

import "slices"

// SortItems orders items deterministically by priority then recency, with ID as
// the final tie-breaker so output is stable across sources.
func SortItems(items []Item) {
	slices.SortStableFunc(items, compareItems)
}

func compareItems(left, right Item) int {
	if leftRank, rightRank := priorityRank(left.Priority), priorityRank(right.Priority); leftRank != rightRank {
		return leftRank - rightRank
	}
	if !left.CreatedAt.Equal(right.CreatedAt) {
		if left.CreatedAt.After(right.CreatedAt) {
			return -1
		}
		return 1
	}
	switch {
	case left.ID < right.ID:
		return -1
	case left.ID > right.ID:
		return 1
	default:
		return 0
	}
}

func priorityRank(priority Priority) int {
	switch priority {
	case PriorityUrgent:
		return 0
	case PriorityHigh:
		return 1
	case PriorityNormal:
		return 2
	default:
		return 3
	}
}
