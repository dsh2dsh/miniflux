package fever

import (
	"strconv"
	"strings"
)

func ParseItemIDs(s string) []int64 {
	n := strings.Count(s, ",")
	itemIDs := make([]int64, 0, n+1)

	for item := range strings.SplitSeq(s, ",") {
		itemID, err := strconv.ParseInt(strings.TrimSpace(item), 10, 64)
		if err != nil {
			continue
		}
		itemIDs = append(itemIDs, itemID)
	}
	return itemIDs
}

func JointItemIDs(itemIDs []int64) string {
	switch len(itemIDs) {
	case 0:
		return ""
	case 1:
		strconv.FormatInt(itemIDs[0], 10)
	}

	var sb strings.Builder
	for _, id := range itemIDs {
		if sb.Len() != 0 {
			sb.WriteString(",")
		}
		sb.WriteString(strconv.FormatInt(id, 10))
	}
	return sb.String()
}
