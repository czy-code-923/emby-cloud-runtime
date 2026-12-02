package api

import "sort"

// Presentation only: never rename folders or alter EnabledFolders / native IDs.
func orderMediaLibraries(data any) {
	order := map[string]int{"华语电影": 1, "国产剧": 2, "国漫": 3, "欧美电影": 4, "欧美剧": 5, "韩剧": 6, "日韩电影": 7, "日剧": 8, "日番": 9, "其他电影": 10, "其他剧集": 11, "其他动画": 12, "纪录片": 13, "综艺": 14, "音乐": 15}
	var rows []any
	switch value := data.(type) {
	case map[string]any:
		rows, _ = value["Items"].([]any)
	case []any:
		rows = value
	}
	weight := func(value any) int {
		item, _ := value.(map[string]any)
		if n := order[asString(item["Name"])]; n > 0 {
			return n
		}
		return 1000
	}
	sort.SliceStable(rows, func(i, j int) bool { return weight(rows[i]) < weight(rows[j]) })
}
